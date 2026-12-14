package pdf2ofd

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	fontparser "github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/goregular"
)

// 样本由 issue #9 提供，使用 Go-Medium 字体构造非标准恒等 cmap：
func TestSimpleFontAmbiguousCmapPreservesGlyphsAndText(t *testing.T) {
	const path = "../../testdata/pdf2ofd/issues/issue-9/repro.pdf"
	pdf, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少 PDF 样本：%s", path)
	}
	if err != nil {
		t.Fatal(err)
	}
	doc, page, _ := textFidelityConvert(t, pdf)
	texts := layerTexts(page.Content().Layer[0])
	var text strings.Builder
	var glyphs []int
	for _, object := range texts {
		for _, code := range object.TextCode {
			text.WriteString(code.Value)
		}
		for _, transform := range object.CGTransform {
			glyphs = append(glyphs, transform.Glyphs...)
		}
	}
	if text.String() != "0123456789测试字" {
		t.Fatalf("文字 = %q", text.String())
	}
	want := []int{12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 28, 29, 30}
	if !reflect.DeepEqual(glyphs, want) {
		t.Fatalf("字形 = %v，期望 %v", glyphs, want)
	}
	assertPDFImportMatchesSource(t, pdf, doc, page)
	if got := strings.Join(strings.Fields(textFidelityExtractPDF(t, textFidelityPDFOutput(t, doc, page))), ""); got != text.String() {
		t.Fatalf("往返 PDF 文字 = %q", got)
	}
}

func TestSimpleFontWidthArbitrationRequiresUnambiguousMatch(t *testing.T) {
	sfnt, err := fontparser.ParseSFNT(goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	narrow, wide := sfnt.GlyphIndex('i'), sfnt.GlyphIndex('W')
	scale := 1000 / float64(sfnt.Head.UnitsPerEm)
	narrowWidth := float64(sfnt.GlyphAdvance(narrow)) * scale
	wideWidth := float64(sfnt.GlyphAdvance(wide)) * scale
	for _, tc := range []struct {
		name   string
		widths map[int]float64
		want   bool
	}{
		{"原始代码字宽匹配", map[int]float64{12: narrowWidth}, true},
		{"Unicode字宽匹配", map[int]float64{12: wideWidth}, false},
		{"均不匹配", map[int]float64{12: 2000}, false},
		{"缺少字宽", nil, false},
		{"零字宽", map[int]float64{12: 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			font := pdfFontInfo{sfnt: sfnt, widths: tc.widths}
			if got := pdfRawGlyphWidthMatches(font, 12, wide, narrow); got != tc.want {
				t.Fatalf("选择原始字形 = %v，期望 %v", got, tc.want)
			}
		})
	}
	font := pdfFontInfo{sfnt: sfnt, widths: map[int]float64{12: narrowWidth}}
	if pdfRawGlyphWidthMatches(font, 12, narrow, narrow) {
		t.Fatal("两个候选均匹配时不应选择原始字形")
	}
}
