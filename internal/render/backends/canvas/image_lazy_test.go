package canvas

import (
	"bytes"
	"image"
	"image/png"
	"testing"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/imageasset"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func TestCanvasImageReusesEncodedBytes(t *testing.T) {
	for _, tc := range []struct {
		format string
		data   []byte
	}{
		{"jpeg", encodeJPEG(t)},
		{"png", encodePNG(t)},
	} {
		t.Run(tc.format, func(t *testing.T) {
			lazy := imageasset.NewEncodedImage(tc.format, tc.data)
			converted, ok := canvasImage(lazy).(*cimage.Image)
			if !ok || len(converted.Bytes) != len(tc.data) || &converted.Bytes[0] != &tc.data[0] {
				t.Fatal("canvas 图片应直接引用原始编码字节")
			}
			if again := canvasImage(lazy); again != converted {
				t.Fatal("canvas 图片转换结果应被缓存复用")
			}
		})
	}
}

func TestPDFJPEGDrawAndClipDoNotDecodePixels(t *testing.T) {
	data := encodeJPEG(t)
	for _, clipped := range []bool{false, true} {
		t.Run(map[bool]string{false: "绘制", true: "裁剪"}[clipped], func(t *testing.T) {
			lazy := imageasset.NewEncodedImage("jpeg", data)
			converted, ok := canvasImage(lazy).(*cimage.Image)
			if !ok {
				t.Fatal("JPEG 未保留编码包装")
			}
			scene := canvas.New(10, 10)
			backend := newCanvasBackend(canvas.NewContext(scene))
			if clipped {
				clip := canvas.Rectangle(2, 2).Translate(1, 1)
				clipping, ok := backend.(*canvasBackend)
				if !ok {
					t.Fatal("canvas 后端不支持图片裁剪")
				}
				clipping.ImageClipper()(lazy, canvas.Identity, clip)
			} else {
				backend.RenderImage(lazy, canvas.Identity)
			}
			var output bytes.Buffer
			writer, err := newCanvasPDFDocument(&output, drawing.PDFOptions{Compress: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := writer.AddPage(canvasVectorSurface{c: scene}, nil); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(output.Bytes(), data) {
				t.Fatal("PDF 未保留原始 JPEG 字节")
			}
			// 输出完成后截断数据；若此前已解码，缓存会让这次读取错误地成功。
			converted.Bytes = data[:len(data)-10]
			if _, err := converted.Image(); err == nil {
				t.Fatal("截断 JPEG 完整解码应失败")
			}
		})
	}
}

func TestCanvasImageDefersPixelDecodeAndPreservesDecodeError(t *testing.T) {
	data := encodePNG(t)
	// 保留合法图片头和像素数据，移除必需的 IEND；配置可读但完整解码必须失败。
	data = data[:len(data)-12]
	lazy := imageasset.NewEncodedImage("png", data)
	converted, ok := canvasImage(lazy).(*cimage.Image)
	if !ok {
		t.Fatal("只读取图片头时不应提前解码或退回原包装")
	}
	for range 2 {
		if _, err := converted.Image(); err == nil {
			t.Fatal("按需读取像素时必须返回并缓存解码错误")
		}
	}
}

func TestCanvasImageKeepsGrayscaleImageUnwrapped(t *testing.T) {
	// 灰度 PNG 若走 canvas 快路径会被解码成 *image.Gray，随后被 Go 的 JPEG
	// 编码器写成单通道灰度 JPEG，而 PDF 字典固定声明 DeviceRGB，解码错位会
	// 让整幅图重复或花屏；灰度图必须保留为 EncodedImage 走通用 RGB 编码。
	var gray bytes.Buffer
	if err := png.Encode(&gray, image.NewGray(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	lazyGray := imageasset.NewEncodedImage("png", gray.Bytes())
	if converted := canvasImage(lazyGray); converted != image.Image(lazyGray) {
		t.Fatal("灰度图片不应被转换为 canvas/image.Image")
	}

	var rgb bytes.Buffer
	if err := png.Encode(&rgb, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	lazyRGB := imageasset.NewEncodedImage("png", rgb.Bytes())
	if converted := canvasImage(lazyRGB); converted == image.Image(lazyRGB) {
		t.Fatal("彩色图片应被转换为 canvas/image.Image")
	}
}
