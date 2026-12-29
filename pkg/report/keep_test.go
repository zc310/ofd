package report

import (
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestKeepTogetherMovesMetricsParagraphAndTable(t *testing.T) {
	build := func(group bool) []creator.Page {
		t.Helper()
		b := calloutTestBuilder(t.Context(), t)
		b.Document.Options.PageSize.Height = 110
		b.Paragraph(strings.Repeat("Intro\n", 5)+"Intro", nil)
		add := func() {
			b.Metrics([]Metric{{Label: "Count", Value: "42"}})
			b.Paragraph("Details", nil)
			b.Table([]string{"Header"}, [][]flow.TableCell{{{Text: "Last"}}}, []float64{80})
		}
		if group {
			b.KeepTogether(add)
		} else {
			add()
		}
		doc, err := b.Build()
		if err != nil {
			t.Fatal(err)
		}
		return doc.Pages
	}
	plain, grouped := build(false), build(true)
	if len(plain) != 2 || len(grouped) != 2 {
		t.Fatalf("分页数异常：普通 %d，组合 %d", len(plain), len(grouped))
	}
	if !strings.Contains(reportPageText(plain[0]), "Count") || !strings.Contains(reportPageText(plain[1]), "Last") {
		t.Fatal("未覆盖普通排版拆页场景")
	}
	text := reportPageText(grouped[1])
	for _, want := range []string{"Count", "Details", "Header", "Last"} {
		if strings.Count(text, want) != 1 {
			t.Fatalf("组合未完整移至第二页：%q", text)
		}
	}
}

func reportPageText(page creator.Page) string {
	var s strings.Builder
	for _, item := range page.Items {
		if v, ok := item.(creator.Text); ok {
			s.WriteString(v.Value)
			for _, code := range v.TextCodes {
				s.WriteString(code.Value)
			}
		}
	}
	return s.String()
}

func TestKeepTogetherRespectsBreaksAndOversizedParagraph(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 100
	b.KeepTogether(func() {
		b.Paragraph("First", nil)
		b.PageBreak()
		b.Paragraph(strings.Repeat("W", 2000), nil)
	})
	b.Paragraph("End", nil)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) < 3 || reportPageText(doc.Pages[0]) != "First" || b.Document.Blocks[2].KeepWithNext {
		t.Fatal("未保留显式分页或组合影响了后续内容")
	}
	var text strings.Builder
	for _, page := range doc.Pages[1:] {
		text.WriteString(reportPageText(page))
	}
	if strings.Count(text.String(), "W") != 2000 || !strings.Contains(text.String(), "End") {
		t.Fatal("超高组合续排丢失或重复内容")
	}
}
