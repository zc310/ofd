package jpegutil

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestDecodeMissingEndMarkerAndTruncatedPixels(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 2), G: uint8(y * 2), B: uint8(x ^ y), A: 255})
		}
	}
	var data bytes.Buffer
	if err := jpeg.Encode(&data, src, nil); err != nil {
		t.Fatal(err)
	}
	encoded := data.Bytes()
	want, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	withoutEnd := encoded[:len(encoded)-2]
	got, err := Decode(bytes.NewReader(withoutEnd))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{0, 0}, {64, 64}, {127, 127}} {
		if got.At(p.X, p.Y) != want.At(p.X, p.Y) {
			t.Fatalf("像素 %v 与完整 JPEG 不一致", p)
		}
	}
	if _, err := Decode(bytes.NewReader(encoded[:len(encoded)/2])); err == nil {
		t.Fatal("像素数据截断时应返回错误")
	}
}
