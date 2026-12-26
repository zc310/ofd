package media

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"testing"

	wpng "github.com/woozymasta/png"
)

func grayFixture(width, height int, opaque bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			i := y*img.Stride + x*4
			v := uint8((x*7 + y*13) % 256)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = v, v, v
			img.Pix[i+3] = 255
			if !opaque && (x+y)%17 == 0 {
				img.Pix[i+3] = 128
			}
		}
	}
	return img
}

func ihdrColorType(t *testing.T, data []byte) byte {
	t.Helper()
	if len(data) < 26 || string(data[12:16]) != "IHDR" {
		t.Fatal("缺少 IHDR")
	}
	return data[25]
}

func TestClassifyRGBAFindsEveryChannelAcrossGroupBoundaries(t *testing.T) {
	for width := 1; width <= 13; width++ {
		img := image.NewRGBA(image.Rect(0, 0, width, 2))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		for i := range img.Stride {
			img.Pix[img.Stride+i] = 254
			gray, opaque := classifyRGBA(img, true)
			if gray || opaque != (i%4 != 3) {
				t.Fatalf("宽度 %d，偏移 %d：灰度 %t，不透明 %t", width, i, gray, opaque)
			}
			img.Pix[0] = 0
			if _, got := classifyRGBA(img, true); got != opaque {
				t.Fatalf("宽度 %d，偏移 %d：彩色首行改变透明度判断", width, i)
			}
			img.Pix[0], img.Pix[img.Stride+i] = 255, 255
		}
	}
}

func TestClassifyRGBAOpacityIgnoresStrideAndChecksRowTail(t *testing.T) {
	for width := 256; width < 288; width++ {
		img := image.NewRGBA(image.Rect(0, 0, width+7, 64))
		img.Rect.Max.X = width
		for y := range img.Rect.Dy() {
			for x := range width {
				img.Pix[y*img.Stride+4*x+3] = 255
			}
		}
		img.Pix[3*img.Stride+12] = 1
		if gray, opaque := classifyRGBA(img, true); gray || !opaque {
			t.Fatalf("宽度 %d 将行尾填充计入了透明度", width)
		}
		for _, x := range []int{0, 31, 32, width - 1} {
			i := 63*img.Stride + 4*x + 3
			img.Pix[i] = 254
			if _, opaque := classifyRGBA(img, true); opaque {
				t.Fatalf("宽度 %d 漏检末行第 %d 个半透明像素", width, x)
			}
			img.Pix[i] = 255
		}
	}
}

func TestClassifyRGBAChecksChangesAfterRepeatedRows(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Pix[100*img.Stride-4] = 0
	if gray, opaque := classifyRGBA(img, true); gray || !opaque {
		t.Fatal("未识别重复灰度行之后的彩色像素")
	}
	clear(img.Pix[len(img.Pix)-4:])
	if gray, opaque := classifyRGBA(img, true); gray || opaque {
		t.Fatal("未识别重复行之后的透明像素")
	}
}

func TestOpaqueGrayEncodesAsGrayscaleAndRoundTrips(t *testing.T) {
	img := grayFixture(320, 200, true)
	for _, level := range []int{0, 7} {
		var encoded bytes.Buffer
		if err := EncodePNGLevel(&encoded, img, level); err != nil {
			t.Fatal(err)
		}
		if got := ihdrColorType(t, encoded.Bytes()); got != 0 {
			t.Fatalf("level %d 颜色类型为 %d，期望灰度 0", level, got)
		}
		decoded, err := png.Decode(bytes.NewReader(encoded.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		got := image.NewRGBA(decoded.Bounds())
		draw.Draw(got, got.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
		if !bytes.Equal(got.Pix, img.Pix) {
			t.Fatalf("level %d 灰度编码不能还原原图", level)
		}
	}
}

func TestOpaqueGrayOnlyAppliesToOpaqueGrayscale(t *testing.T) {
	colored := grayFixture(320, 200, true)
	colored.Pix[0] = 1
	var encoded bytes.Buffer
	if err := EncodePNGLevel(&encoded, colored, 0); err != nil {
		t.Fatal(err)
	}
	if got := ihdrColorType(t, encoded.Bytes()); got == 0 {
		t.Fatal("彩色图像不应写成灰度 PNG")
	}

	translucent := grayFixture(320, 200, false)
	encoded.Reset()
	if err := EncodePNGLevel(&encoded, translucent, 0); err != nil {
		t.Fatal(err)
	}
	if got := ihdrColorType(t, encoded.Bytes()); got == 0 {
		t.Fatal("含透明度的图像不应写成不透明灰度 PNG")
	}
}

func TestOpaqueGrayIsSmallerThanGenericEncoding(t *testing.T) {
	img := grayFixture(320, 200, true)
	var gray, generic bytes.Buffer
	if err := EncodePNGLevel(&gray, img, 0); err != nil {
		t.Fatal(err)
	}
	if err := (&wpng.Encoder{}).Encode(&generic, img); err != nil {
		t.Fatal(err)
	}
	if gray.Len() >= generic.Len() {
		t.Fatalf("灰度输出 %d 字节不小于通用输出 %d 字节", gray.Len(), generic.Len())
	}
}

func TestGraySubimageAcrossRowTails(t *testing.T) {
	for width := 256; width < 288; width++ {
		parent := grayFixture(width+8, 70, true)
		parent.Pix[4*(width+2)+3] = 0
		img, ok := parent.SubImage(image.Rect(2, 0, width+2, 67)).(*image.RGBA)
		if !ok {
			t.Fatal("子图类型不是 RGBA")
		}
		level := width % 10
		var got, want bytes.Buffer
		if err := EncodePNGLevel(&got, img, level); err != nil {
			t.Fatal(err)
		}
		enc := wpng.Encoder{CompressionLevel: wpng.CompressionLevel(level)}
		if err := enc.Encode(&want, extractGray(img)); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("宽度 %d 级别 %d 灰度输出不同", width, level)
		}
	}
}

func TestPNGPreservesColorAndAlphaAtEnd(t *testing.T) {
	img := grayFixture(321, 80, true)
	last := len(img.Pix) - 4
	img.Pix[last] ^= 1
	for _, typ := range []byte{2, 6} {
		if typ == 6 {
			img.Pix[0] ^= 1
			clear(img.Pix[last:])
		}
		var out bytes.Buffer
		if err := EncodePNG(&out, img); err != nil {
			t.Fatal(err)
		}
		if got := ihdrColorType(t, out.Bytes()); got != typ {
			t.Fatalf("颜色类型为 %d，期望 %d", got, typ)
		}
	}
}

func BenchmarkPNGPage(b *testing.B) {
	for _, name := range []string{"Gray", "ColorLast", "ColorFirst"} {
		b.Run(name, func(b *testing.B) {
			img := grayFixture(2480, 3508, true)
			switch name {
			case "ColorLast":
				img.Pix[len(img.Pix)-4] ^= 1
			case "ColorFirst":
				img.Pix[0] ^= 1
			}
			var out bytes.Buffer
			if err := EncodePNG(&out, img); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				out.Reset()
				if err := EncodePNG(&out, img); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(out.Len()), "bytes/png")
		})
	}
}
