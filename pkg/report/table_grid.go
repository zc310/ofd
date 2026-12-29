package report

import (
	"fmt"

	layoutflow "github.com/zc310/ofd/internal/layout/flow"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func (b *Builder) prepareGrid(table *flow.Table, header []flow.TableCell, rows [][]flow.TableCell, opts TableOptions) error {
	positions := layoutflow.NewTableGrid(len(rows)+1, len(header), 1, opts.SplitRows)
	table.Grid = make([][]flow.TableCell, 0, len(rows)+2)
	add := func(row []flow.TableCell, total bool) error {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		r := len(table.Grid)
		cells := make([]flow.TableCell, len(row))
		for i, source := range row {
			pos, err := positions.Place(source.RowSpan, source.ColSpan)
			if err != nil {
				return fmt.Errorf("%w: 第 %d 行第 %d 个单元格: %w", errTableCells, r+1, i+1, err)
			}
			cell := cloneTableCell(source)
			if total {
				b.styleTotalCell(&cell)
			}
			if pos.Col < len(opts.ColumnAlign) && opts.ColumnAlign[pos.Col] != "" {
				if cell.Style == nil {
					cell.Style = &flow.TextStyle{}
				}
				cell.Style.Align = opts.ColumnAlign[pos.Col]
			}
			if a := cell.Appearance; a != nil && a.Padding != nil && len(table.ColumnWidths) > 0 {
				width := 0.0
				for _, w := range table.ColumnWidths[pos.Col : pos.Col+pos.ColSpan] {
					width += w
				}
				if !positiveFinite(width - a.Padding.Left - a.Padding.Right) {
					return fmt.Errorf("第 %d 行第 %d 列: %w", r+1, pos.Col+1, errTableColumnWidth)
				}
			}
			if err := b.prepareCell(&cell, r == 0); err != nil {
				return fmt.Errorf("第 %d 行第 %d 列: %w", r+1, pos.Col+1, err)
			}
			cells[i] = cell
		}
		if err := positions.EndRow(); err != nil {
			return fmt.Errorf("%w: 第 %d 行: %w", errTableCells, r+1, err)
		}
		table.Grid = append(table.Grid, cells)
		return nil
	}
	if err := add(header, false); err != nil {
		return err
	}
	for _, row := range rows {
		if err := add(row, false); err != nil {
			return err
		}
	}
	if len(opts.TotalRow) > 0 {
		// 合计行独立验证，防止正文的跨行单元格占用合计列。
		positions = layoutflow.NewTableGrid(1, len(header), 0, false)
		return add(opts.TotalRow, true)
	}
	return nil
}

func (b *Builder) styleTotalCell(cell *flow.TableCell) {
	opts := &b.Document.Options
	if cell.Appearance == nil {
		cell.Appearance = &flow.CellStyle{}
	}
	if cell.Appearance.Fill == nil {
		cell.Appearance.Fill = cloneCellColor(opts.Theme.HeaderFill)
	}
	if opts.BoldFont != "" {
		if cell.Style == nil {
			cell.Style = &flow.TextStyle{}
		}
		if cell.Style.Font == "" {
			cell.Style.Font = opts.BoldFont
		}
	}
}
