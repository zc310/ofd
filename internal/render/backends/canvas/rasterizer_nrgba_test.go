package canvas

import (
	"bytes"
	"image"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

func TestScaleNRGBAOverMatchesApproxBiLinear(t *testing.T) {
	// 保留行尾填充，覆盖透明边缘、非零透明色和不同透明度的目标像素。
	src := image.NewNRGBA(image.Rect(0, 0, 151, 129))
	src.Rect = image.Rect(0, 0, 137, 121)
	for i := range src.Pix {
		src.Pix[i] = byte(i*73 + i/7)
	}
	for y := range src.Rect.Dy() {
		for x := range src.Rect.Dx() {
			if x < 10 || y < 10 {
				src.Pix[src.PixOffset(x, y)+3] = 0
			}
		}
	}
	checkScaleNRGBA(t, src)
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	checkScaleNRGBA(t, src)
}

func checkScaleNRGBA(t *testing.T, src *image.NRGBA) {
	t.Helper()
	for _, m := range []f64.Aff3{
		{0.618, 0, 3.75, 0, 0.628, -0.5},
		{0.5, 0, 20.25, 0, 0.75, 15.75},
		{1.3885, 0, -3.1, 0, 1.3886, -2.7},
		{2, 0, 21.5, 0, 3, 10.5},
		{0.91, 0, 12.25, 0, 0.99, 17.75},
		{1.1, 0, 33.25, 0, 1.9, 47.15},
	} {
		rect := image.Rect(11, 7, 241, 218)
		want, got := image.NewRGBA(rect), image.NewRGBA(rect)
		for i := range want.Pix {
			want.Pix[i] = byte(i*53 + i/11)
		}
		copy(got.Pix, want.Pix)
		draw.ApproxBiLinear.Transform(want, m, src, src.Rect, draw.Over, nil)
		if !scaleNRGBAOver(got, src, m) || !bytes.Equal(want.Pix, got.Pix) {
			t.Fatalf("矩阵 %v、不透明=%t 时插值与原实现不一致", m, src.Opaque())
		}
	}
}
