package flow

import (
	"errors"
	"fmt"
)

var (
	errGridNegativeSpan = errors.New("row_span/col_span 不能为负数")
	errGridBounds       = errors.New("合并跨度超出网格")
	errGridHeader       = errors.New("合并单元格不能跨越表头与正文边界")
	errGridSplit        = errors.New("split_rows 暂不支持正文 row_span 大于 1")
	errGridOverlap      = errors.New("合并单元格重叠")
	errGridGap          = errors.New("未被单元格覆盖")
)

// TableGrid 按行定位合并单元格，只保存各列下一次可用的行号。
type TableGrid struct {
	until         []int
	row, col      int
	rows, headers int
	splitRows     bool
}

// NewTableGrid 创建按从左到右、从上到下顺序填充的网格。
func NewTableGrid(rows, cols, headers int, splitRows bool) *TableGrid {
	return &TableGrid{until: make([]int, cols), rows: rows, headers: headers, splitRows: splitRows}
}

// CellPosition 是起始列（从零计）及补齐默认值后的跨度。
type CellPosition struct {
	Col, RowSpan, ColSpan int
}

func (g *TableGrid) skipOccupied() {
	for g.col < len(g.until) && g.until[g.col] > g.row {
		g.col++
	}
}

// Place 在当前行的第一个空闲位置放置单元格。零跨度表示一行或一列。
func (g *TableGrid) Place(rowSpan, colSpan int) (CellPosition, error) {
	if rowSpan < 0 || colSpan < 0 {
		return CellPosition{}, errGridNegativeSpan
	}
	g.skipOccupied()
	rowSpan, colSpan = max(1, rowSpan), max(1, colSpan)
	if colSpan > len(g.until)-g.col || rowSpan > g.rows-g.row {
		return CellPosition{}, errGridBounds
	}
	if g.row < g.headers && rowSpan > g.headers-g.row {
		return CellPosition{}, errGridHeader
	}
	if g.splitRows && g.row >= g.headers && rowSpan > 1 {
		return CellPosition{}, errGridSplit
	}
	cols := g.until[g.col : g.col+colSpan]
	for _, end := range cols {
		if end > g.row {
			return CellPosition{}, errGridOverlap
		}
	}
	for i := range cols {
		cols[i] = g.row + rowSpan
	}
	pos := CellPosition{Col: g.col, RowSpan: rowSpan, ColSpan: colSpan}
	g.col += colSpan
	return pos, nil
}

// EndRow 检查当前行是否完整覆盖，并移到下一行。
func (g *TableGrid) EndRow() error {
	g.skipOccupied()
	if g.col < len(g.until) {
		return fmt.Errorf("第 %d 列%w", g.col+1, errGridGap)
	}
	g.row++
	g.col = 0
	return nil
}
