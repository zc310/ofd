package image

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/ocr"
	"github.com/zc310/ofd/pkg/converter"
)

func TestReadInputBorrowsByteSlice(t *testing.T) {
	data := []byte("原始图片字节")
	got, err := readInput(t.Context(), data, int64(len(data)))
	if err != nil || len(got) != len(data) || &got[0] != &data[0] {
		t.Fatalf("字节输入被复制或读取失败: %v", err)
	}
}

func compressedTestImage(tb testing.TB, format string, size int) []byte {
	tb.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size/2))
	for y := range size / 2 {
		for x := range size {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 100, A: 255})
		}
	}
	var data bytes.Buffer
	if format == "jpeg" {
		if err := jpeg.Encode(&data, img, &jpeg.Options{Quality: 85}); err != nil {
			tb.Fatal(err)
		}
	} else {
		// 明确采用不同于默认编码器的压缩级别，避免重编码恰巧得到相同字节。
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err := encoder.Encode(&data, img); err != nil {
			tb.Fatal(err)
		}
	}
	return data.Bytes()
}

func TestTextOffPreservesCompressedImagesAndInputBytes(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		for _, archive := range []bool{false, true} {
			t.Run(format+map[bool]string{false: "/single", true: "/zip"}[archive], func(t *testing.T) {
				data := compressedTestImage(t, format, 32)
				input := data
				if archive {
					input = zipTestData(t, zipTestEntry{name: "page." + format, data: data})
				}
				snapshot := bytes.Clone(input)
				var output bytes.Buffer
				var err error
				if archive {
					err = ConvertZIP(t.Context(), input, &output, WithTextMode(TextOff))
				} else {
					err = Convert(t.Context(), input, &output, WithTextMode(TextOff))
				}
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(input, snapshot) {
					t.Fatal("转换修改了调用方输入")
				}
				files, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
				if err != nil {
					t.Fatal(err)
				}
				extension, formatName := ".png", "PNG"
				if format == "jpeg" {
					extension, formatName = ".jpg", "JPEG"
				}
				foundImage, foundFormat := false, false
				for _, file := range files.File {
					reader, err := file.Open()
					if err != nil {
						t.Fatal(err)
					}
					content, err := io.ReadAll(reader)
					_ = reader.Close()
					if err != nil {
						t.Fatal(err)
					}
					if strings.HasSuffix(file.Name, extension) {
						foundImage = true
						if !bytes.Equal(content, data) {
							t.Fatal("无 OCR 的图片资源被重新编码")
						}
					}
					if strings.HasSuffix(file.Name, ".xml") && bytes.Contains(content, []byte(`Format="`+formatName+`"`)) {
						foundFormat = true
					}
				}
				if !foundImage || !foundFormat {
					t.Fatalf("缺少原始图片或正确的格式声明: image=%v format=%v", foundImage, foundFormat)
				}
			})
		}
	}
}

type countingImageEngine struct{ calls int }

func (e *countingImageEngine) Recognize(_ context.Context, img image.Image) ([]ocr.TextBlock, error) {
	e.calls++
	if img.Bounds().Dx() == 0 {
		return nil, errors.New("OCR 未接收到解码图像")
	}
	return nil, nil
}

func TestImagePassthroughStillEnforcesPixelLimitsAndOCRDecodes(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		data := compressedTestImage(t, format, 32)
		var output bytes.Buffer
		err := Convert(t.Context(), data, &output, WithTextMode(TextOff), WithMaxPagePixels(10))
		if err == nil || !strings.Contains(err.Error(), "像素") || output.Len() != 0 {
			t.Fatalf("原始图片复用绕过像素限制: %v", err)
		}
		engine := &countingImageEngine{}
		if err := Convert(t.Context(), data, io.Discard, WithOCREngine(engine)); err != nil {
			t.Fatal(err)
		}
		if engine.calls != 1 {
			t.Fatalf("OCR 调用次数=%d，期望 1", engine.calls)
		}
	}
}

func TestImagePassthroughPreservesRasterPDFAndTextOutput(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		t.Run(format, func(t *testing.T) {
			data := compressedTestImage(t, format, 32)
			var previous *image.RGBA
			for _, mode := range []TextMode{TextOff, TextInvisible} {
				var ofd bytes.Buffer
				if err := Convert(t.Context(), data, &ofd, WithDPI(25.4), WithOCREngine(nil), WithTextMode(mode)); err != nil {
					t.Fatal(err)
				}
				var raster, pdf, text bytes.Buffer
				if err := converter.Encode(t.Context(), "png", ofd.Bytes(), &raster, converter.DPI(25.4)); err != nil {
					t.Fatal(err)
				}
				if err := converter.PDF(t.Context(), ofd.Bytes(), &pdf); err != nil {
					t.Fatal(err)
				}
				if err := converter.Text(t.Context(), ofd.Bytes(), &text); err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(pdf.Bytes(), []byte("%PDF-")) || text.Len() != 0 {
					t.Fatal("复用原始图片后 PDF 或文字提取结果异常")
				}
				decoded, err := png.Decode(bytes.NewReader(raster.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				pixels := image.NewRGBA(decoded.Bounds())
				draw.Draw(pixels, pixels.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
				if previous != nil && (pixels.Bounds() != previous.Bounds() || !bytes.Equal(pixels.Pix, previous.Pix)) {
					t.Fatal("复用原始图片与完整解码路径的渲染像素不同")
				}
				previous = pixels
			}
		})
	}
}

func BenchmarkImageImportWithoutOCR(b *testing.B) {
	for _, format := range []string{"png", "jpeg"} {
		data := compressedTestImage(b, format, 2048)
		for _, mode := range []TextMode{TextOff, TextInvisible} {
			b.Run(format+"/"+string(mode), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					// Engine=nil 排除 OCR 开销；invisible 保留完整解码和 PNG 重编码路径供比较。
					if err := Convert(b.Context(), data, io.Discard, WithOCREngine(nil), WithTextMode(mode)); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
