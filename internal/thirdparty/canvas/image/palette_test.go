package image

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestPalettedPNGOpaque(t *testing.T) {
	for _, tc := range []struct {
		name    string
		alpha   uint16
		index   uint8
		opaque  bool
		decoded bool
	}{
		{"全不透明", 0xffff, 1, true, false},
		{"使用半透明色", 0x8080, 1, false, true},
		{"未使用透明色", 0, 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.Alpha16{A: tc.alpha}})
			src.SetColorIndex(0, 0, tc.index)
			img := loadPalettedPNG(t, src)
			if got := img.Opaque(); got != tc.opaque || (img.image != nil) != tc.decoded {
				t.Fatalf("Opaque() = %t，已解码 = %t", got, img.image != nil)
			}
		})
	}
}

func BenchmarkPalettedPNGFirstOpaque(b *testing.B) {
	template := loadPalettedPNG(b, image.NewPaletted(image.Rect(0, 0, 1024, 768), color.Palette{color.Black, color.White}))
	b.ReportAllocs()
	for b.Loop() {
		img := Image{Bytes: template.Bytes, Config: template.Config, decode: template.decode}
		if !img.Opaque() {
			b.Fatal("PNG 应为不透明")
		}
	}
}

func loadPalettedPNG(tb testing.TB, src *image.Paletted) *Image {
	tb.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		tb.Fatal(err)
	}
	img, err := NewPNGImage(&buf)
	if err != nil {
		tb.Fatal(err)
	}
	return img
}
