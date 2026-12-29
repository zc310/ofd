package report

import (
	"errors"
	"fmt"
	"slices"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

var errMetricVariant = errors.New("不支持的指标类型")

// Field 是一组信息名称和值。
type Field struct {
	Label string
	Value string
}

// KeyValues 按输入顺序添加键值表。版心宽度达到 160mm 时每行两组，
// 最后一组独占一行时值占满剩余空间。长行允许跨页，空切片不添加内容。
func (b *Builder) KeyValues(fields []Field) {
	if b.err != nil || len(fields) == 0 {
		return
	}
	width := b.ContentWidth()
	pairs := 1
	if width >= 160 && len(fields) > 1 {
		pairs = 2
	}
	pairWidth := width / float64(pairs)
	labelWidth := pairWidth / 3
	table := flow.Table{SplitRows: true}
	for range pairs {
		table.ColumnWidths = append(table.ColumnWidths, labelWidth, pairWidth-labelWidth)
	}
	opts := &b.Document.Options
	for group := range slices.Chunk(fields, pairs) {
		row := make([]flow.TableCell, 0, 2*len(group))
		for _, field := range group {
			label := flow.TableCell{Text: field.Label, Style: &flow.TextStyle{Font: opts.BoldFont},
				Appearance: &flow.CellStyle{Fill: cloneCellColor(opts.Theme.HeaderFill)}}
			value := flow.TableCell{Text: field.Value}
			if len(group) < pairs {
				value.ColSpan = 3
			}
			if b.err = b.prepareCell(&label, false); b.err != nil {
				return
			}
			if b.err = b.prepareCell(&value, false); b.err != nil {
				return
			}
			row = append(row, label, value)
		}
		table.Grid = append(table.Grid, row)
	}
	b.Document.AddTable(table)
}

// Metric 是一项带可选语义配色的统计指标。Value 可包含单位或百分号。
type Metric struct {
	Label string
	Value string
	// Variant 可为空、info、success、warning 或 danger。
	Variant string
}

// Metrics 添加指标卡片，每行最多四项，按版心宽度自动换行。
// 同行指标等宽，标签和值尽量同页。空切片不添加内容。
func (b *Builder) Metrics(metrics []Metric) {
	if b.err != nil || len(metrics) == 0 {
		return
	}
	width := b.ContentWidth()
	columns := max(1, int(min(4, width/40)))
	opts := &b.Document.Options
	var blocks []flow.Block
	for group := range slices.Chunk(metrics, columns) {
		cellWidth := width / float64(len(group))
		table := flow.Table{Grid: make([][]flow.TableCell, 2), SplitRows: true}
		for _, metric := range group {
			var accent *creator.Color
			var ok bool
			if metric.Variant == "" {
				accent = paletteColor(b.palette.Ink, Ink)
			} else if accent, ok = b.palette.variantColor(metric.Variant); !ok {
				b.err = fmt.Errorf("%w: %q", errMetricVariant, metric.Variant)
				return
			}
			label := flow.TableCell{Text: metric.Label, Style: &flow.TextStyle{Align: "center", Color: paletteColor(b.palette.Muted, Muted)},
				Appearance: &flow.CellStyle{Fill: cloneCellColor(opts.Theme.HeaderFill), Borders: &flow.CellBorders{
					Top: &flow.TableBorder{Width: 0.6, Color: accent}, Bottom: &flow.TableBorder{},
				}}}
			value := flow.TableCell{Text: metric.Value, Style: &flow.TextStyle{Align: "center", Font: opts.BoldFont,
				Size: opts.Theme.Table.Size * 1.6, Color: accent},
				Appearance: &flow.CellStyle{Borders: &flow.CellBorders{Top: &flow.TableBorder{}}}}
			if b.err = b.prepareCell(&label, false); b.err != nil {
				return
			}
			if b.err = b.prepareCell(&value, false); b.err != nil {
				return
			}
			table.ColumnWidths = append(table.ColumnWidths, cellWidth)
			table.Grid[0] = append(table.Grid[0], label)
			table.Grid[1] = append(table.Grid[1], value)
		}
		blocks = append(blocks, flow.Block{Kind: flow.KindTable, Table: &table, KeepTogether: true})
	}
	b.Document.Blocks = append(b.Document.Blocks, blocks...)
}
