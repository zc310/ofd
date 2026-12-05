package render

import (
	"testing"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/pkg/spec"
)

func TestTextSpansSkipFontEngineAndKeepCallerLayoutAvailable(t *testing.T) {
	object := textItem(spec.StBox{X: 10, Y: 20, Width: 12, Height: 3}, nil)
	object.Text.Size = 3
	object.Text.TextCode = []spec.TextCode{{Value: "a", Y: 3}, {Value: "b", X: 2, Y: 3}}
	page := parser.NewPage(models.PageContent{Content: &spec.Content{
		Layer: []*spec.Layer{{Items: []spec.PageItem{object}}},
	}})
	engine := &countingLayoutFontEngine{face: metricsFontFace{ascent: 2, descent: 1}}
	document := &Document{Document: &parser.Document{Pages: []*parser.Page{page}}, fonts: engine}
	defer document.Close()
	spans, err := document.QueryTextSpans(page, TextQueryOptions{RunIndices: []int{1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(spans) != 1 || spans[0].Text != "b" || spans[0].X != 12 || len(spans[0].Glyphs) != 0 {
		t.Fatalf("轻量提取没有保留选中片段或源坐标：%+v", spans)
	}
	if engine.loads != 0 || engine.faces != 0 {
		t.Fatalf("轻量提取调用了字体引擎：loads=%d faces=%d", engine.loads, engine.faces)
	}
	layouts, err := document.QueryTextLayouts(page, TextQueryOptions{})
	if err != nil || len(layouts) != 2 || engine.loads != 1 || engine.faces != 1 {
		t.Fatalf("轻量提取破坏了调用方的完整布局：%v loads=%d faces=%d", err, engine.loads, engine.faces)
	}
}
