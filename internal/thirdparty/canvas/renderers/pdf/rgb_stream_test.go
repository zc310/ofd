package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func TestBinaryImageStreamsPreserveSubimageRowsAndTransparentColors(t *testing.T) {
	src := image.NewPaletted(image.Rect(0, 0, 14, 4), color.Palette{
		color.NRGBA{255, 255, 255, 0}, color.NRGBA{217, 51, 9, 127},
	})
	src.SetColorIndex(2, 1, 1)
	src.SetColorIndex(10, 1, 1)
	src.SetColorIndex(9, 2, 1)
	sub, ok := src.SubImage(image.Rect(2, 1, 11, 3)).(*image.Paletted)
	if !ok {
		t.Fatal("子图没有保留调色板")
	}
	indices, alpha, palette, bits := binaryImageStreams(sub)
	if !bytes.Equal(indices, []byte{0x80, 0x80, 0x01, 0}) {
		t.Fatalf("索引位序或行填充错误: %x", indices)
	}
	rgb, wantAlpha, _ := rgbStream(struct{ image.Image }{sub}, sub.Rect.Size())
	if bits != 8 || !bytes.Equal(alpha, wantAlpha) || !bytes.Equal(palette[:3], rgb[3:6]) || !bytes.Equal(palette[3:], rgb[:3]) {
		t.Fatal("双色索引改变了透明颜色或蒙版")
	}
}

func TestBinaryMaskPreservesRowPaddingAndOpacityOrder(t *testing.T) {
	src := image.NewPaletted(image.Rect(0, 0, 9, 2), color.Palette{color.Transparent, color.Black})
	src.SetColorIndex(8, 0, 1)
	src.SetColorIndex(1, 1, 1)
	_, alpha, _, bits := binaryImageStreams(src)
	if bits != 1 || !bytes.Equal(alpha, []byte{0, 0x80, 0x40, 0}) {
		t.Fatalf("软蒙版位深 %d，行数据 %x", bits, alpha)
	}
	src.Palette = color.Palette{color.Black, color.Transparent}
	_, alpha, _, bits = binaryImageStreams(src)
	_, want, _ := rgbStream(struct{ image.Image }{src}, src.Rect.Size())
	if bits != 8 || !bytes.Equal(alpha, want) {
		t.Fatal("调色板次序颠倒时透明度错误")
	}
}

func TestRGBStreamPNGMatchesPixelInterfaceForColorAndAlpha(t *testing.T) {
	for _, kind := range []string{"opaque", "transparent", "paletted", "gray16", "nrgba64"} {
		t.Run(kind, func(t *testing.T) {
			img := rgbStreamPNG(t, kind)
			// 隐藏具体类型，强制走优化前逐像素 At/RGBA 的算法，独立核对舍入结果。
			pixelInterface := struct{ image.Image }{img}
			wantRGB, wantAlpha, wantHasAlpha := rgbStream(pixelInterface, img.Bounds().Size())
			rgb, alpha, hasAlpha := rgbStream(img, img.Bounds().Size())
			if !bytes.Equal(rgb, wantRGB) || !bytes.Equal(alpha, wantAlpha) || hasAlpha != wantHasAlpha {
				t.Fatal("展开 PNG 包装改变了 RGB/alpha 字节或透明标记")
			}
		})
	}
}

func TestRGBStreamPNGDoesNotAllocateColorsPerPixel(t *testing.T) {
	img := rgbStreamPNG(t, "transparent")
	if _, err := img.Image(); err != nil {
		t.Fatal(err)
	}
	allocations := testing.AllocsPerRun(5, func() {
		_, _, _ = rgbStream(img, img.Bounds().Size())
	})
	// 只需分配 RGB 和 alpha 缓冲区，不能再为每个像素装箱颜色。
	if allocations > 4 {
		t.Fatalf("RGB/alpha 导出分配次数=%g，仍可能走逐像素接口", allocations)
	}
}

func BenchmarkRGBStreamPNG(b *testing.B) {
	img := rgbStreamPNG(b, "transparent")
	if _, err := img.Image(); err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"concrete", "pixel-interface"} {
		b.Run(name, func(b *testing.B) {
			var source image.Image = img
			if name == "pixel-interface" {
				source = struct{ image.Image }{img}
			}
			b.ReportAllocs()
			b.SetBytes(int64(img.Width * img.Height * 4))
			for range b.N {
				_, _, _ = rgbStream(source, source.Bounds().Size())
			}
		})
	}
}

func rgbStreamPNG(tb testing.TB, kind string) *cimage.Image {
	tb.Helper()
	bounds := image.Rect(0, 0, 32, 24)
	var source draw.Image
	switch kind {
	case "opaque":
		source = image.NewRGBA(bounds)
	case "transparent":
		source = image.NewNRGBA(bounds)
	case "paletted":
		source = image.NewPaletted(bounds, color.Palette{
			color.NRGBA{R: 240, G: 80, B: 40, A: 255},
			color.NRGBA{R: 240, G: 80, B: 40, A: 128},
			color.Transparent,
		})
	case "gray16":
		source = image.NewGray16(bounds)
	case "nrgba64":
		source = image.NewNRGBA64(bounds)
	default:
		tb.Fatalf("未知测试图片类型：%s", kind)
	}
	alpha := []uint8{0, 1, 127, 128, 254, 255}
	for y := range bounds.Dy() {
		for x := range bounds.Dx() {
			a := alpha[(x+y)%len(alpha)]
			if kind == "opaque" {
				a = 255
			}
			source.Set(x, y, color.NRGBA64{R: uint16(x)*2001 + 1, G: uint16(y)*2501 + 7, B: 0xcafe, A: uint16(a) * 257})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, source); err != nil {
		tb.Fatal(err)
	}
	img, err := cimage.NewPNGImage(&encoded)
	if err != nil {
		tb.Fatal(err)
	}
	return img
}
