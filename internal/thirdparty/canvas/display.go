package canvas

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"sort"

	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

// VectorDisplay 将正片叠底和变暗混合改写为路径裁剪和颜色变换，不栅格化页面或字形。
// 记录只读，构建后可跨缩放重放；原场景继续负责导出和光栅化。
type VectorDisplay struct {
	source         *Canvas
	draws          []displayDraw
	clips          []displayClip
	imageBytes     int64
	paintBytes     int64
	rasterFallback bool
}

type displayClip struct {
	path    *Path
	matrix  Matrix
	inverse *Path
}

type displayDraw struct {
	path   *Path
	style  Style
	img    image.Image
	matrix Matrix
	bounds Rect
	clips  []int // 正值为内部，负值为外部；索引从 1 开始。
}

type displayBuilder struct {
	*VectorDisplay

	active []int
}

type displayBlend uint8

const (
	displayMultiply displayBlend = iota
	displayDarken
)

// maxDisplayImageColors 限制 Darken 图片展开的路径数量，避免照片类图片将
// 每种像素颜色都变成独立的显示记录。
const maxDisplayImageColors = 4096

// PrepareVectorDisplay 展开文字轮廓及混合覆盖关系，保留贝塞尔曲线。
// 重复显示时应在后台准备一次并保存返回值；源场景或资源变化后须重新准备。
func (c *Canvas) PrepareVectorDisplay() *VectorDisplay {
	d := &VectorDisplay{source: c}
	c.RenderTo(&displayBuilder{VectorDisplay: d})
	d.finish()
	return d
}

func (b *displayBuilder) Size() (float64, float64) { return b.source.Size() }

func (b *displayBuilder) RenderPath(path *Path, style Style, matrix Matrix) {
	if style.HasFill() {
		fill := style
		fill.Stroke = Paint{}
		b.draws = append(b.draws, displayDraw{
			path: path, style: fill, matrix: matrix,
			bounds: path.FastBounds().Transform(matrix), clips: b.active,
		})
	}
	if style.HasStroke() {
		outline := path
		if style.IsDashed() {
			offset, dashes := ScaleDash(style.StrokeWidth, style.DashOffset, style.Dashes)
			outline = outline.Dash(offset, dashes...)
		}
		outline = outline.Stroke(style.StrokeWidth, style.StrokeCapper, style.StrokeJoiner, Tolerance)
		fill := DefaultStyle
		fill.Fill = style.Stroke
		b.RenderPath(outline, fill, matrix)
	}
}

func (b *displayBuilder) RenderText(text *Text, matrix Matrix) {
	text.RenderTo(b, matrix, 0)
}

func (b *displayBuilder) RenderImage(img image.Image, matrix Matrix) {
	if ink, ok := img.(*cimage.MultiplyImage); ok {
		b.multiplyImage(ink.Image, matrix, displayMultiply)
		return
	}
	if ink, ok := img.(*cimage.DarkenImage); ok {
		b.multiplyImage(ink.Image, matrix, displayDarken)
		return
	}
	bounds := img.Bounds()
	b.draws = append(b.draws, displayDraw{
		img: img, matrix: matrix, clips: b.active,
		bounds: Rect{X1: float64(bounds.Dx()), Y1: float64(bounds.Dy())}.Transform(matrix),
	})
}

func (b *displayBuilder) withClip(path *Path, matrix Matrix, draw func()) {
	b.clips = append(b.clips, displayClip{path: path, matrix: matrix})
	old := b.active
	b.active = append(append([]int(nil), old...), len(b.clips))
	draw()
	b.active = old
}

func (b *displayBuilder) RenderClippedPath(path *Path, style Style, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderPath(path, style, matrix) })
}

func (b *displayBuilder) RenderClippedText(text *Text, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderText(text, matrix) })
}

func (b *displayBuilder) RenderClippedImage(img image.Image, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderImage(img, matrix) })
}

func (b *displayBuilder) RenderCanvasMultiply(scene *Canvas, matrix Matrix) {
	b.renderCanvasInk(scene, matrix, displayMultiply)
}

func (b *displayBuilder) RenderCanvasDarken(scene *Canvas, matrix Matrix) {
	b.renderCanvasInk(scene, matrix, displayDarken)
}

func (b *displayBuilder) renderCanvasInk(scene *Canvas, matrix Matrix, mode displayBlend) {
	// 混合状态随原始图元重放；不先合成子场景再对其派生图元重复混合。
	// 嵌套场景共享同一份裁剪索引，避免把补集索引当作子场景的正索引。
	scene.RenderViewTo(&displayInkBuilder{displayBuilder: b, mode: mode}, matrix)
}

