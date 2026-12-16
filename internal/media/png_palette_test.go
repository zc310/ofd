package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"testing"

	wpng "github.com/woozymasta/png"
)

func fewColorPNGFixture(tb testing.TB, width, height int) *image.RGBA {
	tb.Helper()
	parent := image.NewRGBA(image.Rect(0, 0, width+9, height+7))
	img, ok := parent.SubImage(image.Rect(3, 5, width+3, height+5)).(*image.RGBA)
	if !ok {
		tb.Fatal("子图类型不是 RGBA")
	}
	colors := [...]color.RGBA{
		{R: 0, G: 140, B: 207, A: 255},
		{R: 59, G: 167, B: 219, A: 255},
		{R: 79, G: 176, B: 222, A: 255},
		{R: 121, G: 195, B: 230, A: 255},
	}
	for y := range height {
		for x := range width {
			index := 0
			switch {
			case y == 0 && x == 0:
				index = 3
			case y == 0:
				index = 1
			case x == width-1:
				index = 2
			}
			i := y*img.Stride + 4*x
			c := colors[index]
			copy(img.Pix[i:i+4], []byte{c.R, c.G, c.B, c.A})
		}
	}
	return img
}

func requireSamePNGPixels(t *testing.T, data []byte, source *image.RGBA) {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	bounds := image.Rect(0, 0, source.Rect.Dx(), source.Rect.Dy())
	if decoded.Bounds() != bounds {
		t.Fatalf("解码尺寸为 %v，期望 %v", decoded.Bounds(), bounds)
	}
	got, want := image.NewRGBA(bounds), image.NewRGBA(bounds)
	draw.Draw(got, bounds, decoded, decoded.Bounds().Min, draw.Src)
	draw.Draw(want, bounds, source, source.Bounds().Min, draw.Src)
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("PNG 解码像素与源图不同")
	}
}

func TestPNGCompactIndexedUsesLevelSix(t *testing.T) {
	img := fewColorPNGFixture(t, 2520, 1890)
	var compact, six bytes.Buffer
	if err := EncodePNGCompact(&compact, img); err != nil {
		t.Fatal(err)
	}
	if err := EncodePNGLevel(&six, img, 6); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(compact.Bytes(), six.Bytes()) {
		t.Fatal("紧凑索引编码应与显式 6 级一致")
	}
}

func TestPNGIndexedFewColorsIsLosslessAndSmaller(t *testing.T) {
	source := fewColorPNGFixture(t, 321, 129)
	for _, level := range []int{0, 2, 7, 9} {
		var got, original bytes.Buffer
		if err := EncodePNGLevel(&got, source, level); err != nil {
			t.Fatal(err)
		}
		enc := wpng.Encoder{CompressionLevel: wpng.CompressionLevel(level)}
		if err := enc.Encode(&original, source); err != nil {
			t.Fatal(err)
		}
		if typ := ihdrColorType(t, got.Bytes()); typ != 3 || got.Bytes()[24] != 2 {
			t.Fatalf("level %d：期望 2 位索引 PNG，颜色类型 %d、位深 %d", level, typ, got.Bytes()[24])
		}
		if got.Len() >= original.Len() {
			t.Fatalf("level %d：索引 PNG %d 字节不小于 RGB PNG %d 字节", level, got.Len(), original.Len())
		}
		requireSamePNGPixels(t, got.Bytes(), source)
	}
}

func TestPNGIndexedUsesCorrectBitDepthForOneToFourColors(t *testing.T) {
	for count := 1; count <= 4; count++ {
		source := fewColorPNGFixture(t, 321, 129)
		// 合并部分颜色，同时保留非零原点和每行的尾部像素。
		for y := range source.Rect.Dy() {
			for x := range source.Rect.Dx() {
				i := y*source.Stride + 4*x
				switch {
				case count < 4 && y == 0 && x == 0,
					count < 3 && x == source.Rect.Dx()-1,
					count < 2 && y == 0:
					copy(source.Pix[i:i+4], []byte{0, 140, 207, 255})
				}
			}
		}
		var encoded bytes.Buffer
		if err := EncodePNG(&encoded, source); err != nil {
			t.Fatal(err)
		}
		bitDepth := byte(2)
		if count <= 2 {
			bitDepth = 1
		}
		if typ := ihdrColorType(t, encoded.Bytes()); typ != 3 || encoded.Bytes()[24] != bitDepth {
			t.Fatalf("%d 色：期望 %d 位索引 PNG，颜色类型 %d、位深 %d", count, bitDepth, typ, encoded.Bytes()[24])
		}
		requireSamePNGPixels(t, encoded.Bytes(), source)
	}
}

func TestPNGIndexedDetectsColorOnlyAtCenter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 79, 79))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	img.SetRGBA(39, 39, color.RGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := EncodePNG(&out, img); err != nil {
		t.Fatal(err)
	}
	if ihdrColorType(t, out.Bytes()) != 3 {
		t.Fatal("应识别网格抽样点之间的彩色中心像素")
	}
	requireSamePNGPixels(t, out.Bytes(), img)
}

func TestPNGIndexedDetectsColorOutsideSampleGrid(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 79, 79))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	// 中心与 16x16 网格抽样点都是白色，彩色像素位于二者之间。
	img.SetRGBA(41, 41, color.RGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := EncodePNG(&out, img); err != nil {
		t.Fatal(err)
	}
	if ihdrColorType(t, out.Bytes()) != 3 {
		t.Fatal("应识别网格抽样点之外的彩色像素")
	}
	requireSamePNGPixels(t, out.Bytes(), img)
}

