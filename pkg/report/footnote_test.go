package report

import (
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestFootnoteSharesPageWithParagraphAndTableReferences(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	ref := flow.Run{Footnote: "source"}
	b.RichParagraph([]flow.Run{{Text: "Overview"}, ref, {Text: " and details"}, ref})
	b.PageBreak()
	b.Table([]string{"ID"}, [][]flow.TableCell{{{Runs: []flow.Run{{Text: "Data"}, ref}}}}, []float64{80})
	note := flow.Footnote{ID: "source", Runs: []flow.Run{{Text: "Records\x00"}}, Style: &flow.TextStyle{Size: 8}}
	b.Footnote(note)
	note.Runs[0].Text = "Changed"
	note.Style.Size = -1
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 2 {
		t.Fatalf("实际页数 %d", len(doc.Pages))
	}
	for i, page := range doc.Pages {
		text := reportPageText(page)
		if strings.Count(text, `Records\u0000`) != 1 || !strings.Contains(text, "[1]") {
			t.Fatalf("第 %d 页脚注内容错误：%q", i+1, text)
		}
		links := 0
		for _, item := range page.Items {
			if v, ok := item.(creator.Text); ok {
				for _, action := range v.Actions {
					if action.Goto != nil && action.Goto.Page == i {
						links++
					}
				}
			}
		}
		if links != 3-i {
			t.Fatalf("第 %d 页脚注跳转和返回链接数：%d", i+1, links)
		}
	}
}

func TestFootnoteRejectsInvalidDefinitions(t *testing.T) {
	note := flow.Footnote{ID: "n", Text: "Note"}
	for _, notes := range [][]flow.Footnote{nil, {note, note}, {{ID: "n", Runs: []flow.Run{{Footnote: "n"}}}}} {
		b := calloutTestBuilder(t.Context(), t)
		b.RichParagraph([]flow.Run{{Text: "Data"}, {Footnote: "n"}})
		for _, n := range notes {
			b.Footnote(n)
		}
		if _, err := b.Build(); err == nil {
			t.Fatalf("未拒绝非法脚注：%+v", notes)
		}
	}
}
