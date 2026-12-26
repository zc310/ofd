package canvas

import (
	"image"
	"math"

	"github.com/zc310/ofd/internal/render/backends/canvasconv"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/rasterizer"
	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

// rasterize 将画布栅格化为 RGBA 图片。图片合成统一使用双线性插值，
// 不再按缩放比例回退到 canvas 默认的 Catmull-Rom 插值；img 非空时清空并复用。
func rasterize(c *canvas.Canvas, resolution canvas.Resolution, colorSpace canvas.ColorSpace, img *image.RGBA) *image.RGBA {
	bounds := image.Rect(0, 0, geom.RasterPixels(c.W, resolution), geom.RasterPixels(c.H, resolution))
	if img == nil {
		img = &image.RGBA{}
	}
	width, height := bounds.Dx(), bounds.Dy()
	var pendingClear []byte
	// 先用容量除法判断，避免计算像素字节数时溢出；新分配仍由 NewRGBA 校验尺寸。
	if width > cap(img.Pix)/4 || width > 0 && height > cap(img.Pix)/(4*width) {
		*img = *image.NewRGBA(bounds)
	} else {
		img.Pix = img.Pix[:4*width*height]
		img.Stride = 4 * width
		img.Rect = bounds
		pendingClear = img.Pix
	}
	base := rasterizer.FromImage(img, resolution, colorSpace)
	renderer := &adaptiveRasterizer{
		Rasterizer:   base,
		resolution:   resolution,
		fastImages:   colorSpace == nil || isLinearColorSpace(colorSpace),
		pendingClear: pendingClear,
	}
	c.RenderTo(renderer)
	renderer.clearIfNeeded() // 空白页也不能保留上一页的像素。
	base.Close()
	return img
}

type adaptiveRasterizer struct {
	*rasterizer.Rasterizer

	resolution    canvas.Resolution
	fastImages    bool
	pendingClear  []byte
	pathMask      *textClipMask
	textMask      *textClipMask
	textMaskInUse bool
}

// 复用缓冲时，首个整页不透明填充可直接覆盖旧像素。其他绘制入口
// 必须先清空缓冲，包括可能在回调中重入绘制的裁剪和混合模式。
func (r *adaptiveRasterizer) clearIfNeeded() {
	if r.pendingClear != nil {
		clear(r.pendingClear)
		r.pendingClear = nil
	}
}

func (r *adaptiveRasterizer) RenderPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix) {
	style = canvasconv.MinimumStrokeStyle(style, matrix, geom.Resolution(r.resolution))
	if r.fillOpaqueCanvas(path, style, matrix) {
		r.pendingClear = nil
		return
	}
	r.clearIfNeeded()
	r.Rasterizer.RenderPath(path, style, matrix)
}

// fillOpaqueCanvas 将完全覆盖画布的不透明矩形直接写入目标，避免逐行扫描背景。
// 留出 1/64 像素余量，保证 scanx 的定点坐标舍入不会产生半透明边缘。
func (r *adaptiveRasterizer) fillOpaqueCanvas(path *canvas.Path, style canvas.Style, matrix canvas.Matrix) bool {
	target, ok := r.fastTarget()
	if !ok || path == nil || !style.HasFill() || style.HasStroke() || !style.Fill.IsColor() || !path.IsAxisAlignedRect() {
		return false
	}
	if style.Fill.Color.A != 0xff {
		return false
	}
	transformed := path.Copy().Transform(matrix)
	if !transformed.IsAxisAlignedRect() {
		return false
	}
	bounds := transformed.Bounds()
	dpmm := r.resolution.DPMM()
	const margin = 1.0 / 64
	if bounds.X0*dpmm > -margin || bounds.Y0*dpmm > -margin ||
		bounds.X1*dpmm < float64(target.Bounds().Dx())+margin ||
		bounds.Y1*dpmm < float64(target.Bounds().Dy())+margin {
		return false
	}
	draw.Draw(target, target.Bounds(), image.NewUniform(style.Fill.Color), image.Point{}, draw.Src)
	return true
}

func (r *adaptiveRasterizer) RenderText(text *canvas.Text, matrix canvas.Matrix) {
	r.clearIfNeeded()
	r.Rasterizer.RenderText(text, matrix)
}

func (r *adaptiveRasterizer) RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.clearIfNeeded()
	r.WithMultiply(func() { scene.RenderViewTo(r, matrix) })
}

func (r *adaptiveRasterizer) RenderCanvasDarken(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.clearIfNeeded()
	r.WithDarken(func() { scene.RenderViewTo(r, matrix) })
}

func (r *adaptiveRasterizer) RenderImage(img image.Image, m canvas.Matrix) {
	r.clearIfNeeded()
	if _, ok := img.(*cimage.DarkenImage); ok && !r.fastImages {
		r.Rasterizer.RenderImage(img, m)
		return
	}
	if _, ok := img.(*cimage.MultiplyImage); ok && !r.fastImages {
		r.Rasterizer.RenderImage(img, m)
		return
	}
	if r.fastImages {
		if decoded, err := decodedImageOf(img); err == nil {
			img = decoded
		}
	}
	// 源与目标都是具体标准类型时，x/image/draw 才走直接采样路径；canvas 的
	// *Rasterizer 因内嵌 draw.Image 接口永远匹配不到具体目标类型，导致每像素
	// 经 color.Color 接口盒化（高 DPI 下数百万次分配）。这里把目标换成其底层的
	// *image.RGBA 复刻 canvas.RenderImage 的换算，仅对 LinearColorSpace（默认，
	// 不做 gamma 往返）生效，其余颜色空间回退到原实现以保证逐像素一致。
	if rgba, ok := r.fastTarget(); ok {
		r.renderImageFast(rgba, img, m)
		return
	}
	r.Rasterizer.RenderImage(img, m)
}

