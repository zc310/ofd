package compare

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCreationDateOnlyRequiresAllOtherBytesToMatch(t *testing.T) {
	requirePoppler(t)
	makeInput := func(date, producer string) string {
		path := writeStructureObjects(t, []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 1 /Kids [3 0 R] >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 160 90] /Resources << >> >>", fmt.Sprintf("<< /CreationDate (%s) /Producer (%s) >>", date, producer)})
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.Replace(data, []byte("/Root 1 0 R"), []byte("/Root 1 0 R /Info 4 0 R"), 1)
		path = filepath.Join(t.TempDir(), "info.pdf")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	before := makeInput("D:20261202151053+0800", "A")
	for _, producer := range []string{"A", "B"} {
		r, err := PDFFiles(t.Context(), []string{before, makeInput("D:20261202153212+0800", producer)}, PDFOptions{Structure: true})
		if err != nil {
			t.Fatal(err)
		}
		f := r.Comparisons[0].PDFStructure.CreationDateOnly
		if (f != nil) != (producer == "A") {
			t.Fatalf("生成软件 %s，创建时间归因 %+v", producer, f)
		}
	}
}

func structureStream(content, dict string) string {
	return fmt.Sprintf("<< /Length %d %s >>\nstream\n%s\nendstream", len(content), dict, content)
}

func TestPDFStructureComparesDecodedProgramsAfterResourceRenamingAndRepacking(t *testing.T) {
	requirePoppler(t)
	makeInput := func(repack bool) string {
		content := "BT /F1 12 Tf (Hello) Tj ET"
		ref, font, contents := "4 0 R", "F1", "5 0 R"
		objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 1 /Kids [3 0 R] >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", structureStream(content, "")}
		if repack {
			var b bytes.Buffer
			w := zlib.NewWriter(&b)
			if _, err := w.Write([]byte("BT /Other 12.000 Tf % note\n")); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			objects[3] = structureStream(b.String(), "/Filter /FlateDecode")
			objects[4] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"
			objects = append(objects, structureStream("<48656c6c6f> Tj ET", ""))
			ref, font, contents = "5 0 R", "Other", "[4 0 R 6 0 R]"
		}
		objects[2] = fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents %s /Resources << /Font << /%s %s >> >> >>", contents, font, ref)
		return writeStructureObjects(t, objects)
	}
	r, err := PDFFiles(t.Context(), []string{makeInput(false), makeInput(true)}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if !*c.AllChecksEqual || c.PDFStructure.FileBytesEqual || len(c.PDFStructure.Sources) != 3 {
		t.Fatalf("重打包后的结果 %+v", c)
	}
}

func TestPDFStructureFindsSharedMaskValueInsideForm(t *testing.T) {
	requirePoppler(t)
	input := func(decode string) string {
		page := "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << /XObject << /F 6 0 R >> >> /Contents 5 0 R >>"
		return writeStructureObjects(t, []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >>", page, page, structureStream("/F Do", ""), structureStream("/F Do", "/Type /XObject /Subtype /Form /BBox [0 0 1 1] /Resources << /XObject << /F 7 0 R >> >>"), structureStream("\x80", "/Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceGray /Mask 8 0 R"), structureStream("\x80", "/Subtype /Image /Width 1 /Height 1 /ImageMask true /Decode "+decode)})
	}
	paths := []string{input("[0 1]"), input("[1 0]")}
	for _, selection := range []string{"", "2"} {
		opts := PDFOptions{Structure: true, Pages: selection}
		r, err := PDFFiles(t.Context(), paths, opts)
		if err != nil {
			t.Fatal(err)
		}
		c := r.Comparisons[0]
		if !c.Equal || *c.AllChecksEqual || len(c.PDFStructure.ResourceChanges) != 1 {
			t.Fatalf("遮罩字段: %+v", c.PDFStructure)
		}
		f := c.PDFStructure.ResourceChanges[0]
		if f.Path != "/Resources/XObject/F/Resources/XObject/F/Mask/Decode" || *f.After != "[1 0]" || len(f.Pages) != len(c.Pages) {
			t.Fatalf("共享资源: %+v", f)
		}
		for _, format := range []string{"json", "text", "markdown", "html"} {
			var buf bytes.Buffer
			if err := WriteReport(&buf, r, format); err != nil || !strings.Contains(buf.String(), f.Path) {
				t.Fatalf("%s 未展示字段: %v", format, err)
			}
		}
	}
}

func TestPDFStructureRegionReportsOmitSourceAndOperandValues(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("secret-A")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("secret-B") + " q Q"})
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true, IgnoreRegions: []IgnoreRegion{{Width: 200, Height: 200}}})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if !c.Equal || *c.AllChecksEqual || !c.PDFStructure.DetailsHidden || len(c.PDFStructure.Sources) > 0 || len(c.Pages[0].PDFStructure.Programs) > 0 {
		t.Fatal("遮盖未生效")
	}
	for _, format := range []string{"json", "html", "markdown", "text"} {
		var buf bytes.Buffer
		if err := WriteReport(&buf, r, format); err != nil || strings.Contains(buf.String(), "secret-") {
			t.Fatalf("%s 遮盖失败 %v", format, err)
		}
	}
}

