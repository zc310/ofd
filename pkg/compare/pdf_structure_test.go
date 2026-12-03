package compare

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
