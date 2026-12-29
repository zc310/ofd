package flow

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/zc310/ofd/pkg/creator"
)

const cellPadding = 1.5
const tableBorder = 0.2

type preparedTable struct {
	border                *creator.Color
	indent                float64
	splitRows             bool
	cells                 []preparedCell
	rowCells              []int
	rowOffsets            []float64
	colOffsets            []float64
	headerRows            int
	groups                []rowGroup
	tailHeight            float64
	caption, continuation []textLine
	captionStyle          TextStyle
}

type preparedCell struct {
	row, col         int
	rowSpan, colSpan int
	lines            []textLine
	style            TextStyle
	height           float64
	runs             []Run
	appearance       CellStyle
	noWrap           bool
}

type rowGroup struct {
	start, end int
	height     float64
	keepWhole  bool
}

func (t *preparedTable) height() float64 {
	return t.rowOffsets[len(t.rowOffsets)-1] + t.captionHeight(false)
}

func (t *preparedTable) captionHeight(continued bool) float64 {
	lines := t.caption
	if continued {
		lines = t.continuation
	}
	if len(lines) == 0 {
		return 0
	}
	h := t.captionStyle.SpaceBefore + t.captionStyle.SpaceAfter
	for _, line := range lines {
		h += line.height
	}
	return h
}

func (t *preparedTable) minimumHeight() float64 {
	if len(t.groups) == 2 && t.tailHeight > 0 {
		return t.height()
	}
	height := t.rowOffsets[t.headerRows] + t.captionHeight(false)
	if len(t.groups) > 0 {
		if t.splitRows && !t.groups[0].keepWhole {
			height += t.minimumRowFragment(t.groups[0].start).height()
		} else {
			height += t.groups[0].height
		}
	}
	return height
}

// tableGrid 把纯文本简写转换为同一个网格模型，避免维护两套分页行为。
func tableGrid(table *Table) ([][]TableCell, int, error) {
	if table.Grid != nil {
		if len(table.Header) > 0 || len(table.Rows) > 0 {
			return nil, 0, fmt.Errorf("grid 与 header/rows 不能同时设置")
		}
		if len(table.Grid) == 0 {
			return nil, 0, fmt.Errorf("grid 没有行")
		}
		if table.HeaderRows < 0 || table.HeaderRows > len(table.Grid) {
			return nil, 0, fmt.Errorf("header_rows 超出表格行数")
		}
		return table.Grid, table.HeaderRows, nil
	}
	if table.HeaderRows != 0 {
		return nil, 0, fmt.Errorf("header_rows 仅用于 grid")
	}
	rows := table.Rows
	headerRows := 0
	if len(table.Header) > 0 {
		rows = append([][]string{table.Header}, rows...)
		headerRows = 1
	}
	if len(rows) == 0 {
		return nil, 0, fmt.Errorf("表格没有行")
	}
	grid := make([][]TableCell, len(rows))
	for r, row := range rows {
		for _, text := range row {
			grid[r] = append(grid[r], TableCell{Text: text})
		}
	}
	return grid, headerRows, nil
}

