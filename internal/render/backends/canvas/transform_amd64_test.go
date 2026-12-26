//go:build !purego

package canvas

import (
	"bytes"
	"image"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

func TestTransformPaddedRGBAMatchesApproxBiLinear(t *testing.T) {
	if !useVectorRows() {
		t.Skip("需要 AVX2")
	}
	src := image.NewRGBA(image.Rect(0, 0, 149, 123))
	for y := 4; y < 119; y++ {
		for x := 4; x < 145; x++ {
			i := src.PixOffset(x, y)
			src.Pix[i], src.Pix[i+1], src.Pix[i+2] = byte(x*37), byte(y*71), byte(x+y)
			src.Pix[i+3] = byte(i / 4)
			if x < 64 {
				src.Pix[i+3] = 255
			}
		}
	}
	for _, m := range []f64.Aff3{
		{1.388346, 0.003029, -3.2, -0.003029, 1.38836, 8.7},
		{0.7, -0.7, 81.5, 0.7, 0.7, -11.25},
		{-1.25, 0.25, 167.5, 0.375, 0.75, 12.5},
		{1, 0.5, 0, 0, 1, 0},
	} {
		rect := image.Rect(-13, 7, 198, 185)
		want, got := image.NewRGBA(rect), image.NewRGBA(rect)
		for i := range want.Pix {
			want.Pix[i] = byte(i*113 + i/7)
		}
		copy(got.Pix, want.Pix)
		draw.ApproxBiLinear.Transform(want, m, src, src.Rect, draw.Over, nil)
		if !transformPaddedRGBA(got, src, m) || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("矩阵 %v 的旋转采样与原实现不同", m)
		}
	}
}