func TestPDFStructureReportsChangesBeyondPreviewLimit(t *testing.T) {
	requirePoppler(t)
	prefix := strings.Repeat("q Q\n", 2001)
	a := writePDFTest(t, pdfTestPage{content: prefix})
	b := writePDFTest(t, pdfTestPage{content: prefix + "q Q"})
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Comparisons[0].Pages[0].PDFStructure
	if p.Equal || !p.Programs[0].Truncated {
		t.Fatal("预览上限掩盖了结构变化")
	}
}

func TestPDFStructureComparesInlineImageSamplesAfterEmbeddedEI(t *testing.T) {
	requirePoppler(t)
	makeInput := func(sample string) string {
		return writePDFTest(t, pdfTestPage{content: "q BI /W 5 /H 1 /BPC 8 /CS /G ID  EI " + sample + " EI Q"})
	}
	r, err := PDFFiles(t.Context(), []string{makeInput("a"), makeInput("b")}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	p := r.Comparisons[0].Pages[0].PDFStructure
	if p.Equal || len(p.Fields) != 1 || p.Fields[0].Path != "/InlineImage[1]/@data" {
		t.Fatalf("图像数据的 EI 被当作操作符: %+v", p)
	}
}

func TestPDFStructureCancellationDuringSecondTargetKeepsContextError(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: "q Q"})
	b := writePDFTest(t, pdfTestPage{content: "q 2 w Q"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	r, err := PDFFiles(ctx, []string{a, b, b}, PDFOptions{Structure: true, OnProgress: func(p PDFProgress) {
		if p.Stage == "structure" && p.Path == b {
			calls++
			if calls == 2 {
				cancel()
			}
		}
	}})
	if r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("取消结构读取: %v", err)
	}
}

// fontStructurePDF 构造含被引用字体、未引用内嵌字体和批注内嵌字体的单页 PDF。
func fontStructurePDF(t *testing.T, unusedBaseFont, unusedPayload, annotPayload string) string {
	t.Helper()
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R /Unused 8 0 R >> >> /Contents 5 0 R /Annots [6 0 R] >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		structureStream("BT /F1 12 Tf (x) Tj ET", ""),
		"<< /Type /Annot /Subtype /Stamp /Rect [0 0 10 10] /AP << /N 7 0 R >> >>",
		structureStream("/FA 12 Tf (x) Tj", "/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /Font << /FA 12 0 R >> >>"),
		fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [9 0 R] >>", unusedBaseFont),
		fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 10 0 R /DW 1000 >>", unusedBaseFont),
		fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 11 0 R >>", unusedBaseFont),
		structureStream(unusedPayload, ""),
		"<< /Type /Font /Subtype /Type0 /BaseFont /Annot /Encoding /Identity-H /DescendantFonts [13 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /Annot /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 14 0 R /DW 1000 >>",
		"<< /Type /FontDescriptor /FontName /Annot /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 15 0 R >>",
		structureStream(annotPayload, ""),
	}
	return writeStructureObjects(t, objects)
}

func fontDiffByName(t *testing.T, diffs []PDFFontDiff, name string) PDFFontDiff {
	t.Helper()
	for _, diff := range diffs {
		if side := diff.Side(); side != nil && side.Name == name {
			return diff
		}
	}
	t.Fatalf("缺少字体 %q，实际 %+v", name, diffs)
	return PDFFontDiff{}
}

