package report

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestRichParagraphWrapsAcrossStylesAndKeepsLink(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 96
	const url = "https://example.org/report"
	part := strings.Repeat("W", 12)
	runs := []flow.Run{{Text: part}, {}, {Text: part, Bold: true, Href: url}}
	b.RichParagraph(runs)
	if runs[2].Text != part {
		t.Fatal("调用方片段被修改")
	}
	runs[2].Text = "changed"
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	got := b.Document.Blocks[0].Runs[2]
	if got.Text != part {
		t.Fatalf("排版改写了片段原文：%q", got.Text)
	}
	var linked strings.Builder
	for _, item := range doc.Pages[0].Items {
		text, ok := item.(creator.Text)
		if !ok || len(text.Actions) == 0 {
			continue
		}
		if uri := text.Actions[0].URI; uri == nil || uri.URI != url || text.Font != "Flow-Bold" {
			t.Fatalf("链接目标或粗体丢失：%+v", text)
		}
		linked.WriteString(text.Value)
		for _, code := range text.TextCodes {
			linked.WriteString(code.Value)
		}
	}
	if linked.String() != part {
		t.Fatalf("可点击文字：%q", linked.String())
	}
}

func TestRichTextNormalizesSplitCRLFAndEscapesTableRuns(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.RichParagraph([]flow.Run{{Text: "A\r"}, {}, {Text: "\nB", Strike: true}})
	long := strings.Repeat("W", 100)
	b.Table([]string{"ID"}, [][]flow.TableCell{{{
		Runs: []flow.Run{{Text: "X\x00"}, {Text: long, Bold: true}},
	}}}, []float64{40}, TableOptions{SplitRows: true})
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	runs := b.Document.Blocks[0].Runs
	if runs[0].Text+runs[2].Text != "A\nB" || !runs[2].Strike {
		t.Fatalf("跨片段换行或删除线异常：%+v", runs)
	}
	cells := b.Document.Blocks[1].Table.Grid[1][0].Runs
	if strings.ReplaceAll(cells[0].Text+cells[1].Text, "\n", "") != `X\u0000`+long {
		t.Fatalf("表格富文本转义或断行异常：%+v", cells)
	}
}

func TestListsWrapWithHangingIndentAndRestartNumbers(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 92
	b.Document.Options.PageSize.Height = 90
	items := make([]string, 10)
	for i := range items {
		items[i] = strings.Repeat("W", 50)
	}
	b.BulletList(items[:1])
	b.NumberedList(items)
	b.NumberedList([]string{"again"})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	blocks := b.Document.Blocks
	if len(doc.Pages) < 2 || blocks[0].Marker != "•" || blocks[10].Marker != "10." || blocks[11].Marker != "1." {
		t.Fatal("列表分页或编号不正确")
	}
}

func TestInlinePreservesFirstErrorAndCancellation(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.RichParagraph(nil)
	b.BulletList(nil)
	b.NumberedList(nil)
	b.RichParagraph([]flow.Run{{Text: "bad", Font: "missing"}})
	b.NumberedList([]string{"ignored"})
	if _, err := b.Build(); !errors.Is(err, errFontNotRegistered) || len(b.Document.Blocks) != 0 {
		t.Fatalf("首个错误或空输入处理异常：%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	b = calloutTestBuilder(ctx, t)
	cancel()
	b.BulletList([]string{"ignored"})
	if _, err := b.Build(); !errors.Is(err, context.Canceled) || len(b.Document.Blocks) != 0 {
		t.Fatalf("未保留取消错误：%v", err)
	}
}
