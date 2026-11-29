package converter

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/image/webp"
)

func TestHTMLDocumentsEmbedsPNGPage(t *testing.T) {
	doc := render.NewDocument(color.Transparent, &parser.Document{Pages: []*parser.Page{{}}}, 0)
	var output bytes.Buffer
	if err := HTML(ctxTODO, []*render.Document{doc}, &output); err != nil {
		t.Fatal(err)
	}
	content := output.String()
	if !strings.Contains(content, "<!doctype html>") || !strings.Contains(content, "data:image/png;base64,") {
		t.Fatalf("HTML output does not contain an embedded PNG page: %s", content)
	}
	if !strings.Contains(content, "width:210.0000mm") || !strings.Contains(content, "height:297.0000mm") {
		t.Fatalf("HTML output does not preserve page size: %s", content)
	}
}

func TestHTMLDocumentsEmbedsSVGPage(t *testing.T) {
	doc := render.NewDocument(color.Transparent, &parser.Document{Pages: []*parser.Page{{}}}, 0)
	var output bytes.Buffer
	if err := HTML(ctxTODO, []*render.Document{doc}, &output, HTMLSVG()); err != nil {
		t.Fatal(err)
	}
	content := output.String()
	if !strings.Contains(content, "<svg") {
		t.Fatalf("HTML output does not contain an embedded SVG page: %s", content)
	}
	if strings.Contains(content, "<?xml") {
		t.Fatalf("HTML output contains an XML declaration inside the body: %s", content)
	}
}

func TestHTMLDocumentsEmbedsJPGPage(t *testing.T) {
	doc := render.NewDocument(color.Transparent, &parser.Document{Pages: []*parser.Page{{}}}, 0)
	var output bytes.Buffer
	if err := HTML(ctxTODO, []*render.Document{doc}, &output, HTMLJPG()); err != nil {
		t.Fatal(err)
	}
	content := output.String()
	marker := "data:image/jpeg;base64,"
	start := strings.Index(content, marker)
	if start < 0 {
		t.Fatalf("HTML output does not contain an embedded JPG page")
	}
	encoded := content[start+len(marker):]
	encoded = encoded[:strings.IndexByte(encoded, '"')]
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
		t.Fatalf("embedded JPG cannot be decoded: %v", err)
	}
}

func TestHTMLWebPEmbedsDecodablePageAndKeepsTextLayer(t *testing.T) {
	var output bytes.Buffer
	if err := HTML(t.Context(), conversionOutputFixture(t, 1), &output, HTMLWEBP(), Page(1), DPI(48)); err != nil {
		t.Fatal(err)
	}
	content := output.String()
	marker := "data:image/webp;base64,"
	start := strings.Index(content, marker)
	if start < 0 {
		t.Fatal("HTML 未内嵌 WebP")
	}
	encoded := content[start+len(marker):]
	encoded = encoded[:strings.IndexByte(encoded, '"')]
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webp.Decode(bytes.NewReader(data)); err != nil {
		t.Fatalf("内嵌 WebP 无法解码: %v", err)
	}
	if !strings.Contains(content, `<div class="text-layer">`) || !strings.Contains(content, "Cancel test") {
		t.Fatal("WebP 页面应保留可搜索的文字层")
	}
}

func TestHTMLDocumentsSupportsSinglePage(t *testing.T) {
	doc := render.NewDocument(color.Transparent, &parser.Document{Pages: []*parser.Page{{}, {}}}, 0)
	var output bytes.Buffer
	if err := HTML(ctxTODO, []*render.Document{doc}, &output, Page(2)); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), "class=\"page\"") != 1 {
		t.Fatalf("page count = %d, want 1", strings.Count(output.String(), "class=\"page\""))
	}
}

func TestHTMLDocumentTitleUsesOFDMetadata(t *testing.T) {
	title := `报告 <2026>`
	ofd := &parser.OFD{OFD: spec.OFD{DocBodies: []spec.DocBody{{DocInfo: spec.DocInfo{Title: &title}}}}}
	if got := documentTitle(ofd); got != title {
		t.Fatalf("documentTitle() = %q, want %q", got, title)
	}
	if got := htmlHeader(title); !strings.Contains(got, "<title>报告 &lt;2026&gt;</title>") {
		t.Fatalf("HTML title was not escaped: %s", got)
	}
}

func TestHTMLDocumentTitleFallsBackWhenMetadataIsEmpty(t *testing.T) {
	empty := "  "
	ofd := &parser.OFD{OFD: spec.OFD{DocBodies: []spec.DocBody{{DocInfo: spec.DocInfo{Title: &empty}}}}}
	if got := documentTitle(ofd); got != "OFD 文档" {
		t.Fatalf("documentTitle() = %q, want default title", got)
	}
}