func (e *engine) prepareTable(p preparedBlock) (preparedBlock, error) {
	grid, headers, err := tableGrid(p.block.Table)
	if err != nil {
		return p, err
	}
	cols := len(p.block.Table.ColumnWidths)
	if len(p.block.Table.Columns) > 0 {
		if cols > 0 {
			return p, fmt.Errorf("columns 与 column_widths 互斥")
		}
		cols = len(p.block.Table.Columns)
	}
	if cols == 0 {
		for _, cell := range grid[0] {
			span := cell.ColSpan
			if span < 0 {
				return p, fmt.Errorf("grid[0]: col_span 不能为负数")
			}
			if span == 0 {
				span = 1
			}
			// 根据版心限制推导的列数，避免无效跨度导致分配巨大的网格。
			if span > max(1, int(e.contentWidth/tableBorder))-cols {
				return p, fmt.Errorf("列数超过版心可容纳的范围")
			}
			cols += span
		}
	}
	if cols == 0 {
		return p, fmt.Errorf("表格没有列")
	}
	t := &preparedTable{indent: p.indent, border: p.block.LeftBorderColor, splitRows: p.block.Table.SplitRows, headerRows: headers, colOffsets: make([]float64, cols+1), rowCells: make([]int, len(grid)+1)}
	if err := e.prepareTableCaptions(t, p.block.Table); err != nil {
		return p, err
	}
	positions := NewTableGrid(len(grid), cols, headers, t.splitRows)
	heights := make([]float64, len(grid))
	rowEnds := make([]int, len(grid))
	cellCount := 0
	for r := range grid {
		heights[r] = 2 * cellPadding
		rowEnds[r] = r + 1
		cellCount += len(grid[r])
	}
	t.cells = make([]preparedCell, 0, cellCount)
	for r, row := range grid {
		if err := e.state.ctx.Err(); err != nil {
			return p, err
		}
		for c, cell := range row {
			pos, err := positions.Place(cell.RowSpan, cell.ColSpan)
			if err != nil {
				return p, fmt.Errorf("grid[%d][%d]: %w", r, c, err)
			}
			col, rowSpan, colSpan := pos.Col, pos.RowSpan, pos.ColSpan
			style := p.style
			style.SpaceBefore, style.SpaceAfter, style.FirstLineIndent = 0, 0, 0
			if len(p.block.Table.Columns) > 0 && p.block.Table.Columns[col].Align != "" {
				style.Align = p.block.Table.Columns[col].Align
			}
			if cell.Style != nil {
				style = mergeTextStyle(style, *cell.Style)
			}
			if err := validateTextStyle(style); err != nil {
				return p, fmt.Errorf("grid[%d][%d].style: %w", r, c, err)
			}
			if e.state.faces[style.Font] == nil {
				return p, fmt.Errorf("grid[%d][%d].style: 字体 %q 未注册", r, c, style.Font)
			}
			runs, err := tableCellRuns(cell)
			if err != nil {
				return p, fmt.Errorf("grid[%d][%d]: %w", r, c, err)
			}
			if r < headers {
				for i := range runs {
					runs[i].Bold = true
				}
			}
			appearance, err := e.tableCellAppearance(p.block.Table, cell.Appearance, r, headers)
			if err != nil {
				return p, fmt.Errorf("grid[%d][%d].appearance: %w", r, c, err)
			}
			noWrap := false
			for x := col; x < col+colSpan && len(p.block.Table.Columns) > 0; x++ {
				noWrap = noWrap || p.block.Table.Columns[x].NoWrap
			}
			t.cells = append(t.cells, preparedCell{row: r, col: col, rowSpan: rowSpan, colSpan: colSpan, runs: runs, style: style, appearance: appearance, noWrap: noWrap})
			rowEnds[r] = max(rowEnds[r], r+rowSpan)
		}
		if err := positions.EndRow(); err != nil {
			return p, fmt.Errorf("grid[%d]: %w", r, err)
		}
		t.rowCells[r+1] = len(t.cells)
	}
	if err := e.sizeColumns(t, p.block.Table); err != nil {
		return p, err
	}
	for i := range t.cells {
		cell := &t.cells[i]
		padding := cell.appearance.Padding
		width := t.colOffsets[cell.col+cell.colSpan] - t.colOffsets[cell.col] - padding.Left - padding.Right
		if width <= cell.style.FirstLineIndent {
			return p, fmt.Errorf("grid[%d] 第 %d 列: 缩进或内边距超过单元格宽度", cell.row, cell.col)
		}
		lineWidth := width
		if cell.noWrap {
			lineWidth = math.MaxFloat64
		}
		cell.lines = e.breakCellLines(cell.runs, cell.style, lineWidth)
		cell.height = padding.Top + padding.Bottom + cell.style.SpaceBefore + cell.style.SpaceAfter
		for _, line := range cell.lines {
			if e.lineWidth(line.atoms)+line.indent > width+0.001 {
				return p, fmt.Errorf("grid[%d] 第 %d 列: 文本超过列宽", cell.row, cell.col)
			}
			cell.height += line.height
		}
		if cell.rowSpan == 1 {
			heights[cell.row] = math.Max(heights[cell.row], cell.height)
		}
	}
	// 先满足普通行高，再按跨度从小到大补足合并单元格需要的高度。
	order := make([]int, len(t.cells))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return t.cells[order[i]].rowSpan < t.cells[order[j]].rowSpan })
	for _, index := range order {
		cell := t.cells[index]
		if cell.rowSpan == 1 {
			continue
		}
		height := 0.0
		for r := cell.row; r < cell.row+cell.rowSpan; r++ {
			height += heights[r]
		}
		if height < cell.height {
			extra := (cell.height - height) / float64(cell.rowSpan)
			for r := cell.row; r < cell.row+cell.rowSpan; r++ {
				heights[r] += extra
			}
		}
	}
	t.rowOffsets = make([]float64, len(grid)+1)
	for r, height := range heights {
		t.rowOffsets[r+1] = t.rowOffsets[r] + height
	}
	// 脚注、栏平衡和公文的可用高度会动态变化，仍沿用逐行续排。
	fixedHeight := len(e.state.opts.noteTargets) == 0 && e.state.opts.balance == nil && e.state.opts.Official == nil
	for start := headers; start < len(grid); {
		end := start + 1
		for r := start; r < end; r++ {
			end = max(end, rowEnds[r])
		}
		group := rowGroup{start: start, end: end, height: t.rowOffsets[end] - t.rowOffsets[start]}
		captionHeight := t.captionHeight(true)
		if start == headers {
			captionHeight = t.captionHeight(false)
		}
		fits := group.height+t.rowOffsets[headers]+captionHeight <= e.contentHeight+0.001
		group.keepWhole = fixedHeight && p.block.Table.PreferWholeRows && fits
		if !t.splitRows && !fits {
			return p, fmt.Errorf("grid[%d:%d]: 行组与表头总高超过整页版心", start, end)
		}
		t.groups = append(t.groups, group)
		start = end
	}
	if t.rowOffsets[headers]+t.captionHeight(false) > e.contentHeight+0.001 {
		return p, fmt.Errorf("表头高度超过整页版心")
	}
	// 末组可能包含跨行单元格。按实际行组和对应的首表题或续表题试算。
	if n := len(t.groups); p.block.Table.KeepLastRows && n >= 2 && fixedHeight {
		h := t.groups[n-2].height + t.groups[n-1].height
		if h+t.rowOffsets[headers]+t.captionHeight(n > 2) <= e.contentHeight+0.001 {
			t.tailHeight = h
		}
	}
	p.table = t
	return p, nil
}