// TestPDFStructureComparesUnreferencedAndAnnotationFonts 保护未引用资源字体和
// 批注外观字体也参与结构比较，避免这些字体变化被漏检。
func TestPDFStructureComparesUnreferencedAndAnnotationFonts(t *testing.T) {
	requirePoppler(t)
	a := fontStructurePDF(t, "AAAAAA+Unused", "payload-A", "annot-A")
	b := fontStructurePDF(t, "SDEZMP+Unused", "payload-B", "annot-B")
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if c.PDFStructure.Equal || c.PDFStructure.FontChanges != 2 {
		t.Fatalf("字体差异计数: %+v", c.PDFStructure)
	}
	unused := fontDiffByName(t, c.PDFStructure.Fonts, "Unused")
	if unused.Status != "modified" || !unused.After.Embedded || len(unused.Changes) < 2 {
		t.Fatalf("未引用字体差异: %+v", unused)
	}
	annot := fontDiffByName(t, c.PDFStructure.Fonts, "Annot")
	if annot.Status != "modified" || !annot.After.Embedded {
		t.Fatalf("批注字体差异: %+v", annot)
	}
	helvetica := fontDiffByName(t, c.PDFStructure.Fonts, "Helvetica")
	if helvetica.Status != "unchanged" {
		t.Fatalf("相同字体不应报差异: %+v", helvetica)
	}
	for _, format := range []string{"json", "text", "markdown", "html"} {
		var buf bytes.Buffer
		if err := WriteReport(&buf, r, format); err != nil || !strings.Contains(buf.String(), "Unused") {
			t.Fatalf("%s 未展示字体清单: %v", format, err)
		}
	}
}

// subsetFontPDF 构造引用 Type0 字体的单页 PDF，内嵌程序固定，仅子集前缀不同。
func subsetFontPDF(t *testing.T, baseFont string) string {
	t.Helper()
	//nolint:dupword // CMap 末尾两个 end 分别结束字典和 CIDInit 字典。
	toUnicode := "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n1 beginbfchar\n<0001> <0048>\nendbfchar\nendcmap\nCMapName currentdict /CMap defineresource pop\nend\nend"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 8 0 R >>",
		fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [5 0 R] /ToUnicode 9 0 R >>", baseFont),
		fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 6 0 R /DW 1000 >>", baseFont),
		fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 7 0 R >>", baseFont),
		structureStream("font-program", ""),
		structureStream("BT /F1 12 Tf <0001> Tj ET", ""),
		structureStream(toUnicode, ""),
	}
	return writeStructureObjects(t, objects)
}

// TestPDFStructureFontSubsetTagChangeKeepsProgramPairing 保护子集前缀归一化：
// 仅前缀不同应配对为修改，不能误报为删除加新增。
func TestPDFStructureFontSubsetTagChangeKeepsProgramPairing(t *testing.T) {
	requirePoppler(t)
	r, err := PDFFiles(t.Context(), []string{subsetFontPDF(t, "AAAAAA+SimSun"), subsetFontPDF(t, "SDEZMP+SimSun")}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if c.PDFStructure.Equal || c.PDFStructure.FontChanges != 1 {
		t.Fatalf("子集前缀差异计数: %+v", c.PDFStructure)
	}
	if len(c.PDFStructure.Fonts) != 1 {
		t.Fatalf("同名字体应配对为一条: %+v", c.PDFStructure.Fonts)
	}
	diff := c.PDFStructure.Fonts[0]
	if diff.Status != "modified" || len(diff.Changes) != 1 || diff.Changes[0].Path != "/SubsetTag" {
		t.Fatalf("子集前缀差异: %+v", diff)
	}
}

// formFontPDF 构造字体只出现在页面 Form XObject 资源中的两页 PDF。
func formFontPDF(t *testing.T, baseFont, payload string) string {
	t.Helper()
	//nolint:dupword // CMap 末尾两个 end 分别结束字典和 CIDInit 字典。
	toUnicode := "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n1 beginbfchar\n<0001> <0048>\nendbfchar\nendcmap\nCMapName currentdict /CMap defineresource pop\nend\nend"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 2 /Kids [3 0 R 11 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /XObject << /Fm 9 0 R >> >> /Contents 8 0 R >>",
		fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [5 0 R] /ToUnicode 10 0 R >>", baseFont),
		fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 6 0 R /DW 1000 >>", baseFont),
		fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 7 0 R >>", baseFont),
		structureStream(payload, ""),
		structureStream("/Fm Do", ""),
		structureStream("/FF 12 Tf <0001> Tj", "/Type /XObject /Subtype /Form /BBox [0 0 200 200] /Resources << /Font << /FF 4 0 R >> >>"),
		structureStream(toUnicode, ""),
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /XObject << /Fm 9 0 R >> >> /Contents 8 0 R >>",
	}
	return writeStructureObjects(t, objects)
}

// TestPDFStructureComparesFormResourceFonts 保护仅被 Form XObject 引用、
// 不在页面资源中的字体也被字体清单覆盖。
func TestPDFStructureComparesFormResourceFonts(t *testing.T) {
	requirePoppler(t)
	a := formFontPDF(t, "FormFont", "payload-A")
	b := formFontPDF(t, "FormFont", "payload-B")
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	diff := fontDiffByName(t, c.PDFStructure.Fonts, "FormFont")
	if diff.Status != "modified" || len(diff.Changes) != 1 || diff.Changes[0].Path != "/FileSHA256" {
		t.Fatalf("Form 资源字体差异: %+v", diff)
	}
	if !slices.Equal(diff.After.Pages, []int{1, 2}) {
		t.Fatalf("共享 Form 字体的页码: %+v", diff.After.Pages)
	}
	if c.PDFStructure.Equal {
		t.Fatalf("字体差异应计入结构不同: %+v", c.PDFStructure)
	}
}

// annotationStateFontPDF 构造批注外观使用状态子字典（/N << /On ... >>）的 PDF。
func annotationStateFontPDF(t *testing.T, payload string) string {
	t.Helper()
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << >> /Contents 5 0 R /Annots [6 0 R] >>",
		"<< >>",
		structureStream("q Q", ""),
		"<< /Type /Annot /Subtype /Widget /Rect [0 0 10 10] /AP << /N << /On 7 0 R >> >> >>",
		structureStream("/FA 12 Tf (x) Tj", "/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /Font << /FA 8 0 R >> >>"),
		"<< /Type /Font /Subtype /Type0 /BaseFont /StateFont /Encoding /Identity-H /DescendantFonts [9 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /StateFont /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 10 0 R /DW 1000 >>",
		"<< /Type /FontDescriptor /FontName /StateFont /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 11 0 R >>",
		structureStream(payload, ""),
	}
	return writeStructureObjects(t, objects)
}

