package canvas

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// 像素对齐裁剪应只移除区外像素，保留曲线抗锯齿、奇偶孔洞和填充/描边叠加。
func TestRasterPathClipPreservesFillStrokeAndGradient(t *testing.T) {
	path := canvas.Circle(9).Translate(12, 12).Append(canvas.Circle(4).Translate(12, 12))
	gradient := canvas.NewLinearGradient(canvas.Point{}, canvas.Point{X: 24})
	gradient.Grad = canvas.Grad{
		{Offset: 0, Color: color.RGBA{R: 128, A: 128}},
		{Offset: 1, Color: color.RGBA{B: 192, A: 192}},
	}
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{Gradient: gradient}
	style.FillRule = canvas.EvenOdd
	style.Stroke = canvas.Paint{Color: color.RGBA{G: 128, A: 128}}
	style.StrokeWidth, style.DashOffset, style.Dashes = .7, .4, []float64{2, 1}
	clip := canvas.Rectangle(13, 17).Translate(8, 4)
	beforePath, beforeClip := path.ToSVG(), clip.ToSVG()
	for _, matrix := range []canvas.Matrix{canvas.Identity, canvas.Identity.RotateAbout(17, 12, 12).Scale(.9, 1.1)} {
		plain, clipped := canvas.New(30, 30), canvas.New(30, 30)
		plain.RenderPath(path, style, matrix)
		clipped.RenderClippedPath(path, style, matrix, clip.Copy().Transform(matrix.Inv()))
		want := rasterize(plain, canvas.DPMM(5), canvas.DefaultColorSpace, nil)
		got := rasterize(clipped, canvas.DPMM(5), canvas.DefaultColorSpace, nil)
		ink, removed := 0, 0
		for y := range 150 {
			for x := range 150 {
				expected := want.RGBAAt(x, y)
				if x < 40 || x >= 105 || y < 45 || y >= 130 {
					removed += int(expected.A)
					expected = color.RGBA{}
				}
				ink += int(expected.A)
				if pixel := got.RGBAAt(x, y); pixel != expected {
					t.Fatalf("矩阵%v，像素(%d,%d)=%v，期望%v", matrix, x, y, pixel, expected)
				}
			}
		}
		if ink == 0 || removed == 0 {
			t.Fatal("样例未覆盖可见及被裁剪内容")
		}
		if !bytes.Equal(got.Pix, rasterize(clipped, canvas.DPMM(5), canvas.DefaultColorSpace, nil).Pix) {
			t.Fatal("重复绘制改变了共享路径")
		}
	}
	if path.ToSVG() != beforePath || clip.ToSVG() != beforeClip {
		t.Fatal("裁剪改写了源路径")
	}
}

func TestRasterPathClipClosesEveryFillSubpath(t *testing.T) {
	open := canvas.MustParseSVGPath("M1 1 L9 1 L9 9 M12 1 L20 1 L20 9")
	closed := canvas.MustParseSVGPath("M1 1 L9 1 L9 9 Z M12 1 L20 1 L20 9 Z")
	style := canvas.DefaultStyle
	clip := canvas.Rectangle(18, 8).Translate(2, 2)
	first, second := canvas.New(24, 12), canvas.New(24, 12)
	first.RenderClippedPath(open, style, canvas.Identity, clip)
	second.RenderClippedPath(closed, style, canvas.Identity, clip)
	if !bytes.Equal(rasterize(first, canvas.DPMM(5), nil, nil).Pix, rasterize(second, canvas.DPMM(5), nil, nil).Pix) {
		t.Fatal("裁剪填充没有隐式闭合每个子路径")
	}
}
