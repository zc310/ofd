package canvas

import (
	"image"
	"image/color"
	"math"
)

// Darken 的 min 不能分配到多个半透明底图图元。先按相交轮廓划分底图，
// 每个区域保存原顺序合成后的画笔，再计算变暗颜色；纯色区域仍直接绘制矢量。
type displayBackdropRegion struct {
	path  *Path
	paint Paint
}

func (b *displayBuilder) needsBackdropComposition(bounds Rect) bool {
	count, translucent := 0, false
	for _, draw := range b.draws {
		if draw.bounds.And(bounds).Empty() {
			continue
		}
		count++
		opaque := draw.path != nil && draw.style.Fill.IsColor() && draw.style.Fill.Color.A == 255 ||
			draw.img != nil && displayOpaqueImage(draw.img)
		translucent = translucent || !opaque
	}
	return count > 1 && translucent
}

func (b *displayBuilder) darkenBackdrop(ink displayDraw, mask *Path, tint color.RGBA) {
	regions := b.backdropRegions(mask)
	next := b.outsideBackdrop(ink, mask)
	for _, region := range regions {
		next = append(next, b.backdropDraw(region.path, displayTintPaint(region.paint, tint, displayDarken)))
	}
	b.draws = next
}

func (b *displayBuilder) darkenImageBackdrop(img image.Image, matrix Matrix, mask *Path, paths map[color.RGBA]*Path, order []color.RGBA) {
	regions := b.backdropRegions(mask)
	ink := displayDraw{img: img, matrix: matrix, bounds: mask.FastBounds(), clips: b.active}
	next := b.outsideBackdrop(ink, mask)
	for _, tint := range order {
		for _, region := range regions {
			if region.path.FastBounds().And(paths[tint].FastBounds()).Empty() {
				continue
			}
			path := region.path.And(paths[tint])
			if !path.Empty() {
				next = append(next, b.backdropDraw(path, displayTintPaint(region.paint, tint, displayDarken)))
			}
		}
	}
	b.draws = next
}

func (b *displayBuilder) outsideBackdrop(ink displayDraw, mask *Path) []displayDraw {
	b.clips = append(b.clips, displayClip{path: mask, matrix: Identity})
	id := len(b.clips)
	next := make([]displayDraw, 0, len(b.draws)+1)
	next = append(next, ink)
	for _, draw := range b.draws {
		if !draw.bounds.And(mask.FastBounds()).Empty() {
			draw.clips = append(append([]int(nil), draw.clips...), -id)
		}
		next = append(next, draw)
	}
	return next
}

func (b *displayBuilder) backdropDraw(path *Path, paint Paint) displayDraw {
	style := DefaultStyle
	style.Fill = paint
	return displayDraw{path: path, style: style, matrix: Identity, bounds: path.FastBounds()}
}

func (b *displayBuilder) backdropRegions(mask *Path) []displayBackdropRegion {
	var regions []displayBackdropRegion
	for _, draw := range b.draws {
		if draw.bounds.And(mask.FastBounds()).Empty() {
			continue
		}
		for _, source := range b.backdropSources(draw, mask) {
			regions = b.overBackdrop(regions, source)
		}
	}
	return regions
}

func (b *displayBuilder) backdropSources(draw displayDraw, mask *Path) []displayBackdropRegion {
	var path *Path
	paint := draw.style.Fill
	if draw.path != nil {
		path = draw.path.Copy().Transform(draw.matrix).Settle(draw.style.FillRule)
	} else {
		bounds := draw.img.Bounds()
		path = Rectangle(float64(bounds.Dx()), float64(bounds.Dy())).Transform(draw.matrix)
		paint = Paint{Gradient: &displayImageGradient{img: draw.img, inverse: draw.matrix.Inv()}}
		b.paintBytes += 128
	}
	path = b.clipMask(path.And(mask), draw.clips)
	if path.Empty() {
		return nil
	}
	if paint.IsPattern() {
		// 图案先展开自身的绘制记录，保留轮廓及原画笔，不生成底图位图。
		recorder := &displayBuilder{VectorDisplay: &VectorDisplay{source: b.source}}
		paint.Pattern.Transform(draw.matrix).RenderTo(recorder, path)
		var sources []displayBackdropRegion
		for _, child := range recorder.draws {
			sources = append(sources, recorder.backdropSources(child, path)...)
		}
		b.paintBytes += recorder.paintBytes
		return sources
	}
	if draw.path != nil && paint.IsGradient() {
		paint.Gradient = &displayPositionGradient{Gradient: paint.Gradient, inverse: draw.matrix.Inv()}
		b.paintBytes += 128
	}
	return []displayBackdropRegion{{path: path, paint: paint}}
}

