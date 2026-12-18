package pdf2ofd

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"

	"github.com/zc310/ofd/internal/parser"
)

func TestInlineImageRawDataPreservesEmbeddedEIAndRowPadding(t *testing.T) {
	for _, tc := range []struct {
		name, dict, data string
	}{
		{"rgb", "/W 2 /H 2 /CS /RGB /BPC 8", "\xff EI \x00\xff\x00\x00\x00\xff\x00"},
		{"gray", "/W 5 /H 1 /BPC 8", " EI \r"},
		{"packed_rows", "/W 9 /H 2 /BPC 1", " EI "},
		{"mask", "/W 9 /H 2 /IM true", " EI "},
		{"full_keys", "/Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8", "\xff EI \x00\xff\x00\x00\x00\xff\x00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := "q 100 0 0 100 30 30 cm BI " + tc.dict + " ID " + tc.data + "\r\nEI Q 10 10 5 5 re f"
			tokens := newPDFContentTokenizer([]byte(content[bytes.Index([]byte(content), []byte("BI "))+3:]))
			p := &pdfInterpreter{}
			_, data, err := tokens.inlineImage(func(dict map[string]any) (int64, error) {
				return p.inlineImageRawLength(inlineImageStream(dict))
			})
			if err != nil || !bytes.Equal(data, []byte(tc.data)) {
				t.Fatalf("data = %x, %v; want %x", data, err, tc.data)
			}
			pdf := embeddedTextPDF(content)
			_, page, _ := textFidelityConvert(t, pdf)
			if got := len(layerImages(page.Content().Layer[0])); got != 1 {
				t.Fatalf("images = %d, want 1", got)
			}
			if got := len(layerPaths(page.Content().Layer[0])); got != 1 {
				t.Fatalf("following paths = %d, want 1", got)
			}
		})
	}
}

func TestInlineImageRawLengthChecksBeforeReadingData(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		limit         int64
	}{
		{"limit", "BI /W 5 /H 1 /BPC 8 ID  EI \r EI", 4},
		{"truncated", "BI /W 100 /H 100 /BPC 8 ID x EI", 0},
		{"missing_end", "BI /W 1 /H 1 /BPC 8 ID x Q", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options, err := (Options{Limits: Limits{MaxStreamBytes: tc.limit}}).Normalize()
			if err != nil {
				t.Fatal(err)
			}
			control := &conversionControl{ctx: t.Context(), options: options}
			tokens := newPDFContentTokenizer([]byte(tc.content[len("BI "):]))
			tokens.control = control
			p := &pdfInterpreter{control: control}
			_, _, err = tokens.inlineImage(func(dict map[string]any) (int64, error) {
				return p.inlineImageRawLength(inlineImageStream(dict))
			})
			if err == nil {
				t.Fatal("expected inline data framing to fail")
			}
			if tc.limit > 0 {
				var limit *LimitError
				if !errors.As(err, &limit) || limit.Resource != "stream_bytes" || limit.Actual != 5 {
					t.Fatalf("err=%v, want stream_bytes limit at 5 bytes", err)
				}
			}
			var out bytes.Buffer
			err = ConvertWithOptions(t.Context(), embeddedTextPDF(tc.content), &out, "", options)
			if err == nil || out.Len() != 0 {
				t.Fatalf("err=%v output=%d, want failure before output", err, out.Len())
			}
			if tc.limit > 0 && !errors.Is(err, ErrLimitExceeded) {
				t.Fatalf("err=%v, want limit error", err)
			}
		})
	}
}

