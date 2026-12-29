package report

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestMergedTableUsesActualColumnsAndSnapshotsTotalAndStripe(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	stripe := creator.Color{R: 235, G: 239, B: 245}
	wantStripe := stripe
	total := []flow.TableCell{{Text: "Total", ColSpan: 2}, {Text: "30"}}
	rows := [][]flow.TableCell{
		{{Text: "A", RowSpan: 2}, {Text: "One"}, {Text: "10"}},
		{{Text: "Two"}, {Text: "20"}},
		{{Text: "Note", ColSpan: 3, Appearance: &flow.CellStyle{Padding: &flow.Margins{Left: 21, Right: 5}}}},
	}
	b.Table([]string{"Group", "Name", "Count"}, rows, []float64{20, 100, 54}, TableOptions{
		ColumnAlign: []string{"left", "center", "right"}, StripeFill: &stripe, TotalRow: total,
	})
	total[1].Text = "changed"
	stripe.R = 0
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	table := b.Document.Blocks[0].Table
	if table.Grid[2][0].Style.Align != "center" || table.Grid[2][1].Style.Align != "right" {
		t.Fatal("跨行后未按实际列对齐")
	}
	last := table.Grid[4]
	if last[1].Text != "30" || last[1].Style.Align != "right" || last[1].Style.Font != b.Document.Options.BoldFont ||
		!reflect.DeepEqual(last[0].Appearance.Fill, b.Document.Options.Theme.HeaderFill) {
		t.Fatal("合计行文字、对齐、字体或底色错误")
	}
	count := 0
	for _, item := range doc.Pages[0].Items {
		if p, ok := item.(creator.Path); ok && p.Fill && reflect.DeepEqual(p.FillColor, &wantStripe) {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("第二行两个独立单元格应有底色，实际 %d", count)
	}
}

func TestAutoWidthMergedRowRepeatsHeaderButNotTotal(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 90
	b.Table([]string{"Name", "Count"}, [][]flow.TableCell{{{Text: strings.Repeat("W", 1200), ColSpan: 2}}},
		nil, TableOptions{AutoWidth: true, SplitRows: true, TotalRow: []flow.TableCell{{Text: "Total"}, {Text: "1"}}})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, page := range doc.Pages {
		for _, item := range page.Items {
			if v, ok := item.(creator.Text); ok {
				text.WriteString(v.Value)
				for _, code := range v.TextCodes {
					text.WriteString(code.Value)
				}
			}
		}
	}
	if len(doc.Pages) < 2 || strings.Count(text.String(), "Name") != len(doc.Pages) ||
		strings.Count(text.String(), "Total") != 1 || strings.Count(text.String(), "W") != 1200 {
		t.Fatalf("续页表头、合计行或跨列文字异常：%d 页", len(doc.Pages))
	}
}

func TestTableRejectsInvalidSpansWithoutAppendingBlocks(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows [][]flow.TableCell
		opts TableOptions
	}{
		{"未覆盖", [][]flow.TableCell{{{}}}, TableOptions{}},
		{"重叠", [][]flow.TableCell{{{}, {RowSpan: 2}}, {{ColSpan: 2}}}, TableOptions{}},
		{"跨行与拆行互斥", [][]flow.TableCell{{{RowSpan: 2}, {}}, {{}}}, TableOptions{SplitRows: true}},
		{"正文进入合计行", [][]flow.TableCell{{{RowSpan: 2}, {}}}, TableOptions{TotalRow: []flow.TableCell{{}}}},
		{"合计缺列", nil, TableOptions{TotalRow: []flow.TableCell{{}}}},
		{"合计跨行", nil, TableOptions{TotalRow: []flow.TableCell{{RowSpan: 2}, {}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := calloutTestBuilder(t.Context(), t)
			b.Table([]string{"A", "B"}, tc.rows, []float64{40, 40}, tc.opts)
			if _, err := b.Build(); !errors.Is(err, errTableCells) || len(b.Document.Blocks) != 0 {
				t.Fatalf("无效表格未被拒绝：%v", err)
			}
		})
	}
}