func TestPNGIndexedPacksChangingRowsAndPartialBytes(t *testing.T) {
	for _, count := range []int{2, 4} {
		for width := 64; width < 72; width++ {
			img := image.NewRGBA(image.Rect(0, 0, width, 65))
			for y := range img.Rect.Dy() {
				for x := range width {
					img.SetRGBA(x, y, color.RGBA{R: 255, G: byte((x + y) % count), A: 255})
				}
			}
			var out bytes.Buffer
			if err := EncodePNG(&out, img); err != nil {
				t.Fatal(err)
			}
			if ihdrColorType(t, out.Bytes()) != 3 {
				t.Fatal("未使用索引编码")
			}
			requireSamePNGPixels(t, out.Bytes(), img)
		}
	}
}

func TestPNGIndexedFallsBackForHiddenColorsAndTransparency(t *testing.T) {
	for _, name := range []string{"fifth-color", "transparent", "fast-level"} {
		t.Run(name, func(t *testing.T) {
			source := fewColorPNGFixture(t, 321, 129)
			level, wantType := 0, byte(2)
			switch name {
			case "fifth-color":
				// 位于抽样点之间，仍必须被完整扫描发现。
				copy(source.Pix[source.Stride+4:], []byte{9, 8, 7, 255})
			case "transparent":
				clear(source.Pix[source.Stride+4 : source.Stride+8])
				wantType = 6
			case "fast-level":
				level = 1
			}
			var encoded bytes.Buffer
			if err := EncodePNGLevel(&encoded, source, level); err != nil {
				t.Fatal(err)
			}
			if typ := ihdrColorType(t, encoded.Bytes()); typ != wantType {
				t.Fatalf("PNG 颜色类型为 %d，期望 %d", typ, wantType)
			}
			requireSamePNGPixels(t, encoded.Bytes(), source)
		})
	}
}

func TestPNGPalettePackRejectsMissingColor(t *testing.T) {
	var palette pngPalette
	if !palette.add(0xffffffff) {
		t.Fatal("无法加入白色调色板项")
	}
	if palette.pack(make([]byte, 8), []byte{255, 0, 0, 255}, 1) {
		t.Fatal("调色板缺少颜色时应返回打包失败")
	}
}

type rejectPNGWriter struct{}

func (rejectPNGWriter) Write(data []byte) (int, error) {
	if len(data) == 8 && string(data[4:]) == "IDAT" {
		return 0, io.ErrClosedPipe
	}
	return len(data), nil
}

func TestPNGIndexedReturnsWriteErrorAndCanReuseEncoder(t *testing.T) {
	source := fewColorPNGFixture(t, 321, 129)
	if err := EncodePNG(rejectPNGWriter{}, source); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("期望写入错误，得到 %v", err)
	}
	var encoded bytes.Buffer
	if err := EncodePNG(&encoded, source); err != nil {
		t.Fatal(err)
	}
	requireSamePNGPixels(t, encoded.Bytes(), source)
}

func BenchmarkPNGFewColors(b *testing.B) {
	source := fewColorPNGFixture(b, 2520, 1890)
	for _, level := range []int{1, 0, 7} {
		b.Run(string(rune('0'+level)), func(b *testing.B) {
			var encoded bytes.Buffer
			b.ReportAllocs()
			for b.Loop() {
				encoded.Reset()
				if err := EncodePNGLevel(&encoded, source, level); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(encoded.Len()), "bytes/png")
		})
	}
}

func BenchmarkPNGPaletteScanFallback(b *testing.B) {
	const width, height = 1240, 1754
	for _, tc := range []struct {
		name string
		img  *image.RGBA
	}{
		{name: "complex-text", img: complexPNGFixture(width, height)},
		{name: "sparse-fifth-color", img: sparseFifthColorPNGFixture(width, height)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var encoded bytes.Buffer
			b.ReportAllocs()
			for b.Loop() {
				encoded.Reset()
				if err := EncodePNGCompact(&encoded, tc.img); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(encoded.Len()), "bytes/png")
		})
	}
}

func complexPNGFixture(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for y := 24; y+6 < height; y += 18 {
		for x := 32; x+5 < width; x += 7 {
			if (x/7+y/18)%5 == 0 {
				continue
			}
			for dy := range 3 {
				for dx := range 5 {
					img.SetRGBA(x+dx, y+dy, color.RGBA{
						R: uint8((x*13 + y*7) & 0xff),
						G: uint8((x*3 + y*29) & 0xff),
						B: uint8((x*17 + y*11) & 0xff),
						A: 255,
					})
				}
			}
		}
	}
	return img
}

func sparseFifthColorPNGFixture(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 0, G: 140, B: 207, A: 255}), image.Point{}, draw.Src)
	alt := color.RGBA{R: 59, G: 167, B: 219, A: 255}
	other := color.RGBA{R: 79, G: 176, B: 222, A: 255}
	for y := range height {
		row := img.Pix[y*img.Stride:][:width*4]
		marked := alt
		if y%2 == 0 {
			marked = other
		}
		copy(row[4*16:4*17], []byte{marked.R, marked.G, marked.B, marked.A})
	}
	last := (height - 1) * img.Stride
	copy(img.Pix[last+4*(width/2):], []byte{9, 8, 7, 255})
	return img
}
