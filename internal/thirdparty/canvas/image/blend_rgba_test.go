package image

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestBlendRGBAEqualsWrappedTarget(t *testing.T) {
	for _, wrap := range []func(draw.Image) draw.Image{MultiplyTarget, DarkenTarget} {
		rect := image.Rect(3, 5, 259, 261)
		got, want := image.NewRGBA(rect), image.NewRGBA(rect)
		a, b := wrap(got), wrap(struct{ draw.Image }{want})
		for x := range 256 {
			for y := range 256 {
				bg := color.RGBA{byte(x), byte(x / 2), byte(x / 3), byte(x)}
				fg := color.NRGBA64{1234, 56789, 40000, uint16(y * 257)}
				got.SetRGBA(x+3, y+5, bg)
				want.SetRGBA(x+3, y+5, bg)
				a.Set(x+3, y+5, fg)
				b.Set(x+3, y+5, fg)
			}
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("%T 直接写入 RGBA 与通用目标结果不同", a)
		}
	}
}
