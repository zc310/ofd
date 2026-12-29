package report

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func TestKeyValuesWrapsAndSpansLastValue(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 90
	long := strings.Repeat("W", 900)
	b.KeyValues([]Field{
		{Label: "Name", Value: "Report"},
		{Label: "Pages", Value: "42"},
		{Label: "Path", Value: long + "\x00"},
	})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	table := b.Document.Blocks[0].Table
	if len(table.ColumnWidths) != 4 || len(table.Grid) != 2 || len(doc.Pages) < 2 {
		t.Fatal("键值表未按两组排列或未跨页")
	}
	last := table.Grid[1][1]
	if last.ColSpan != 3 || strings.ReplaceAll(last.Text, "\n", "") != long+`\u0000` {
		t.Fatal("末项未占满剩余列或换行丢字")
	}
}

func TestSummaryAdaptsToNarrowPagesAndPreservesMetricColors(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 126
	b.KeyValues([]Field{{Label: "A", Value: "a"}, {Label: "B", Value: "b"}})
	b.Metrics([]Metric{
		{Label: "Total", Value: "100"},
		{Label: "Info", Value: "25", Variant: "info"},
		{Label: "Passed", Value: "70%", Variant: "success"},
		{Label: "Warnings", Value: "4", Variant: "warning"},
		{Label: "Errors", Value: "1", Variant: "danger"},
	})
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	blocks := b.Document.Blocks
	if len(blocks) != 4 || len(blocks[0].Table.Grid) != 2 || len(blocks[0].Table.ColumnWidths) != 2 {
		t.Fatal("窄版心应每行一组键值或两项指标")
	}
	for i, color := range []creator.Color{Ink, Blue, Green, Orange, Red} {
		block := blocks[1+i/2]
		table := block.Table
		label, value := table.Grid[0][i%2], table.Grid[1][i%2]
		if !block.KeepTogether || !reflect.DeepEqual(*value.Style.Color, color) ||
			!reflect.DeepEqual(*label.Appearance.Borders.Top.Color, color) ||
			table.ColumnWidths[0]*float64(len(table.ColumnWidths)) != b.ContentWidth() {
			t.Errorf("第 %d 个指标样式或宽度异常", i+1)
		}
	}
}

func TestSummaryEmptyAndFailedInputAddsNoBlocks(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.KeyValues(nil)
	b.Metrics(nil)
	if b.err != nil || len(b.Document.Blocks) != 0 {
		t.Fatal("空输入应跳过")
	}
	b.Metrics([]Metric{{}, {}, {}, {}, {Variant: "other"}})
	b.KeyValues([]Field{{Label: "ignored"}})
	if _, err := b.Build(); !errors.Is(err, errMetricVariant) || len(b.Document.Blocks) != 0 {
		t.Fatalf("无效类型未保留首个错误或留下了部分内容：%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b = calloutTestBuilder(ctx, t)
	b.KeyValues([]Field{{Label: "Name"}})
	if _, err := b.Build(); !errors.Is(err, context.Canceled) || len(b.Document.Blocks) != 0 {
		t.Fatalf("取消未生效：%v", err)
	}
}
