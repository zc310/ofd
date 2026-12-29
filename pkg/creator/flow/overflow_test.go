package flow_test

import (
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestOverflowWrapInheritsAndOverridesWithoutChangingSource(t *testing.T) {
	long := strings.Repeat("W", 72)
	for _, tc := range []struct {
		global, local string
		wantOK        bool
	}{
		{"", "", false},
		{"", flow.WrapAnywhere, true},
		{flow.WrapAnywhere, "", true},
		{flow.WrapAnywhere, flow.WrapNormal, false},
		{"invalid", "", false},
		{flow.WrapAnywhere, "invalid", false},
	} {
		opts := smallOptions()
		opts.OverflowWrap = tc.global
		opts.Styles = []flow.NamedStyle{{Name: "token", Style: flow.TextStyle{OverflowWrap: tc.local}}}
		d := flow.New(opts)
		d.AddParagraph(long, flow.TextStyle{BasedOn: "token", FirstLineIndent: 12})
		doc, err := d.Build(t.Context())
		if (err == nil) != tc.wantOK {
			t.Fatalf("选项 %+v，错误 %v", tc, err)
		}
		if err != nil {
			continue
		}
		var result strings.Builder
		for _, page := range doc.Pages {
			for _, item := range page.Items {
				if text, ok := item.(creator.Text); ok {
					if text.X+text.Width > 90.001 {
						t.Fatalf("文字越界：%g + %g", text.X, text.Width)
					}
					result.WriteString(textValue(text))
				}
			}
		}
		if result.String() != long || d.Blocks[0].Text != long {
			t.Fatal("折行改写或丢失原文")
		}
	}
}

func TestOverflowWrapAutoColumnsRespectNoWrapAndInlineCode(t *testing.T) {
	long := strings.Repeat("A", 80)
	for _, tc := range []struct{ noWrap, code bool }{{}, {noWrap: true}, {code: true}} {
		opts := smallOptions()
		opts.OverflowWrap = flow.WrapAnywhere
		d := flow.New(opts)
		d.AddTable(flow.Table{
			Columns:   []flow.TableColumn{{Width: 18}, {NoWrap: tc.noWrap, MaxWidth: 40}},
			Grid:      [][]flow.TableCell{{{Text: "ID"}, {Runs: []flow.Run{{Text: long, Code: tc.code}}}}},
			SplitRows: true,
		})
		doc, err := d.Build(t.Context())
		if tc.noWrap || tc.code {
			if err == nil {
				t.Fatalf("禁止断行的片段被拆开：%+v", tc)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, page := range doc.Pages {
			count += strings.Count(pageText(page), "A")
		}
		if count != len(long) {
			t.Fatalf("表格折行丢字：%d", count)
		}
	}
}