type displayInkBuilder struct {
	*displayBuilder

	mode displayBlend
}

func (b *displayInkBuilder) RenderPath(path *Path, style Style, matrix Matrix) {
	ink := &displayBuilder{VectorDisplay: &VectorDisplay{source: b.source}}
	ink.RenderPath(path, style, matrix)
	for _, draw := range ink.draws {
		draw.clips = b.active
		// 非纯色墨迹保留原画笔；当前矢量叠底只改写纯色墨迹，
		// 不用空的 Color 字段丢弃渐变或图案图元。
		if !draw.style.Fill.IsColor() {
			b.draws = append(b.draws, draw)
			continue
		}
		// 保留源曲线；Settle 只用于构造补集裁剪，绘制仍使用原始轮廓。
		mask := draw.path.Copy().Transform(draw.matrix).Settle(draw.style.FillRule)
		b.multiply(draw, mask, draw.style.Fill.Color, false, b.mode)
	}
}

func (b *displayInkBuilder) RenderText(text *Text, matrix Matrix) {
	text.RenderTo(b, matrix, 0)
}

func (b *displayInkBuilder) RenderImage(img image.Image, matrix Matrix) {
	switch img.(type) {
	case *cimage.MultiplyImage, *cimage.DarkenImage:
		b.displayBuilder.RenderImage(img, matrix)
	default:
		b.multiplyImage(img, matrix, b.mode)
	}
}

func (b *displayInkBuilder) RenderClippedPath(path *Path, style Style, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderPath(path, style, matrix) })
}

func (b *displayInkBuilder) RenderClippedText(text *Text, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderText(text, matrix) })
}

func (b *displayInkBuilder) RenderClippedImage(img image.Image, matrix Matrix, clip *Path) {
	b.withClip(clip, matrix, func() { b.RenderImage(img, matrix) })
}

// 叠底可交换为“先画印章，再画变色后的底图”：
// Cs*As*(1-Ab) + Cb*Ab*(1-As+Cs*As)。底图透明度保持不变。
// 因此只需把相交图元按印章轮廓分成内外两份，不生成页面像素。
func (b *displayBuilder) multiply(ink displayDraw, mask *Path, tint color.RGBA, clipInk bool, mode displayBlend) {
	mask = b.clipMask(mask, b.active)
	if mask.Empty() || tint.A == 0 {
		return
	}
	if mode == displayDarken && b.needsBackdropComposition(mask.FastBounds()) {
		b.darkenBackdrop(ink, mask, tint)
		return
	}
	b.clips = append(b.clips, displayClip{path: mask, matrix: Identity})
	id := len(b.clips)
	next := make([]displayDraw, 0, len(b.draws)+1)
	if clipInk {
		ink.clips = append(append([]int(nil), b.active...), id)
	}
	next = append(next, ink)
	bounds := mask.FastBounds()
	next[0].bounds = bounds
	for _, draw := range b.draws {
		if draw.bounds.And(bounds).Empty() {
			next = append(next, draw)
			continue
		}
		inside := draw
		switch {
		case draw.path != nil && draw.style.Fill.IsColor():
			inside.style.Fill.Color = displayTint(draw.style.Fill.Color, tint, mode)
			if inside.style.Fill.Color == draw.style.Fill.Color {
				next = append(next, draw)
				continue
			}
		case draw.img != nil:
			// 只变色源图片内与墨迹相交的像素，保留其余原图共享。
			// 这是原图片的裁切副本，不包含正文或其他页面图元。
			pixels := draw.img.Bounds()
			local := bounds.Transform(draw.matrix.Inv())
			crop := image.Rect(
				pixels.Min.X+int(math.Floor(local.X0)),
				pixels.Max.Y-int(math.Ceil(local.Y1)),
				pixels.Min.X+int(math.Ceil(local.X1)),
				pixels.Max.Y-int(math.Floor(local.Y0)),
			).Intersect(pixels)
			if crop.Empty() {
				next = append(next, draw)
				continue
			}
			inside.img = &displayTintImage{Image: &displayCropImage{Image: draw.img, bounds: crop}, tint: tint, mode: mode}
			inside.matrix = draw.matrix.Translate(float64(crop.Min.X-pixels.Min.X), float64(pixels.Max.Y-crop.Max.Y))
			inside.bounds = draw.bounds.And(bounds)
		default:
			inside.style.Fill = displayTintPaint(draw.style.Fill, tint, mode)
		}
		outside := draw
		// 不透明底色可整块重画，再覆盖内部变色图元，避免互补裁剪的
		// 两次边缘抗锯齿在不透明纸张上留下透明接缝。
		opaque := draw.path != nil && draw.style.Fill.IsColor() && draw.style.Fill.Color.A == 255 ||
			draw.img != nil && displayOpaqueImage(draw.img)
		if !opaque {
			outside.clips = append(append([]int(nil), draw.clips...), -id)
		}
		inside.clips = append(append([]int(nil), draw.clips...), id)
		next = append(next, outside, inside)
	}
	b.draws = next
}

