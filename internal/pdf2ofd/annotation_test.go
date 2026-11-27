package pdf2ofd

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/pkg/creator"
)

func parseConvertedPage(t *testing.T, objects []string) *parser.Page {
	t.Helper()
	var output bytes.Buffer
	if err := Convert(t.Context(), assemblePDF(objects), &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ofd.Close() })
	page := ofd.Documents[0].Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestConvertRendersAnnotationAppearance(t *testing.T) {
	// 注解的外观流 /AP /N 必须绘制到页面上，并按 BBox→Rect 变换放置，
	// 否则带注解的页面（高亮、图章、方框等）会缺失内容。
	form := "1 0 0 rg 0 0 40 40 re f"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
		"<< /Length 3 >>\nstream\nq Q\nendstream",
		"<< /Type /Annot /Subtype /Square /Rect [10 10 50 50] /F 4 /AP << /N 6 0 R >> >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 40 40] /Length " + itoa(len(form)) + " >>\nstream\n" + form + "\nendstream",
	}
	page := parseConvertedPage(t, objects)
	found := false
	for _, item := range layerPaths(page.Content().Layer[0]) {
		if item.FillColor == nil || item.FillColor.Value == nil {
			continue
		}
		value := item.FillColor.Value.RGBA
		if value.R == 255 && value.G == 0 && value.B == 0 {
			found = true
			// Rect [10 10 50 50] → 边界宽高约 40pt * 25.4/72 = 14.1mm。
			if item.Boundary.Width < 14 || item.Boundary.Width > 14.2 {
				t.Fatalf("annotation boundary width = %g, want ~14.11", item.Boundary.Width)
			}
		}
	}
	if !found {
		t.Fatal("annotation appearance stream was not rendered")
	}
}

func TestAnnotationAppearanceClipsToBBoxWithMatrix(t *testing.T) {
	// ISO 32000-1 12.5.5、8.10.3：外观是 Form，定位后仍须应用 BBox 隐式裁剪；
	// OFD 使用 GB/T 33190—2016 8.4 的 Clips 保留该区域，Matrix 只能应用一次。
	form := "1 0 0 rg -10 -10 60 60 re f BT /F1 8 Tf 3 Tr 5 20 Td (Stamp) Tj ET"
	for _, matrix := range []string{"[1 0 0 1 0 0]", "[0 1 -1 0 50 10]"} {
		t.Run(matrix, func(t *testing.T) {
			pdf := assemblePDF([]string{
				"<< /Type /Catalog /Pages 2 0 R >>",
				"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
				"<< /Length 3 >>\nstream\nq Q\nendstream",
				"<< /Type /Annot /Subtype /Stamp /Rect [20 20 80 80] /F 4 /AP << /N 6 0 R >> >>",
				fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 40 40] /Matrix %s /Resources << /Font << /F1 7 0 R >> >> /Length %d >>\nstream\n%s\nendstream", matrix, len(form), form),
				"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
			})
			doc, page, _ := textFidelityConvert(t, pdf)
			paths := layerPaths(page.Content().Layer[0])
			if len(paths) != 1 || paths[0].Clips == nil {
				t.Fatal("注解外观未保留 BBox 裁剪")
			}
			texts := layerTexts(page.Content().Layer[0])
			var text strings.Builder
			for _, item := range texts {
				for _, code := range item.TextCode {
					text.WriteString(code.Value)
				}
			}
			if text.String() != "Stamp" {
				t.Fatalf("注解文字层未保留：%+v", texts)
			}
			assertPDFImportMatchesSource(t, pdf, doc, page)
			if text := strings.TrimSpace(textFidelityExtractPDF(t, textFidelityPDFOutput(t, doc, page))); text != "Stamp" {
				t.Fatalf("往返 PDF 文字 = %q，应为 Stamp", text)
			}
		})
	}
}

func TestAnnotationAppearanceFallbackHasStableStatePriority(t *testing.T) {
	p := pdfInterpreter{ctx: testPDFContext(t)}
	for _, tc := range []struct {
		name, state, want string
		states            []string
	}{
		{"selected_state", "Zulu", "Zulu", []string{"Zulu", "Alpha", "On", "Yes", "Off"}},
		{"on", "Missing", "On", []string{"Zulu", "Alpha", "On", "Yes", "Off"}},
		{"yes", "", "Yes", []string{"Zulu", "Alpha", "Yes", "Off"}},
		{"off", "", "Off", []string{"Zulu", "Alpha", "Off"}},
		{"named_fallback", "Missing", "Alpha", []string{"Zulu", "Alpha", "Middle"}},
		{"empty_name", "", "", []string{"Zulu", "", "Alpha"}},
		{"no_states", "", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := 0; i < 100; i++ {
				states := types.Dict{}
				for j, name := range tc.states {
					states[name] = *types.NewIndirectRef(j+10, 0)
				}
				annot := types.Dict{"AP": types.Dict{"N": states}}
				if tc.state != "" {
					annot["AS"] = types.Name(tc.state)
				}
				if got := p.annotationAppearance(annot); !reflect.DeepEqual(got, states[tc.want]) {
					t.Fatalf("iteration %d: selected=%v, want %v", i, got, states[tc.want])
				}
			}
		})
	}
}

