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