func (e *engine) placeTable(ctx context.Context, p *preparedBlock) error {
	t := p.table
	if t.splitRows {
		return e.placeSplitTable(ctx, p)
	}
	end := t.headerRows
	if len(t.groups) > 0 {
		end = t.groups[0].end
	}
	firstLines := t.noteLines(0, end)
	plan, err := e.planFootnotes(firstLines, e.currentFootnotes())
	if err != nil {
		return err
	}
	gap := 0.0
	if e.hasContent() {
		gap = p.style.SpaceBefore
	}
	if e.y-t.minimumHeight()-gap < e.flowBottom()+plan.height-0.001 && e.hasContent() {
		e.nextColumn()
		gap = 0
		plan, err = e.planFootnotes(firstLines, e.currentFootnotes())
		if err != nil {
			return err
		}
	}
	if e.y-t.minimumHeight()-gap < e.flowBottom()+plan.height-0.001 {
		return fmt.Errorf("表题、表头、首个行组与脚注无法同时放入整页版心")
	}
	e.commitFootnotes(plan)
	if e.hasContent() {
		e.space(p.style.SpaceBefore)
	}
	e.recordAnchor(p.block.ID)
	if e.state.opts.Official != nil && e.pageIndex == 0 {
		e.state.officialFirstBody = true
	}
	e.drawTableCaption(t, false)
	if t.headerRows > 0 {
		e.drawTableRows(t, 0, t.headerRows)
	}
	for i, group := range t.groups {
		if err := ctx.Err(); err != nil {
			return err
		}
		lines := t.noteLines(group.start, group.end)
		plan, err := e.planFootnotes(lines, e.currentFootnotes())
		if err != nil {
			return err
		}
		need := group.height
		if i == len(t.groups)-2 {
			need = max(need, t.tailHeight)
		}
		if e.y-need < e.flowBottom()+plan.height-0.001 {
			e.nextColumn()
			lines = append(t.noteLines(0, t.headerRows), lines...)
			plan, err = e.planFootnotes(lines, e.currentFootnotes())
			if err != nil {
				return err
			}
			need := group.height + t.rowOffsets[t.headerRows] + t.captionHeight(true)
			if e.y-need < e.flowBottom()+plan.height-0.001 {
				return fmt.Errorf("grid[%d:%d]: 行组、续表题、表头与脚注无法同时放入整页版心", group.start, group.end)
			}
			e.commitFootnotes(plan)
			e.drawTableCaption(t, true)
			if t.headerRows > 0 {
				e.drawTableRows(t, 0, t.headerRows)
			}
		} else {
			e.commitFootnotes(plan)
		}
		e.drawTableRows(t, group.start, group.end)
	}
	e.spaceLeftBorder(t.border, t.indent, p.style.SpaceAfter)
	return e.state.err
}