// clipMask 以页面坐标计算裁剪交集；负索引表示保留路径外部。
// 沿用 GB/T 33190—2016 §8.4 的裁剪语义，裁剪区外不参与本次混合。
func (b *displayBuilder) clipMask(mask *Path, ids []int) *Path {
	for _, id := range ids {
		clip := b.clips[absDisplayClip(id)-1]
		path := clip.path.Copy().Transform(clip.matrix)
		if id < 0 {
			mask = mask.Not(path)
		} else {
			mask = mask.And(path)
		}
	}
	return mask
}

func displayTint(c, tint color.RGBA, mode displayBlend) color.RGBA {
	channel := func(v, t uint8) uint8 {
		if mode == displayDarken {
			return uint8((uint32(v)*(255-uint32(tint.A)) + min(uint32(v)*uint32(tint.A), uint32(t)*uint32(c.A)) + 127) / 255)
		}
		return uint8((uint32(v)*(255-uint32(tint.A)+uint32(t)) + 127) / 255)
	}
	return color.RGBA{R: channel(c.R, tint.R), G: channel(c.G, tint.G), B: channel(c.B, tint.B), A: c.A}
}

type displayTintImage struct {
	image.Image

	tint color.RGBA
	mode displayBlend
}

type displayCropImage struct {
	image.Image

	bounds image.Rectangle
}

func (img *displayCropImage) Bounds() image.Rectangle { return img.bounds }

func displayOpaqueImage(img image.Image) bool {
	switch src := img.(type) {
	case *displayTintImage:
		return displayOpaqueImage(src.Image)
	case *displayCropImage:
		return displayOpaqueImage(src.Image)
	case *cimage.Image:
		if decoded, err := src.Image(); err == nil {
			return displayOpaqueImage(decoded)
		}
	}
	opaque, ok := img.(interface{ Opaque() bool })
	return ok && opaque.Opaque()
}

func displayTintPaint(paint Paint, tint color.RGBA, mode displayBlend) Paint {
	if mode == displayDarken && paint.Gradient != nil {
		// min 在通道交点处改变斜率，不能只变换原色标后再线性插值。
		paint.Gradient = &displayTintGradient{Gradient: paint.Gradient, tint: tint, mode: mode}
		return paint
	}
	stops := func(grad Grad) Grad {
		out := append(Grad(nil), grad...)
		for i := range out {
			out[i].Color = displayTint(out[i].Color, tint, mode)
		}
		return out
	}
	switch g := paint.Gradient.(type) {
	case *LinearGradient:
		clone := *g
		clone.Grad = stops(g.Grad)
		paint.Gradient = &clone
	case *RadialGradient:
		clone := *g
		clone.Grad = stops(g.Grad)
		paint.Gradient = &clone
	case nil:
		paint.Color = displayTint(paint.Color, tint, mode)
	default:
		paint.Gradient = &displayTintGradient{Gradient: g, tint: tint, mode: mode}
	}
	return paint
}

type displayTintGradient struct {
	Gradient

	tint color.RGBA
	mode displayBlend
}

func (g *displayTintGradient) At(x, y float64) color.RGBA {
	return displayTint(g.Gradient.At(x, y), g.tint, g.mode)
}

func (g *displayTintGradient) SetColorSpace(space ColorSpace) Gradient { //nolint:ireturn // 实现 Gradient 接口。
	return &displaySpaceGradient{Gradient: g, space: space}
}

func (img *displayTintImage) At(x, y int) color.Color {
	c, _ := color.RGBAModel.Convert(img.Image.At(x, y)).(color.RGBA)
	return displayTint(c, img.tint, img.mode)
}

