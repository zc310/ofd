package pdf2ofd

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func optionalContentPDF(membership string) []byte {
	content := "/Visible Do /Optional Do"
	red := "1 0 0 rg 0 0 50 50 re f"
	blue := "0 0 1 rg 50 0 50 50 re f"
	return assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [8 0 R 9 0 R] /D << /ON [8 0 R] /OFF [9 0 R] /Order [8 0 R 9 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /Visible 5 0 R /Optional 6 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >> /OC 8 0 R /Length %d >>\nstream\n%s\nendstream", len(red), red),
		fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >> /OC 7 0 R /Length %d >>\nstream\n%s\nendstream", len(blue), blue),
		membership,
		"<< /Type /OCG /Name (visible) >>",
		"<< /Type /OCG /Name (hidden) >>",
	})
}

func TestXObjectOptionalContentDefaultVisibility(t *testing.T) {
	tests := []struct {
		name, membership string
		visible          bool
	}{
		{"hidden_group", "<< /Type /OCMD /OCGs 9 0 R >>", false},
		{"any_on", "<< /Type /OCMD /OCGs [8 0 R 9 0 R] /P /AnyOn >>", true},
		{"all_on", "<< /Type /OCMD /OCGs [8 0 R 9 0 R] /P /AllOn >>", false},
		{"any_off", "<< /Type /OCMD /OCGs [8 0 R 9 0 R] /P /AnyOff >>", true},
		{"all_off", "<< /Type /OCMD /OCGs [8 0 R 9 0 R] /P /AllOff >>", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := Convert(t.Context(), optionalContentPDF(tc.membership), &output, ""); err != nil {
				t.Fatal(err)
			}
			xml := extractPageContent(t, output.Bytes())
			if !strings.Contains(xml, `Value="255 0 0"`) {
				t.Fatal("默认开启的图层未绘制")
			}
			if got := strings.Contains(xml, `Value="0 0 255"`); got != tc.visible {
				t.Fatalf("蓝色图层可见 = %v，预期 %v", got, tc.visible)
			}
		})
	}
}

func TestXObjectOptionalContentExpressionIsUnknown(t *testing.T) {
	p := pdfInterpreter{ctx: &model.Context{XRefTable: &model.XRefTable{}}}
	object := types.Dict{"Type": types.Name("OCMD"), "VE": types.Array{types.Name("Not"), types.NewIndirectRef(1, 0)}}
	if _, known := p.optionalContentVisible(object, nil, 0); known {
		t.Fatal("不支持的可见性表达式不应被判定为确定")
	}
}

func TestMarkedOptionalContentKeepsStateAndHidesNestedPaint(t *testing.T) {
	content := "/OC /Hidden BDC 1 0 0 rg 0 0 100 100 re f /Span BMC /Fm Do EMC " +
		"BI /W 1 /H 1 /BPC 8 /CS /RGB ID \xff\x00\x00 EI EMC " +
		"10 10 20 20 re f /OC /Visible BDC 0 0 1 rg 40 10 20 20 re f EMC " +
		"BT /F1 10 Tf 10 70 Td /OC /Hidden BDC (hidden) Tj EMC (shown) Tj ET"
	form := "0 1 0 rg 0 0 100 100 re f"
	pdf := assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [7 0 R 8 0 R] /D << /OFF [8 0 R] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /Properties << /Visible 7 0 R /Hidden 8 0 R >> /XObject << /Fm 6 0 R >> /Font << /F1 9 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< >>",
		fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << >> /Length %d >>\nstream\n%s\nendstream", len(form), form),
		"<< /Type /OCG /Name (visible) >>",
		"<< /Type /OCG /Name (hidden) >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	})
	ofd, page, data := transparencyConvert(t, pdf)
	xml := extractPageContent(t, data)
	if strings.Contains(xml, "hidden") || strings.Contains(xml, "ImageObject") || strings.Contains(xml, `Value="0 255 0"`) {
		t.Fatal("隐藏图层包含可见的文字、图片或 Form")
	}
	if !strings.Contains(xml, `Value="255 0 0"`) || !strings.Contains(xml, `Value="0 0 255"`) || !strings.Contains(xml, "shown") {
		t.Fatal("隐藏区内的图形状态或后续可见内容丢失")
	}
	img := textFidelityRaster(t, ofd, page)
	transparencyCompareSource(t, pdf, img, "source")
	roundtrip := textFidelityPDFOutput(t, ofd, page)
	if text := textFidelityExtractPDF(t, roundtrip); strings.Contains(text, "hidden") || !strings.Contains(text, "shown") {
		t.Fatalf("往返 PDF 文字不符合可见状态：%q", text)
	}
	transparencyCompareSource(t, roundtrip, img, "roundtrip")
}