// 每个单元格独立生成标准路径边框，合并区域内部不生成分隔线。
// 背景与边框使用 GB/T 33190—2016 §9.1 的填充路径，坐标按 §8.1 转为页面空间。
func (e *engine) drawTableRows(t *preparedTable, start, end int) {
	top := e.y
	e.drawLeftBorder(t.border, t.indent, top, t.rowOffsets[end]-t.rowOffsets[start])
	for _, cell := range t.cells[t.rowCells[start]:t.rowCells[end]] {
		x := e.contentLeft + t.indent + t.colOffsets[cell.col]
		y := top - (t.rowOffsets[cell.row] - t.rowOffsets[start])
		width := t.colOffsets[cell.col+cell.colSpan] - t.colOffsets[cell.col]
		height := t.rowOffsets[cell.row+cell.rowSpan] - t.rowOffsets[cell.row]
		e.drawTableCell(cell, x, y, width, height)
	}
	e.y = top - (t.rowOffsets[end] - t.rowOffsets[start])
}

func (e *engine) drawTableCell(cell preparedCell, x, y, width, height float64) {
	if cell.appearance.Fill != nil {
		e.fillRect(x, y-height, width, height, cell.appearance.Fill)
	}
	padding := cell.appearance.Padding
	textTop := y - padding.Top - cell.style.SpaceBefore
	slack := math.Max(0, height-cell.height)
	switch cell.appearance.VerticalAlign {
	case "middle":
		textTop -= slack / 2
	case "bottom":
		textTop -= slack
	}
	for _, line := range cell.lines {
		if line.rule {
			e.fillRect(x+padding.Left, textTop-line.height/2, width-padding.Left-padding.Right, tableBorder, e.state.opts.Theme.BorderColor)
		} else {
			e.drawLine(line, cell.style, x+padding.Left, width-padding.Left-padding.Right, textTop)
		}
		textTop -= line.height
	}
	b := cell.appearance.Borders
	if b.Left.Width > 0 {
		e.fillRect(x, y-height, math.Min(b.Left.Width, width), height, b.Left.Color)
	}
	if b.Right.Width > 0 {
		w := math.Min(b.Right.Width, width)
		e.fillRect(x+width-w, y-height, w, height, b.Right.Color)
	}
	if b.Top.Width > 0 {
		h := math.Min(b.Top.Width, height)
		e.fillRect(x, y-h, width, h, b.Top.Color)
	}
	if b.Bottom.Width > 0 {
		e.fillRect(x, y-height, width, math.Min(b.Bottom.Width, height), b.Bottom.Color)
	}
}
