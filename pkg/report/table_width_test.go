package report

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestTableWeightsUseCurrentContentWidthAndSnapshotInputs(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 156
	weights := []float64{math.MaxFloat64 / 2, math.MaxFloat64, math.MaxFloat64 / 2}
	b.Table([]string{"ID", "Name", "Value"}, [][]flow.TableCell{{
		{Text: "1"}, {Text: strings.Repeat("W", 60)}, {Text: "42"},
	}}, nil, TableOptions{ColumnWeights: weights})
	weights[0] = 0
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	table := b.Document.Blocks[0].Table
	if !slices.Equal(table.ColumnWidths, []float64{30, 60, 30}) || len(table.Columns) != 0 {
		t.Fatalf("比例列宽异常：%v", table.ColumnWidths)
	}
}

func TestAutoWidthUsesSpaceFromShortColumnsBeforeWrapping(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 136
	token := strings.Repeat("W", 20)
	b.Table([]string{"ID", "Name"}, [][]flow.TableCell{{{Text: "1"}, {Text: token}}}, nil, TableOptions{AutoWidth: true})
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	if got := b.Document.Blocks[0].Table.Grid[1][1].Text; got != token {
		t.Fatalf("可放入版心却提前换行：%q", got)
	}
}

func TestAutoWidthWrapsLongTokensAcrossPages(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 136
	b.Document.Options.PageSize.Height = 90
	long := strings.Repeat("W", 450)
	b.Table([]string{"ID", "Path"}, [][]flow.TableCell{{
		{Text: "1"}, {Text: long, Appearance: &flow.CellStyle{Padding: &flow.Margins{Left: 4, Right: 5}}},
	}}, nil, TableOptions{AutoWidth: true, SplitRows: true, ColumnAlign: []string{"center"}})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	table := b.Document.Blocks[0].Table
	if len(table.ColumnWidths) != 0 || len(table.Columns) != 2 || len(doc.Pages) < 2 {
		t.Fatalf("自动列宽或跨页未生效：%v，页数 %d", table.Columns, len(doc.Pages))
	}
	if table.Grid[1][1].Text != long {
		t.Fatal("自动列宽在原文中插入了硬换行")
	}
}

func TestTableRejectsConflictingWidthsAndInvalidWeights(t *testing.T) {
	for _, tc := range []struct {
		widths []float64
		opts   TableOptions
		want   error
	}{
		{[]float64{30, 40}, TableOptions{AutoWidth: true}, errTableWidthMode},
		{[]float64{30, 40}, TableOptions{ColumnWeights: []float64{1, 1}}, errTableWidthMode},
		{nil, TableOptions{AutoWidth: true, ColumnWeights: []float64{1, 1}}, errTableWidthMode},
		{nil, TableOptions{ColumnWeights: []float64{1}}, errTableWidths},
		{nil, TableOptions{ColumnWeights: []float64{1, 100}}, errTableColumnWidth},
		{nil, TableOptions{ColumnWeights: []float64{0, 1}}, errTableWeight},
		{nil, TableOptions{ColumnWeights: []float64{-1, 1}}, errTableWeight},
		{nil, TableOptions{ColumnWeights: []float64{math.NaN(), 1}}, errTableWeight},
		{nil, TableOptions{ColumnWeights: []float64{1, math.Inf(1)}}, errTableWeight},
	} {
		b := calloutTestBuilder(t.Context(), t)
		b.Table([]string{"A", "B"}, nil, tc.widths, tc.opts)
		if _, err := b.Build(); !errors.Is(err, tc.want) || len(b.Document.Blocks) != 0 {
			t.Errorf("选项 %+v：期望 %v，实际 %v", tc.opts, tc.want, err)
		}
	}
}
