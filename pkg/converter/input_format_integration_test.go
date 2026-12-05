package converter_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
	"testing/iotest"

	"github.com/hhrutter/tiff"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/converter"
	_ "github.com/zc310/ofd/pkg/converter/import/image"
	_ "github.com/zc310/ofd/pkg/converter/import/pdf"
	"github.com/zc310/ofd/pkg/creator"
)

func TestConvertAutoDetectsRegisteredImageAndPDFImporters(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for _, format := range []string{"png", "jpeg", "tiff", "pdf"} {
		t.Run(format, func(t *testing.T) {
			var encoded bytes.Buffer
			var err error
			switch format {
			case "png":
				err = png.Encode(&encoded, img)
			case "jpeg":
				err = jpeg.Encode(&encoded, img, nil)
			case "tiff":
				err = tiff.Encode(&encoded, img, &tiff.Options{})
			case "pdf":
				_, err = encoded.Write(testutil.MinimalPDF([]byte("BT /F1 12 Tf 10 20 Td (Hello) Tj ET"), 40, 30))
			}
			if err != nil {
				t.Fatal(err)
			}
			data := encoded.Bytes()
			for _, input := range []any{data, bytes.NewReader(data), iotest.OneByteReader(bytes.NewReader(data))} {
				var output bytes.Buffer
				if err := converter.Convert(t.Context(), "", "ofd", input, &output); err != nil {
					t.Fatalf("%T 输入导入失败: %v", input, err)
				}
				doc, err := parser.NewOFD(output.Bytes())
				if err != nil {
					t.Fatal(err)
				}
				if len(doc.Documents) != 1 || len(doc.Documents[0].Pages) != 1 {
					t.Error("导入结果不是单页 OFD")
				}
				if err := doc.Close(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestConvertAutoDetectsOFDBytesAndReaders(t *testing.T) {
	data, err := creator.Marshal(creator.Document{ID: "auto-ofd", Pages: []creator.Page{{}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []any{data, bytes.NewReader(data), iotest.OneByteReader(bytes.NewReader(data))} {
		var output bytes.Buffer
		if err := converter.Convert(t.Context(), "", "pdf", input, &output); err != nil {
			t.Fatalf("%T 输入导出失败: %v", input, err)
		}
		if !bytes.HasPrefix(output.Bytes(), []byte("%PDF-")) {
			t.Fatal("自动识别 OFD 后未输出 PDF")
		}
	}
}

func TestConvertAutoDetectionRejectsUnknownAndIncompleteHeaders(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("%PDF"), []byte("\x89PNG"), []byte("\xff\xd8"), []byte("II\x2a"), []byte("unknown")} {
		for _, input := range []any{data, bytes.NewReader(data)} {
			var output bytes.Buffer
			err := converter.Convert(t.Context(), "", "ofd", input, &output)
			if err == nil || output.Len() != 0 {
				t.Fatalf("不完整输入 %q（%T）未在写出前拒绝: %v", data, input, err)
			}
		}
	}
}

func TestImageSnifferRecognizesBothTIFFByteOrders(t *testing.T) {
	importer, ok := converter.ImporterByName("tiff")
	if !ok {
		t.Fatal("TIFF 导入器未注册")
	}
	sniffer, ok := importer.(converter.Sniffer)
	if !ok {
		t.Fatal("TIFF 导入器未实现内容识别")
	}
	for _, header := range [][]byte{[]byte("II\x2a\x00"), []byte("MM\x00\x2a")} {
		if !sniffer.Sniff(header) {
			t.Fatalf("未识别经典 TIFF 头部: %v", header)
		}
	}
}

func TestConvertAutoDetectedImageCanBeExportedAgain(t *testing.T) {
	var input bytes.Buffer
	if err := png.Encode(&input, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"pdf", "png", "text"} {
		t.Run(target, func(t *testing.T) {
			var output bytes.Buffer
			err := converter.Convert(t.Context(), "", target, bytes.NewReader(input.Bytes()), &output, converter.DPI(72))
			if err != nil {
				t.Fatal(err)
			}
			if target == "pdf" && !bytes.HasPrefix(output.Bytes(), []byte("%PDF-")) {
				t.Fatal("图片未转换为 PDF")
			}
			if target == "png" {
				if _, err := png.Decode(bytes.NewReader(output.Bytes())); err != nil {
					t.Fatalf("图片未转换为有效 PNG: %v", err)
				}
			}
		})
	}
}
