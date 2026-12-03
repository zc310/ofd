package textdoc

import (
	"context"
	"errors"
	"testing"

	"github.com/zc310/ofd/internal/render"
)

func TestReadingTextOrdersRowsAndPreservesWordSpaces(t *testing.T) {
	entries := []Entry{
		{Text: "world  ! ", X: 20, Y: 10.2, Width: 12, Size: 3},
		{Text: "标题 ", X: 2, Y: 2, Width: 10, Size: 4},
		{Text: "Hello", X: 2, Y: 10, Width: 8, Size: 3},
		{Text: " ", X: 33, Y: 10.5, Width: 1, Size: 3},
		{Text: "北", X: 2, Y: 20, Width: 3, Size: 3},
		{Text: "京", X: 5, Y: 20, Width: 3, Size: 3},
	}
	got, err := ReadingText(t.Context(), entries)
	if err != nil {
		t.Fatal(err)
	}
	if want := "标题\nHello world  !\n北京"; got != want {
		t.Fatalf("阅读顺序或有效空格错误：%q，预期 %q", got, want)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ReadingText(ctx, entries); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误不可识别：%v", err)
	}
}

func TestPositionedEntriesSplitLinesAndPreserveDirectionalRuns(t *testing.T) {
	layouts := []render.TextLayout{
		{Text: "甲乙丙丁", Size: 3, Glyphs: []render.GlyphLayout{
			{Text: "甲", X: 2, Y: 2, Width: 3},
			{Text: "乙", X: 5, Y: 2, Width: 3},
			{Text: "丙", X: 2, Y: 8, Width: 3},
			{Text: "丁", X: 5, Y: 8, Width: 3},
		}},
		{Text: "竖排", X: 20, Y: 20, Width: 3, Size: 3, ReadDirection: 90},
	}
	entries, err := EntriesFromLayouts(t.Context(), layouts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadingText(t.Context(), entries)
	if err != nil {
		t.Fatal(err)
	}
	if want := "甲乙\n丙丁\n竖排"; got != want {
		t.Fatalf("跨行定位或阅读方向错误：%q，预期 %q", got, want)
	}
}

func TestExtractPositionedPageKeepsSourcesAndTransformedTextCodes(t *testing.T) {
	doc, _ := extractionDocument(t, map[string]string{
		"Doc_0/Annot.xml": `<PageAnnot><Annot ID="a1" Type="Watermark"><Appearance Boundary="0 0 100 200"><TextObject ID="60" Font="20" Size="4" Boundary="10 50 30 5"><TextCode X="0" Y="4">annotation</TextCode></TextObject></Appearance></Annot><Annot ID="a2" Visible="false"><Appearance Boundary="0 0 100 200"><TextObject ID="62" Font="20" Size="4"><TextCode>hidden annotation</TextCode></TextObject></Appearance></Annot></PageAnnot>`,
	})
	document := &render.Document{Document: doc}
	defer document.Close()
	for _, annotations := range []bool{false, true} {
		page, err := ExtractPositionedPage(t.Context(), document, doc.Pages[0], render.TextQueryOptions{
			Sources: render.TextOptions{IncludeAnnotations: annotations, IncludeWatermarks: annotations},
		})
		if err != nil {
			t.Fatal(err)
		}
		if page.Width != 100 || page.Height != 200 || page.Source != doc.Pages[0] || page.Owner != doc {
			t.Fatalf("定位提取丢失了页面元数据：%+v", page)
		}
		template, annotation, transformed := false, false, false
		for _, entry := range page.Entries {
			switch entry.Text {
			case "template":
				template = entry.Source == EntrySourceTemplate
			case "annotation":
				annotation = entry.Source == EntrySourceAnnotation
			case "hidden", "hidden annotation":
				t.Fatalf("提取了隐藏文字：%q", entry.Text)
			case "Hello":
				transformed = entry.X == 16 && entry.Size == 12 && entry.Bold && entry.Italic && entry.FontName == "Demo Font"
			}
		}
		if !template || annotation != annotations || !transformed {
			t.Fatalf("来源选择或 CTM 后的片段格式错误：template=%v annotation=%v transformed=%v", template, annotation, transformed)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ExtractPositionedPage(ctx, document, doc.Pages[0], render.TextQueryOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误不可识别：%v", err)
	}
}