func TestConvertAnnotationUnknownStateFallbackMatchesExplicitSelection(t *testing.T) {
	// 兼容缺少 AS 的外观字典：Zulu 为蓝色，Alpha 为红色；输出应稳定选择 Alpha。
	// 源显示参考显式指定 AS，避免把非规范输入交给参考阅读器任意兜底。
	pdfForState := func(state string) []byte {
		red, blue := "1 0 0 rg 0 0 40 40 re f", "0 0 1 rg 0 0 40 40 re f"
		return assemblePDF([]string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
			"<< /Length 3 >>\nstream\nq Q\nendstream",
			"<< /Type /Annot /Subtype /Square /Rect [10 10 50 50] /F 4 " + state + " /AP << /N << /Zulu 6 0 R /Alpha 7 0 R >> >> >>",
			"<< /Type /XObject /Subtype /Form /BBox [0 0 40 40] /Length " + itoa(len(blue)) + " >>\nstream\n" + blue + "\nendstream",
			"<< /Type /XObject /Subtype /Form /BBox [0 0 40 40] /Length " + itoa(len(red)) + " >>\nstream\n" + red + "\nendstream",
		})
	}
	doc, page, _ := textFidelityConvert(t, pdfForState(""))
	paths := layerPaths(page.Content().Layer[0])
	if len(paths) != 1 || paths[0].FillColor == nil || paths[0].FillColor.Value == nil || paths[0].FillColor.Value.R != 255 || paths[0].FillColor.Value.B != 0 {
		t.Fatalf("expected red Alpha appearance: %+v", paths)
	}
	assertPDFImportMatchesSource(t, pdfForState("/AS /Alpha"), doc, page)
}

func TestConvertRendersWidgetAppearance(t *testing.T) {
	appearance := "2 w 0 0 m 20 20 l S"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
		"<< /Length 3 >>\nstream\nq Q\nendstream",
		"<< /Type /Annot /Subtype /Widget /FT /Btn /Rect [10 10 30 30] /F 4 /AP << /N 6 0 R >> >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 20 20] /Length " + itoa(len(appearance)) + " >>\nstream\n" + appearance + "\nendstream",
	}
	page := parseConvertedPage(t, objects)
	paths := layerPaths(page.Content().Layer[0])
	if len(paths) != 1 || !paths[0].Stroke.Value(false) {
		t.Fatalf("widget appearance paths = %+v, want one stroked path", paths)
	}
}

func TestTencentPage2ImportsFooterWidgetIcons(t *testing.T) {
	path := "../../testdata/tencent/腾讯官方ESG报告.pdf"
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("PDF 测试文件不存在，跳过: %v", err)
		}
		t.Fatal(err)
	}
	ctx, err, _ := readPDFContext(t.Context(), data, model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	if err := api.ValidateContext(t.Context(), ctx); err != nil {
		t.Fatal(err)
	}
	options, _ := (Options{}).Normalize()
	page, _, err := convertPDFPage(t.Context(), ctx, 2, &creator.Document{},
		map[types.Object]pdfFontInfo{}, map[types.IndirectRef]pdfImageDataCache{},
		pdfPageGeometries(t.Context(), ctx), new(uint64),
		&conversionControl{ctx: t.Context(), options: options})
	if err != nil {
		t.Fatalf("convert PDF page 2: %v", err)
	}
	icons := 0
	for _, item := range page.Items {
		path, ok := item.(creator.Path)
		if !ok || !path.Stroke {
			continue
		}
		if path.X > 618 && path.X < 636 && path.Y > 362 && path.Y < 370 {
			icons++
		}
	}
	if icons < 3 {
		t.Fatalf("footer widget stroke paths = %d, want at least 3", icons)
	}
}