// 按颜色和连续行合并图片掩模，仅把已有像素的边界用作矢量裁剪。
// 原印章仍使用原始图片，不把正文或矢量印章转换成图片。
func (b *displayBuilder) multiplyImage(img image.Image, matrix Matrix, mode displayBlend) {
	type run struct {
		x0, x1 int
		color  color.RGBA
	}
	bounds := img.Bounds()
	paths := map[color.RGBA]*Path{}
	order := []color.RGBA{}
	colors := make(map[color.RGBA]struct{}, maxDisplayImageColors)
	active := map[run]image.Rectangle{}
	flush := func(key run, rect image.Rectangle) {
		path := paths[key.color]
		if path == nil {
			path = &Path{}
			paths[key.color] = path
			order = append(order, key.color)
		}
		paths[key.color] = path.Append(Rectangle(float64(rect.Dx()), float64(rect.Dy())).
			Translate(float64(rect.Min.X), float64(bounds.Dy()-rect.Max.Y)))
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := map[run]image.Rectangle{}
		for x := bounds.Min.X; x < bounds.Max.X; {
			c, _ := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			start := x
			for x++; x < bounds.Max.X; x++ {
				if next := color.RGBAModel.Convert(img.At(x, y)); next != c {
					break
				}
			}
			if c.A == 0 {
				continue
			}
			if mode == displayDarken {
				colors[c] = struct{}{}
				if len(colors) > maxDisplayImageColors {
					// 高颜色数图片保留为一条原生混合记录。Gio 在有界分辨率
					// 下栅格化源场景；光栅和导出后端已有 DarkenImage 原生处理。
					b.rasterFallback = true
					b.draws = append(b.draws, displayDraw{
						img: &cimage.DarkenImage{Image: img}, matrix: matrix,
						clips:  b.active,
						bounds: Rect{X1: float64(bounds.Dx()), Y1: float64(bounds.Dy())}.Transform(matrix),
					})
					return
				}
			}
			key := run{start - bounds.Min.X, x - bounds.Min.X, c}
			rect, ok := active[key]
			if ok {
				delete(active, key)
				rect.Max.Y++
			} else {
				rect = image.Rect(key.x0, y-bounds.Min.Y, key.x1, y-bounds.Min.Y+1)
			}
			row[key] = rect
		}
		for key, rect := range active {
			flush(key, rect)
		}
		active = row
	}
	for key, rect := range active {
		flush(key, rect)
	}
	// 固定颜色分组的重放顺序。
	sort.Slice(order, func(i, j int) bool {
		a, c := order[i], order[j]
		return uint32(a.R)<<24|uint32(a.G)<<16|uint32(a.B)<<8|uint32(a.A) <
			uint32(c.R)<<24|uint32(c.G)<<16|uint32(c.B)<<8|uint32(c.A)
	})
	b.blendImageMasks(img, matrix, paths, order, mode)
}

// 图片颜色掩模彼此不相交，均从同一份底图派生，避免每种透明度再次拆分
// 前一种透明度的结果，使多级抗锯齿印章的记录数量保持线性增长。
func (b *displayBuilder) blendImageMasks(img image.Image, matrix Matrix, paths map[color.RGBA]*Path, order []color.RGBA, mode displayBlend) {
	if len(order) == 0 {
		return
	}
	union := &Path{}
	for _, c := range order {
		mask := paths[c].Transform(matrix)
		if matrix.Det() < 0 {
			mask = mask.Reverse()
		}
		paths[c] = mask
		union = union.Append(mask)
	}
	union = b.clipMask(union, b.active)
	if union.Empty() {
		return
	}
	if mode == displayDarken && b.needsBackdropComposition(union.FastBounds()) {
		b.darkenImageBackdrop(img, matrix, union, paths, order)
		return
	}
	original := b.draws
	b.clips = append(b.clips, displayClip{path: union, matrix: Identity})
	unionID := len(b.clips)
	bounds := union.FastBounds()
	next := []displayDraw{{img: img, matrix: matrix, bounds: bounds, clips: b.active}}
	for _, draw := range original {
		if draw.bounds.And(bounds).Empty() {
			next = append(next, draw)
			continue
		}
		outside := draw
		opaque := draw.path != nil && draw.style.Fill.IsColor() && draw.style.Fill.Color.A == 255 ||
			draw.img != nil && displayOpaqueImage(draw.img)
		if !opaque {
			outside.clips = append(append([]int(nil), draw.clips...), -unionID)
		}
		next = append(next, outside)
		for _, c := range order {
			if draw.bounds.And(paths[c].FastBounds()).Empty() {
				continue
			}
			b.draws = []displayDraw{draw}
			before := len(b.clips)
			b.multiply(displayDraw{}, paths[c], c, false, mode)
			if len(b.clips) == before {
				continue
			}
			inside := b.draws[len(b.draws)-1]
			if len(b.draws) == 2 {
				// 变色后颜色相同的图元仍需限制在当前颜色掩模内。
				inside.clips = append(append([]int(nil), inside.clips...), len(b.clips))
			}
			inside.bounds = inside.bounds.And(paths[c].FastBounds())
			next = append(next, inside)
		}
	}
	b.draws = next
}