func (b *displayBuilder) overBackdrop(regions []displayBackdropRegion, source displayBackdropRegion) []displayBackdropRegion {
	next := make([]displayBackdropRegion, 0, len(regions)+1)
	remaining := source.path
	opaque := source.paint.IsColor() && source.paint.Color.A == 255
	for _, region := range regions {
		if region.path.FastBounds().And(source.path.FastBounds()).Empty() {
			next = append(next, region)
			continue
		}
		inside := region.path.And(source.path)
		if inside.Empty() {
			next = append(next, region)
			continue
		}
		if outside := region.path.Not(source.path); !outside.Empty() {
			next = append(next, displayBackdropRegion{path: outside, paint: region.paint})
		}
		if !opaque {
			paint := b.overBackdropPaint(source.paint, region.paint)
			next = append(next, displayBackdropRegion{path: inside, paint: paint})
			remaining = remaining.Not(region.path)
		}
	}
	if !remaining.Empty() {
		next = append(next, displayBackdropRegion{path: remaining, paint: source.paint})
	}
	return next
}

func (b *displayBuilder) overBackdropPaint(source, backdrop Paint) Paint {
	if source.IsColor() && backdrop.IsColor() {
		return Paint{Color: displayOver(source.Color, backdrop.Color)}
	}
	b.paintBytes += 128
	return Paint{Gradient: &displayOverGradient{source: source, backdrop: backdrop}}
}

func displayOver(source, backdrop color.RGBA) color.RGBA {
	over := func(s, d uint8) uint8 {
		// 与 image/draw 的 16 位预乘合成保持相同的舍入顺序。
		return uint8((uint32(s)*257 + uint32(d)*257*(65535-uint32(source.A)*257)/65535) >> 8)
	}
	return color.RGBA{
		R: over(source.R, backdrop.R), G: over(source.G, backdrop.G),
		B: over(source.B, backdrop.B), A: over(source.A, backdrop.A),
	}
}

type displayOverGradient struct {
	source, backdrop Paint
}

func (g *displayOverGradient) At(x, y float64) color.RGBA {
	sample := func(paint Paint) color.RGBA {
		if paint.IsGradient() {
			return paint.At(x, y)
		}
		return paint.Color
	}
	return displayOver(sample(g.source), sample(g.backdrop))
}

func (g *displayOverGradient) SetColorSpace(space ColorSpace) Gradient { //nolint:ireturn // 实现 Gradient 接口。
	return &displaySpaceGradient{Gradient: g, space: space}
}

type displayPositionGradient struct {
	Gradient

	inverse Matrix
}

func (g *displayPositionGradient) At(x, y float64) color.RGBA {
	point := g.inverse.Dot(Point{X: x, Y: y})
	return g.Gradient.At(point.X, point.Y)
}

func (g *displayPositionGradient) SetColorSpace(space ColorSpace) Gradient { //nolint:ireturn // 实现 Gradient 接口。
	return &displaySpaceGradient{Gradient: g, space: space}
}

// displayImageGradient 只读采样源图片，位置仍按原分辨率及图片局部 Y 向上坐标计算。
type displayImageGradient struct {
	img     image.Image
	inverse Matrix
}

func (g *displayImageGradient) At(x, y float64) color.RGBA {
	point := g.inverse.Dot(Point{X: x, Y: y})
	bounds := g.img.Bounds()
	px, py := point.X-.5, float64(bounds.Dy())-point.Y-.5
	ix, iy := int(math.Floor(px)), int(math.Floor(py))
	fx, fy := px-float64(ix), py-float64(iy)
	var channels [4]float64
	for dy := range 2 {
		for dx := range 2 {
			sx := bounds.Min.X + min(max(ix+dx, 0), bounds.Dx()-1)
			sy := bounds.Min.Y + min(max(iy+dy, 0), bounds.Dy()-1)
			r, green, blue, a := g.img.At(sx, sy).RGBA()
			weight := math.Abs(1-float64(dx)-fx) * math.Abs(1-float64(dy)-fy) / 257
			for i, channel := range [4]uint32{r, green, blue, a} {
				channels[i] += float64(channel) * weight
			}
		}
	}
	return color.RGBA{R: uint8(math.Round(channels[0])), G: uint8(math.Round(channels[1])),
		B: uint8(math.Round(channels[2])), A: uint8(math.Round(channels[3]))}
}

func (g *displayImageGradient) SetColorSpace(space ColorSpace) Gradient { //nolint:ireturn // 实现 Gradient 接口。
	return &displaySpaceGradient{Gradient: g, space: space}
}

// 颜色合成在源色彩空间完成，转换在取样完成后应用，避免改变 Darken 比较结果。
type displaySpaceGradient struct {
	Gradient

	space ColorSpace
}

func (g *displaySpaceGradient) At(x, y float64) color.RGBA {
	return g.space.ToLinear(g.Gradient.At(x, y))
}

func (g *displaySpaceGradient) SetColorSpace(space ColorSpace) Gradient { //nolint:ireturn // 实现 Gradient 接口。
	return &displaySpaceGradient{Gradient: g.Gradient, space: space}
}