func TestConvertSkipsInvisibleAnnotationAppearance(t *testing.T) {
	form := "1 0 0 rg 0 0 40 40 re f"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
		"<< /Length 3 >>\nstream\nq Q\nendstream",
		"<< /Type /Annot /Subtype /Square /Rect [10 10 50 50] /F 5 /AP << /N 6 0 R >> >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 40 40] /Length " + itoa(len(form)) + " >>\nstream\n" + form + "\nendstream",
	}
	page := parseConvertedPage(t, objects)
	for _, path := range layerPaths(page.Content().Layer[0]) {
		if path.FillColor != nil && path.FillColor.Value != nil && path.FillColor.Value.R == 255 && path.FillColor.Value.G == 0 && path.FillColor.Value.B == 0 {
			t.Fatal("annotation with Invisible flag was rendered")
		}
	}
}

func TestConvertAnnotationGraphicsStackIsScoped(t *testing.T) {
	pageContent := "0 0 1 rg q 1 0 0 rg 0 0 10 10 re f"
	appearance := "Q 10 10 20 20 re f"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> /Contents 4 0 R /Annots [5 0 R] >>",
		"<< /Length " + itoa(len(pageContent)) + " >>\nstream\n" + pageContent + "\nendstream",
		"<< /Type /Annot /Subtype /Square /Rect [10 10 30 30] /F 4 /AP << /N 6 0 R >> >>",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 20 20] /Length " + itoa(len(appearance)) + " >>\nstream\n" + appearance + "\nendstream",
	}
	page := parseConvertedPage(t, objects)
	paths := layerPaths(page.Content().Layer[0])
	if len(paths) != 2 {
		t.Fatalf("path objects = %d, want page content and annotation appearance", len(paths))
	}
	color := paths[1].FillColor
	if color == nil || color.Value == nil || color.Value.R != 0 || color.Value.G != 0 || color.Value.B != 0 {
		t.Fatalf("annotation inherited page graphics stack: fill = %+v, want default black", color)
	}
}

func TestConvertAnnotationFontScopesToAppearanceResources(t *testing.T) {
	// 注解外观有自己的资源字典，允许使用与页面同名的字体资源（如 /F1）。
	// 若按资源名复用页面已缓存的字体，外观会误用页面字体并按错误编码解码，
	// 使图章/水印文字（如 "保密资料"）乱码或不可见。
	pageContent := "BT /F1 12 Tf 10 50 Td (A) Tj ET"
	appearance := "BT /F1 8 Tf 10 10 Td (A) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",         // 1
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>", // 2
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R /Annots [8 0 R] >>",                                              // 3
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",                                                                                                                      // 4 页面 /F1
		"<< /Length " + itoa(len(pageContent)) + " >>\nstream\n" + pageContent + "\nendstream",                                                                                        // 5
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding << /Type /Encoding /Differences [65 /Z] >> >>",                                                                 // 6 外观 /F1，码 65 映射为 Z
		"<< /Type /XObject /Subtype /Form /BBox [0 0 100 100] /Resources << /Font << /F1 6 0 R >> >> /Length " + itoa(len(appearance)) + " >>\nstream\n" + appearance + "\nendstream", // 7
		"<< /Type /Annot /Subtype /Stamp /Rect [0 0 100 100] /F 4 /AP << /N 7 0 R >> >>",                                                                                              // 8
	}
	page := parseConvertedPage(t, objects)
	var got []string
	for _, text := range layerTexts(page.Content().Layer[0]) {
		if len(text.TextCode) > 0 {
			got = append(got, text.TextCode[0].Value)
		}
	}
	for _, value := range got {
		if value == "Z" {
			return
		}
	}
	t.Fatalf("annotation text = %v, want Z (annotation must use its own /F1, not the page /F1)", got)
}

func TestConvertAppliesExtGStateOpacity(t *testing.T) {
	// ExtGState 的 ca/CA 是透明度的来源之一；忽略它会让半透明注解（如整页
	// 灰色背景）变成不透明色块。
	content := "q /GS1 gs 0 0 100 100 re f Q"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /ExtGState << /GS1 5 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /ExtGState /ca 0.5 >>",
	}
	page := parseConvertedPage(t, objects)
	paths := layerPaths(page.Content().Layer[0])
	if len(paths) == 0 {
		t.Fatal("extgstate path not emitted")
	}
	alpha := paths[0].Alpha
	if alpha == nil {
		t.Fatal("path Alpha is nil, want OFD alpha for ca=0.5")
	}
	// OFD 图元 Alpha 是不透明度：ca=0.5 → 不透明度 0.5 → Alpha 128。
	if *alpha < 126 || *alpha > 130 {
		t.Fatalf("path Alpha = %d, want ~128", *alpha)
	}
}