// PathClipRenderer 提供路径栈，使显示记录保留原生裁剪和矢量轮廓。
type PathClipRenderer interface {
	PushPathClip(path *Path, matrix Matrix) func()
}

// RenderViewTo 重放矢量显示记录；其他输出后端直接消费原场景。
func (d *VectorDisplay) RenderViewTo(r Renderer, view Matrix) {
	if fallback, ok := r.(interface {
		RenderVectorDisplay(display *VectorDisplay, view Matrix) bool
	}); ok && fallback.RenderVectorDisplay(d, view) {
		return
	}
	clipped, ok := r.(PathClipRenderer)
	if !ok {
		d.source.RenderViewTo(r, view)
		return
	}
	if cached, ok := r.(interface{ CachePathClips() func() }); ok {
		defer cached.CachePathClips()()
	}
	for _, draw := range d.draws {
		var pops []func()
		for _, id := range draw.clips {
			clip := d.clips[absDisplayClip(id)-1]
			path, matrix := clip.path, clip.matrix
			if id < 0 {
				path, matrix = clip.inverse, Identity
			}
			pops = append(pops, clipped.PushPathClip(path, view.Mul(matrix)))
		}
		if draw.path != nil {
			r.RenderPath(draw.path, draw.style, view.Mul(draw.matrix))
		} else {
			r.RenderImage(draw.img, view.Mul(draw.matrix))
		}
		for _, pop := range slices.Backward(pops) {
			pop()
		}
	}
}

// HasRasterFallback 表示准备显示记录时是否发现颜色数超过路径展开上限的
// Darken 图片。
func (d *VectorDisplay) HasRasterFallback() bool { return d.rasterFallback }

// SourceCanvas 返回准备显示记录所使用的只读源场景。
func (d *VectorDisplay) SourceCanvas() *Canvas { return d.source }

func absDisplayClip(id int) int {
	if id < 0 {
		return -id
	}
	return id
}

// finish 在发布前准备所有补集轮廓，不在事件线程修改显示记录。
func (d *VectorDisplay) finish() {
	bounds := Rect{X1: d.source.W, Y1: d.source.H}
	for _, draw := range d.draws {
		bounds = bounds.Add(draw.bounds)
	}
	// 只准备文档已有图片及其变色副本；逐像素转换不应落到事件线程。
	// 路径和文字从不经过此分支，也没有页面或印章区域的合成位图。
	for i := range d.draws {
		img := d.draws[i].img
		if img == nil {
			continue
		}
		if lazy, ok := img.(*cimage.Image); ok {
			if decoded, err := lazy.Image(); err == nil {
				img = decoded
				d.draws[i].img = img
			}
		}
		switch img.(type) {
		case *image.RGBA, *image.NRGBA, *image.YCbCr, *image.Gray, *image.CMYK,
			*cimage.MultiplyImage, *cimage.DarkenImage:
			continue
		}
		dst := image.NewRGBA(image.Rectangle{Max: img.Bounds().Size()})
		draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
		d.draws[i].img = dst
		d.imageBytes += int64(len(dst.Pix))
	}
	outer := Rectangle(bounds.W()+2, bounds.H()+2).Translate(bounds.X0-1, bounds.Y0-1)
	for _, draw := range d.draws {
		for _, id := range draw.clips {
			if id < 0 {
				clip := &d.clips[-id-1]
				if clip.inverse == nil {
					clip.inverse = outer.Copy().Append(clip.path.Copy().Transform(clip.matrix).Reverse())
				}
			}
		}
	}
}

// MemorySize 保守计入原场景、展开轮廓及新增裁剪记录；共享路径只计一次。
func (d *VectorDisplay) MemorySize() int64 {
	size := d.source.MemorySize() + int64(cap(d.draws))*256 + int64(cap(d.clips))*128 + d.imageBytes + d.paintBytes
	seen := map[*Path]bool{}
	add := func(path *Path) {
		if path != nil && !seen[path] {
			seen[path] = true
			size += int64(cap(path.Data()))*8 + 24
		}
	}
	for _, draw := range d.draws {
		add(draw.path)
		size += int64(cap(draw.clips)) * 8
	}
	for _, clip := range d.clips {
		add(clip.path)
		add(clip.inverse)
	}
	return size
}
