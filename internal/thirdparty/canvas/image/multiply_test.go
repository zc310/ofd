package image

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestMultiplyPreservesBackdropInkAndAlpha(t *testing.T) {
	for _, tc := range []struct {
		name string
		dst  color.NRGBA
		src  color.NRGBA
		want color.RGBA
	}{
		{"黑字透过红章", color.NRGBA{A: 255}, color.NRGBA{R: 255, A: 255}, color.RGBA{A: 255}},
		{"白纸保留红章", color.NRGBA{R: 255, G: 255, B: 255, A: 255}, color.NRGBA{R: 255, A: 255}, color.RGBA{R: 255, A: 255}},
		{"透明底保留半透明墨迹", color.NRGBA{}, color.NRGBA{R: 255, A: 128}, color.RGBA{R: 128, A: 128}},
		{"半透明墨迹与半透明底合成", color.NRGBA{B: 255, A: 128}, color.NRGBA{R: 255, A: 128}, color.RGBA{R: 64, B: 64, A: 192}},
		{"透明墨迹不改变底图", color.NRGBA{G: 255, A: 128}, color.NRGBA{}, color.RGBA{G: 128, A: 128}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := image.NewRGBA(image.Rect(3, 5, 4, 6))
			dst.Set(3, 5, tc.dst)
			draw.Draw(MultiplyTarget(dst), dst.Bounds(), image.NewUniform(tc.src), image.Point{}, draw.Over)
			got := dst.RGBAAt(3, 5)
			for i, pair := range [][2]uint8{{got.R, tc.want.R}, {got.G, tc.want.G}, {got.B, tc.want.B}, {got.A, tc.want.A}} {
				if d := int(pair[0]) - int(pair[1]); d < -1 || d > 1 {
					t.Fatalf("通道 %d：合成得到 %v，预期 %v", i, got, tc.want)
				}
			}
		})
	}
}