// TestPDFStructureComparesAnnotationStateDictionaryFonts 保护控件批注的
// /AP/N 状态子字典中的字体也被采集，而不是只处理直接外观流。
func TestPDFStructureComparesAnnotationStateDictionaryFonts(t *testing.T) {
	requirePoppler(t)
	a := annotationStateFontPDF(t, "payload-A")
	b := annotationStateFontPDF(t, "payload-B")
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	diff := fontDiffByName(t, c.PDFStructure.Fonts, "StateFont")
	if diff.Status != "modified" || len(diff.Changes) != 1 || diff.Changes[0].Path != "/FileSHA256" {
		t.Fatalf("状态字典字体差异: %+v", diff)
	}
	if c.PDFStructure.FontChanges != 1 || c.PDFStructure.Equal {
		t.Fatalf("状态字典字体应计入结构不同: %+v", c.PDFStructure)
	}
}

// patternFontPDF 构造字体只出现在页面平铺图案资源中的单页 PDF。
func patternFontPDF(t *testing.T, payload string) string {
	t.Helper()
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Pattern << /P1 7 0 R >> >> /Contents 5 0 R >>",
		"<< >>",
		structureStream("q /Pattern cs /P1 scn 0 0 20 20 re f Q", ""),
		"<< >>",
		structureStream("BT /PF 12 Tf (x) Tj ET", "/Type /Pattern /PatternType 1 /PaintType 1 /TilingType 1 /BBox [0 0 20 20] /XStep 20 /YStep 20 /Resources << /Font << /PF 8 0 R >> >>"),
		"<< /Type /Font /Subtype /Type0 /BaseFont /PatternFont /Encoding /Identity-H /DescendantFonts [9 0 R] >>",
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /PatternFont /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 10 0 R /DW 1000 >>",
		"<< /Type /FontDescriptor /FontName /PatternFont /Flags 4 /FontBBox [0 0 1000 1000] /FontFile2 11 0 R >>",
		structureStream(payload, ""),
	}
	return writeStructureObjects(t, objects)
}

// TestPDFStructureComparesPatternResourceFonts 保护平铺图案资源中的字体。
func TestPDFStructureComparesPatternResourceFonts(t *testing.T) {
	requirePoppler(t)
	a := patternFontPDF(t, "payload-A")
	b := patternFontPDF(t, "payload-B")
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	diff := fontDiffByName(t, c.PDFStructure.Fonts, "PatternFont")
	if diff.Status != "modified" || len(diff.Changes) != 1 || diff.Changes[0].Path != "/FileSHA256" {
		t.Fatalf("图案资源字体差异: %+v", diff)
	}
	if c.PDFStructure.FontChanges != 1 || c.PDFStructure.Equal {
		t.Fatalf("图案资源字体应计入结构不同: %+v", c.PDFStructure)
	}
}

