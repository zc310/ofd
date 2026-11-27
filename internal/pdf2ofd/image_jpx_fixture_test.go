package pdf2ofd

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"seehuhn.de/go/jpx"
)

type jpxTestFormat string

const (
	jpxTestJP2        jpxTestFormat = "JP2"
	jpxTestCodestream jpxTestFormat = "J2K"
)

func newJPXFixture(width, height, depth, components, colourSpace int) *jpx.Image {
	img := &jpx.Image{
		Width: width, Height: height,
		Components: make([]jpx.Component, components),
		Planes:     make([]jpx.Plane, components),
		ColorSpecs: []jpx.ColorSpec{{Method: 1, Enumerated: colourSpace}},
	}
	for c := range components {
		img.Components[c] = jpx.Component{Depth: depth, DX: 1, DY: 1, Width: width, Height: height}
		img.Planes[c] = jpx.Plane{Width: width, Height: height, Pix: make([]int32, width*height)}
	}
	return img
}

func encodeJPXFixture(t *testing.T, img *jpx.Image, format jpxTestFormat) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := jpx.Encode(&output, img, &jpx.EncodeParams{Wrapper: format == jpxTestJP2, Levels: jpx.NoLevels}); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

// encodeJPX 显式保留灰度或 RGBA 平面，透明度不参与颜色预乘。
func encodeJPX(t *testing.T, src image.Image, format jpxTestFormat) []byte {
	t.Helper()
	components, depth := 4, 8
	switch src.(type) {
	case *image.Gray:
		components = 1
	case *image.Gray16:
		components, depth = 1, 16
	case *image.NRGBA64, *image.RGBA64:
		depth = 16
	}
	return encodeJPXFixture(t, jpxFixtureFromImage(src, components, depth), format)
}

func encodeJPXRGB(t *testing.T, src image.Image, format jpxTestFormat) []byte {
	t.Helper()
	depth := 8
	switch src.(type) {
	case *image.NRGBA64, *image.RGBA64:
		depth = 16
	}
	return encodeJPXFixture(t, jpxFixtureFromImage(src, 3, depth), format)
}

func jpxFixtureFromImage(src image.Image, components, depth int) *jpx.Image {
	bounds := src.Bounds()
	colourSpace := jpxColorSRGB
	if components == 1 {
		colourSpace = jpxColorGray
	}
	img := newJPXFixture(bounds.Dx(), bounds.Dy(), depth, components, colourSpace)
	maximum := uint32(1<<depth) - 1
	for y := 0; y < img.Height; y++ {
		for x := 0; x < img.Width; x++ {
			source := src.At(bounds.Min.X+x, bounds.Min.Y+y)
			pixel, _ := color.NRGBA64Model.Convert(source).(color.NRGBA64)
			if rgba, ok := source.(color.NRGBA); ok {
				// NRGBA8→NRGBA64 的通用颜色转换会先预乘再反预乘；
				// 直接扩位，避免透明样本因舍入丢失一个 8 位等级。
				pixel = color.NRGBA64{R: uint16(rgba.R) * 257, G: uint16(rgba.G) * 257, B: uint16(rgba.B) * 257, A: uint16(rgba.A) * 257}
			}
			values := [4]uint16{pixel.R, pixel.G, pixel.B, pixel.A}
			if components == 1 {
				gray, _ := color.Gray16Model.Convert(source).(color.Gray16)
				values[0] = gray.Y
			}
			for c := range components {
				img.Planes[c].Pix[y*img.Width+x] = int32(uint32(values[c]) * maximum / 65535)
			}
		}
	}
	return img
}

// matteJPX 直接编码整数分量，CMYK 不再借用 RGBA 类型传递样本。
// RGB 输入按 8 位归一化；灰度和 CMYK 在高位深测试中按 16 位归一化。
func matteJPX(t *testing.T, cs string, bits int, samples []uint16, format jpxTestFormat) []byte {
	t.Helper()
	components, colourSpace := 0, jpxColorUnspecified
	switch cs {
	case "DeviceGray":
		components, colourSpace = 1, jpxColorGray
	case "DeviceRGB":
		components, colourSpace = 3, jpxColorSRGB
	case "DeviceCMYK":
		components, colourSpace = 4, jpxColorCMYK
	default:
		t.Fatalf("未知 JPX 测试颜色空间 %s", cs)
	}
	img := newJPXFixture(8, 8, bits, components, colourSpace)
	sourceMaximum := uint32(255)
	if bits > 8 && cs != "DeviceRGB" {
		sourceMaximum = 65535
	}
	maximum := uint32(1<<bits) - 1
	for c := range components {
		value := int32(uint32(samples[c]) * maximum / sourceMaximum)
		for i := range img.Planes[c].Pix {
			img.Planes[c].Pix[i] = value
		}
	}
	return encodeJPXFixture(t, img, format)
}