// 非规范文件缺少 EI 前的空白时，只按已知原始数据长度定位，不吞掉末尾像素。
func TestInlineImageMissingSeparatorUsesExactRawLength(t *testing.T) {
	content := "q 100 0 0 100 30 30 cm BI /W 2 /H 1 /BPC 8 ID \x01 EI Q 10 10 5 5 re f"
	tokens := newPDFContentTokenizer([]byte("/W 2 /H 1 /BPC 8 ID \x01 EI Q"))
	p := &pdfInterpreter{}
	_, data, err := tokens.inlineImage(func(dict map[string]any) (int64, error) {
		return p.inlineImageRawLength(inlineImageStream(dict))
	})
	if err != nil || !bytes.Equal(data, []byte{1, ' '}) || !tokens.inlineNoSpace {
		t.Fatalf("数据=%x 缺少分隔符=%v 错误=%v", data, tokens.inlineNoSpace, err)
	}
	pdf := embeddedTextPDF(content)
	for _, strict := range []bool{false, true} {
		var output bytes.Buffer
		var diagnostics []Diagnostic
		err := ConvertWithOptions(t.Context(), pdf, &output, "", Options{
			Strict: strict, OnDiagnostic: func(d Diagnostic) { diagnostics = append(diagnostics, d) },
		})
		if len(diagnostics) != 1 || diagnostics[0].Code != "image.inline_separator" {
			t.Fatalf("strict=%v 诊断=%+v", strict, diagnostics)
		}
		if strict {
			if !errors.Is(err, ErrUnsupported) || output.Len() != 0 {
				t.Fatalf("严格模式错误=%v 输出=%d", err, output.Len())
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		doc, err := parser.NewOFD(output.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		page := doc.Documents[0].Pages[0]
		if err := page.EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
		if got := len(layerImages(page.Content().Layer[0])); got != 1 {
			t.Fatalf("图像数量=%d", got)
		}
		if got := len(layerPaths(page.Content().Layer[0])); got != 1 {
			t.Fatalf("后续路径数量=%d", got)
		}
	}
}

func TestInlineImageResolvesNamedColorSpaceForRawLength(t *testing.T) {
	data := bytes.Repeat([]byte{255, 0, 0}, 100*100)
	copy(data, " EI ")
	content := "q 100 0 0 100 30 30 cm BI /W 100 /H 100 /CS /Custom /BPC 8 ID " + string(data) + " EI Q"
	pdf := assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /ColorSpace << /Custom /DeviceRGB >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
	})
	doc, page, _ := textFidelityConvert(t, pdf)
	assertPDFImportMatchesSource(t, pdf, doc, page)
}

func TestInlineImagePreservesPredictorDecodeParameters(t *testing.T) {
	// ISO 32000-1 7.4.4.2、8.9.7：每行的两个常量区域应还原为灰度 20、200，
	// DP 字典与过滤器数组中的对应项都必须传给解码器。使用足够大的图像，
	// 避免往返 PDF 的插值边界掩盖预测器像素值的验证。
	row := make([]byte, 100)
	row[0], row[50] = 20, 180
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(bytes.Repeat(row, 100)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	parameters := "<< /Predictor 2 /Colors 1 /BitsPerComponent 8 /Columns 100 >>"
	for _, tc := range []struct {
		name, filters, data string
	}{
		{"short_dictionary", "/F /Fl /DP " + parameters, compressed.String()},
		{"full_dictionary", "/Filter /FlateDecode /DecodeParms " + parameters, compressed.String()},
		{"filter_array", "/F [/Fl] /DP [" + parameters + "]", compressed.String()},
		{"filter_chain", "/F [/AHx /Fl] /DP [null " + parameters + "]", hex.EncodeToString(compressed.Bytes()) + ">"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			content := "q 100 0 0 100 30 30 cm BI /W 100 /H 100 /CS /G /BPC 8 " + tc.filters + " ID " + tc.data + " EI Q"
			pdf := embeddedTextPDF(content)
			doc, page, _ := textFidelityConvert(t, pdf)
			images := layerImages(page.Content().Layer[0])
			if len(images) != 1 {
				t.Fatalf("内联预测器图像数量 = %d，应为 1", len(images))
			}
			// 固定灰度断言不依赖外部阅读器；独立阅读器对照另外覆盖往返 PDF。
			img := textFidelityRaster(t, doc, page)
			for _, sample := range []struct {
				x    int
				gray uint8
			}{{80, 20}, {220, 200}} {
				got := img.RGBAAt(sample.x, 200)
				if got.R != sample.gray || got.G != sample.gray || got.B != sample.gray || got.A != 255 {
					t.Fatalf("预测器还原后的灰度 = %v，应为 %d", got, sample.gray)
				}
			}
			assertPDFImportMatchesSource(t, pdf, doc, page)
		})
	}
}
