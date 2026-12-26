package rasterizer

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

func renderRasterPath(path *canvas.Path, style canvas.Style) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 120, 120))
	ras := FromImage(img, canvas.DPMM(5), canvas.LinearColorSpace{})
	ras.RenderPath(path, style, canvas.Identity)
	return img
}

// 填充隐式闭合所有未闭合子路径，纯色和径向渐变应与显式闭合路径逐像素一致。
// 保护 GB/T 33190—2016 §8.4、§9.2 的填充语义及开放矩形花瓣的渲染。
func TestRenderPathFillClosesOpenSubpaths(t *testing.T) {
	paths := []struct {
		name         string
		open, closed string
	}{
		{"单子路径", "M4 4 L16 4 L16 16 L4 16", "M4 4 L16 4 L16 16 L4 16 Z"},
		{"多子路径", "M2 2 L10 2 L10 10 L2 10 M12 2 L20 2 L20 10 L12 10", "M2 2 L10 2 L10 10 L2 10 Z M12 2 L20 2 L20 10 L12 10 Z"},
	}
	radial := (canvas.Grad{
		{Offset: 0, Color: color.RGBA{R: 247, G: 197, B: 150, A: 255}},
		{Offset: 1, Color: color.RGBA{R: 231, G: 31, B: 24, A: 255}},
	}).ToRadial(canvas.Point{X: 12, Y: 12}, 0, canvas.Point{X: 12, Y: 12}, 10)
	paints := []struct {
		name string
		fill canvas.Paint
	}{
		{"纯色", canvas.Paint{Color: color.RGBA{R: 231, G: 31, B: 24, A: 255}}},
		{"径向渐变", canvas.Paint{Gradient: radial}},
	}
	for _, tc := range paths {
		for _, paint := range paints {
			t.Run(tc.name+"/"+paint.name, func(t *testing.T) {
				open := canvas.MustParseSVGPath(tc.open)
				closed := canvas.MustParseSVGPath(tc.closed)
				beforeOpen, beforeClosed := open.ToSVG(), closed.ToSVG()
				style := canvas.DefaultStyle
				style.Fill = paint.fill
				got, want := renderRasterPath(open, style), renderRasterPath(closed, style)
				if !bytes.Equal(got.Pix, want.Pix) {
					t.Fatal("开放子路径的填充结果与显式闭合路径不一致")
				}
				painted := 0
				for i := 3; i < len(got.Pix); i += 4 {
					if got.Pix[i] != 0 {
						painted++
					}
				}
				if painted == 0 {
					t.Fatal("填充未产生像素")
				}
				if open.ToSVG() != beforeOpen || closed.ToSVG() != beforeClosed {
					t.Fatal("填充修改了输入路径")
				}
			})
		}
	}
}

// 描边不隐式闭合开放子路径，避免把开放轮廓缺失的边补画出来。
func TestRenderPathStrokeKeepsOpenSubpath(t *testing.T) {
	open := canvas.MustParseSVGPath("M4 4 L16 4 L16 16 L4 16")
	closed := canvas.MustParseSVGPath("M4 4 L16 4 L16 16 L4 16 Z")
	before := open.ToSVG()
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{}
	style.Stroke = canvas.Paint{Color: color.RGBA{R: 231, G: 31, B: 24, A: 255}}
	style.StrokeWidth = 2
	got, want := renderRasterPath(open, style), renderRasterPath(closed, style)
	if bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("描边被错误隐式闭合")
	}
	if open.ToSVG() != before {
		t.Fatal("描边修改了输入路径")
	}
}

func BenchmarkRenderPolylineFill(b *testing.B) {
	r := New(256, 32, canvas.DPMM(1), canvas.LinearColorSpace{})
	path := &canvas.Path{}
	path.MoveTo(0, 0)
	for x := range 256 {
		path.LineTo(float64(x), float64(12+x%3))
	}
	path.LineTo(255, 0)
	path.Close()
	b.ReportAllocs()
	for b.Loop() {
		r.RenderPath(path, canvas.DefaultStyle, canvas.Identity)
	}
}
