package rasterizer

import (
	"image/color"
	"image/draw"

	"github.com/srwiley/rasterx"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	"github.com/zc310/ofd/internal/thirdparty/scanx"
)

// RenderCanvasMultiply 直接将矢量印章的覆盖率叠底到目标，不分配离屏位图。
func (r *Rasterizer) RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithMultiply(func() { scene.RenderViewTo(r, matrix) })
}

// WithMultiply 在同步回调内切换像素合成方式，返回后恢复原扫描器及目标。
func (r *Rasterizer) WithMultiply(draw func()) {
	r.withBlend(cimage.MultiplyTarget, draw)
}

// RenderCanvasDarken 将子场景按变暗模式合成到实际底图。
func (r *Rasterizer) RenderCanvasDarken(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithDarken(func() { scene.RenderViewTo(r, matrix) })
}

// WithDarken 在同步回调内以变暗模式绘制路径、文字和图片。
func (r *Rasterizer) WithDarken(draw func()) {
	r.withBlend(cimage.DarkenTarget, draw)
}

func (r *Rasterizer) withBlend(target func(draw.Image) draw.Image, render func()) {
	img, scanner, base := r.Image, r.scanner, r.blendBase
	defer func() { r.Image, r.scanner, r.blendBase = img, scanner, base }()
	// 内层显式混合替换外层状态，直接读取真实底图，不能叠加 At 返回透明色的包装器。
	r.blendBase = r.blendDestination()
	r.Image = target(r.blendBase)
	bounds := img.Bounds()
	r.scanner = scanx.NewScanner(&multiplySpanner{target: r.Image}, bounds.Dx(), bounds.Dy())
	render()
}

func (r *Rasterizer) blendDestination() draw.Image {
	if r.blendBase != nil {
		return r.blendBase
	}
	return r.Image
}

// scanx 的标准 ImgSpanner 直接写 RGBA 缓冲，不能使用包装后的 draw.Image。
// 在此将抗锯齿覆盖率乘入预乘颜色，再交给公共的叠底公式。
type multiplySpanner struct {
	target draw.Image
	color  color.Color
	sample rasterx.ColorFunc
}

func (s *multiplySpanner) SetColor(value any) {
	s.color, s.sample = nil, nil
	switch value := value.(type) {
	case color.Color:
		s.color = value
	case rasterx.ColorFunc:
		s.sample = value
	}
}

func (s *multiplySpanner) GetSpanFunc() scanx.SpanFunc {
	return func(y, x0, x1 int, coverage uint32) {
		if s.color == nil && s.sample == nil {
			return
		}
		for x := x0; x < x1; x++ {
			c := s.color
			if s.sample != nil {
				c = s.sample(x, y)
			}
			r, g, b, a := c.RGBA()
			s.target.Set(x, y, color.RGBA64{
				R: uint16(r * coverage / 0xffff), G: uint16(g * coverage / 0xffff),
				B: uint16(b * coverage / 0xffff), A: uint16(a * coverage / 0xffff),
			})
		}
	}
}
