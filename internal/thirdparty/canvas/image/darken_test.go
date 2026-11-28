package image

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestDarkenPreservesDarkerBackdropAndSourceAlpha(t *testing.T) {
	for _, tc := range []struct {
		name string
		dst  color.NRGBA
		src  color.NRGBA
		want color.RGBA
	}{
		{"深红标题透过红章", color.NRGBA{R: 128, A: 255}, color.NRGBA{R: 231, G: 22, B: 27, A: 255}, color.RGBA{R: 128, A: 255}},
		{"白底保留原章色", color.NRGBA{R: 255, G: 255, B: 255, A: 255}, color.NRGBA{R: 231, G: 22, B: 27, A: 255}, color.RGBA{R: 231, G: 22, B: 27, A: 255}},
		{"逐通道取较暗颜色", color.NRGBA{R: 100, G: 180, B: 140, A: 255}, color.NRGBA{R: 200, G: 80, B: 120, A: 128}, color.RGBA{R: 100, G: 130, B: 130, A: 255}},
		{"透明底保留半透明墨迹", color.NRGBA{}, color.NRGBA{R: 255, A: 128}, color.RGBA{R: 128, A: 128}},
		{"源和底图均半透明", color.NRGBA{B: 255, A: 128}, color.NRGBA{R: 255, A: 128}, color.RGBA{R: 64, B: 64, A: 192}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := image.NewRGBA(image.Rect(0, 0, 1, 1))
			dst.Set(0, 0, tc.dst)
			draw.Draw(DarkenTarget(dst), dst.Bounds(), image.NewUniform(tc.src), image.Point{}, draw.Over)
			got := dst.RGBAAt(0, 0)
			for _, pair := range [][2]uint8{{got.R, tc.want.R}, {got.G, tc.want.G}, {got.B, tc.want.B}, {got.A, tc.want.A}} {
				if d := int(pair[0]) - int(pair[1]); d < -1 || d > 1 {
					t.Fatalf("合成得到 %v，预期 %v", got, tc.want)
				}
			}
		})
	}
}