// TestPDFStructureFontRenameKeepsProgramPairing 保护改名但内嵌程序相同的字体
// 按程序摘要配对，不能报成删除加新增。
func TestPDFStructureFontRenameKeepsProgramPairing(t *testing.T) {
	requirePoppler(t)
	r, err := PDFFiles(t.Context(), []string{subsetFontPDF(t, "AAAAAA+SimSun"), subsetFontPDF(t, "SDEZMP+SongTi")}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if c.PDFStructure.Equal || c.PDFStructure.FontChanges != 1 || len(c.PDFStructure.Fonts) != 1 {
		t.Fatalf("改名配对结果: %+v", c.PDFStructure)
	}
	diff := c.PDFStructure.Fonts[0]
	if diff.Status != "modified" {
		t.Fatalf("改名应记为修改: %+v", diff)
	}
	paths := map[string]bool{}
	for _, change := range diff.Changes {
		paths[change.Path] = true
	}
	if !paths["/Name"] || !paths["/SubsetTag"] {
		t.Fatalf("改名差异字段: %+v", diff.Changes)
	}
}

// TestPDFStructureHidesFontDetailsInIgnoredRegions 保护忽略区域隐藏字体明细时
// 仍保留字体变化结论，但报告不泄露字体名称或内嵌信息。
func TestPDFStructureHidesFontDetailsInIgnoredRegions(t *testing.T) {
	requirePoppler(t)
	a := fontStructurePDF(t, "AAAAAA+Unused", "payload-A", "annot-A")
	b := fontStructurePDF(t, "SDEZMP+Unused", "payload-B", "annot-B")
	r, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Structure: true, IgnoreRegions: []IgnoreRegion{{Width: 200, Height: 200}}})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Comparisons[0]
	if !c.PDFStructure.DetailsHidden || len(c.PDFStructure.Fonts) != 0 || c.PDFStructure.FontChanges != 2 || c.PDFStructure.Equal {
		t.Fatalf("隐藏字体明细: %+v", c.PDFStructure)
	}
	if c.AllChecksEqual == nil || *c.AllChecksEqual {
		t.Fatalf("字体差异应让全部检查不同: %+v", c.AllChecksEqual)
	}
	var buf bytes.Buffer
	if err := WriteReport(&buf, r, "json"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Unused") || strings.Contains(buf.String(), "Annot") {
		t.Fatal("JSON 报告泄露了被忽略区域的字体明细")
	}
}

// TestComparePDFFontsTruncatesButCountsAllChanges 保护字体清单截断时
// FontChanges 仍统计全部变化，且修改项排在截断后的前面。
func TestComparePDFFontsTruncatesButCountsAllChanges(t *testing.T) {
	const total = maxFontDiffs + 5
	before := make([]PDFFont, 0, total)
	after := make([]PDFFont, 0, total)
	for i := range total {
		font := PDFFont{Name: fmt.Sprintf("Font%03d", i), Embedded: true, FileSHA256: fmt.Sprintf("%064d", i)}
		before = append(before, font)
		if i == 0 {
			font.FileSHA256 = strings.Repeat("f", 64)
		}
		after = append(after, font)
	}
	diffs, changed, truncated := comparePDFFonts(before, after)
	if !truncated || changed != 1 || len(diffs) != maxFontDiffs {
		t.Fatalf("截断结果: changed=%d diffs=%d truncated=%v", changed, len(diffs), truncated)
	}
	if diffs[0].Status != "modified" || diffs[0].Side().Name != "Font000" {
		t.Fatalf("修改项未排在最前或配对错误: %+v", diffs[0])
	}
}

// TestComparePDFFontsReportsAddedAndRemoved 保护单向字体报新增或删除。
func TestComparePDFFontsReportsAddedAndRemoved(t *testing.T) {
	before := []PDFFont{{Name: "Same", Embedded: true, FileSHA256: "same"}, {Name: "Gone", Embedded: true, FileSHA256: "gone"}}
	after := []PDFFont{{Name: "Same", Embedded: true, FileSHA256: "same"}, {Name: "New", Embedded: true, FileSHA256: "new"}}
	diffs, changed, truncated := comparePDFFonts(before, after)
	if truncated || changed != 2 || len(diffs) != 3 {
		t.Fatalf("新增删除结果: changed=%d diffs=%+v", changed, diffs)
	}
	statuses := map[string]string{}
	for _, diff := range diffs {
		statuses[diff.Side().Name] = diff.Status
	}
	if statuses["Same"] != "unchanged" || statuses["Gone"] != "removed" || statuses["New"] != "added" {
		t.Fatalf("状态错误: %+v", statuses)
	}
}