// fastTarget 在 LinearColorSpace（fastImages，不做 gamma 往返）且底层缓冲是
// *image.RGBA 时返回该缓冲，用于命中 x/image/draw 的直接采样路径。
func (r *adaptiveRasterizer) fastTarget() (*image.RGBA, bool) {
	if !r.fastImages {
		return nil, false
	}
	rgba, ok := r.Rasterizer.Image.(*image.RGBA)
	return rgba, ok
}

// renderImageFast 复刻 canvas Rasterizer.RenderImage 的边距/坐标换算与插值，
// 但直接以底层 *image.RGBA 为绘制目标，使 x/image/draw 命中具体类型快路径。
// 插值算法选择与原 adaptiveRasterizer 保持一致（大幅缩小时用 ApproxBiLinear）。
func (r *adaptiveRasterizer) renderImageFast(dst *image.RGBA, img image.Image, m canvas.Matrix) {
	ink, multiply := img.(*cimage.MultiplyImage)
	if multiply {
		img = ink.Image
	}
	darkenInk, darken := img.(*cimage.DarkenImage)
	if darken {
		img = darkenInk.Image
	}
	margin := 0
	if (m[0][1] != 0.0 || m[1][0] != 0.0) && (m[0][0] != 0.0 || m[1][1] == 0.0) {
		margin = 4
		size := img.Bounds().Size()
		sp := img.Bounds().Min
		img2 := image.NewRGBA(image.Rect(0, 0, size.X+margin*2, size.Y+margin*2))
		draw.Draw(img2, image.Rect(margin, margin, size.X+margin, size.Y+margin), img, sp, draw.Over)
		img = img2
	}

	dpmm := r.resolution.DPMM()
	origin := m.Dot(canvas.Point{X: -float64(margin), Y: float64(img.Bounds().Size().Y - margin)}).Mul(dpmm)
	m = m.Scale(dpmm, dpmm)
	h := float64(dst.Bounds().Size().Y)
	aff3 := f64.Aff3{m[0][0], -m[0][1], origin.X, -m[1][0], m[1][1], h - origin.Y}
	// 统一使用 ApproxBiLinear。复合单元的离屏栅格与页面分辨率不一致，绘制时
	// 必然发生重采样：y.ofd 每页有 300 余次放大重采样，累计重采样 2.3 亿源像素。
	// CatmullRom 是 4x4 卷积核，单像素开销约为双线性的 6 倍，实测占 y.ofd 整体
	// 渲染 99% 的 CPU 时间（64s -> 11.3s）。在 50 个样例共 16174 页上与
	// CatmullRom 逐页对比，无任何一页平均差异超过 2 级灰度。
	interp := draw.ApproxBiLinear
	size := img.Bounds().Size()
	sx := math.Hypot(aff3[0], aff3[3])
	sy := math.Hypot(aff3[1], aff3[4])
	// OFD 没有图像插值标志；避免极小栅格放大后变成大范围渐变。
	if size.X*size.Y <= 64 && math.Min(sx, sy) >= 4 {
		interp = draw.NearestNeighbor
	}
	// 稀疏离屏图只合成可能可见的目标窗口。保留源尺寸和矩阵，插值相位不变。
	dst = sparseImageTarget(dst, img, aff3)
	if dst.Bounds().Empty() {
		return
	}
	target := draw.Image(dst)
	if multiply {
		target = cimage.MultiplyTarget(dst)
	} else if darken {
		target = cimage.DarkenTarget(dst)
	} else if src, ok := img.(*image.NRGBA); ok && interp == draw.ApproxBiLinear && scaleNRGBAOver(dst, src, aff3) {
		return
	} else if src, ok := img.(*image.RGBA); ok && margin != 0 && interp == draw.ApproxBiLinear && transformPaddedRGBA(dst, src, aff3) {
		return
	}
	interp.Transform(target, aff3, img, img.Bounds(), draw.Over, nil)
}

// decodedImageWrapper 是延迟解码图片包装器（如 canvas/image.Image）暴露
// 原生 image.Image 的最小接口。
type decodedImageWrapper interface {
	Image() (image.Image, error)
}

// decodedImageOf 取出延迟解码包装器内部的已解码原生图像。canvas 的
// Rasterizer.RenderImage 用 x/image/draw 采样，若源是包装器则每像素经
// color.Color 接口盒化（.At），产生大量分配；换成具体类型（*image.RGBA、
// *image.NRGBA、*image.YCbCr 等）可命中 draw 的直接采样路径。
func decodedImageOf(img image.Image) (image.Image, error) {
	if wrapper, ok := img.(decodedImageWrapper); ok {
		decoded, err := wrapper.Image()
		if err != nil {
			return img, err
		}
		if decoded != nil && !decoded.Bounds().Empty() {
			return decoded, nil
		}
	}
	return img, nil
}

func isLinearColorSpace(colorSpace canvas.ColorSpace) bool {
	_, ok := colorSpace.(canvas.LinearColorSpace)
	return ok
}
