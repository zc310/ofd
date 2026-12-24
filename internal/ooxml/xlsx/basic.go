// Package xlsx 提供最小可用的 XLSX 读写实现，供报告、校验、分析与归档复用。
// 写出侧复用 internal/ooxml 的 OPC 包骨架，读取侧只实现 XLSX 的常用子集。
package xlsx

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	errSheetNotFound      = errors.New("sheet not found")
	errInvalidSheetName   = errors.New("invalid SetSheetName arguments")
	errSheetIndexOutOf    = errors.New("sheet index out of range")
	errUnsupportedRowType = errors.New("unsupported row type")
	errInvalidCellRef     = errors.New("invalid cell ref")
	errInvalidColumnNum   = errors.New("invalid column number")
	errInvalidRowNum      = errors.New("invalid row")
	errFileNotFound       = errors.New("file not found")
	errNilOutput          = errors.New("未设置 XLSX 输出参数")
)

// File represents an XLSX workbook.
type File struct {
	sheets      []string
	sheetIndex  map[string]int
	cells       map[string]map[string]cellValue // sheet -> cell -> value
	colWidths   map[string]map[string]float64
	rowHeights  map[string]map[int]float64
	merges      map[string][][2]string
	panes       map[string]*Panes
	autoFilters map[string]string
	styles      []*Style
	active      int
}

type cellValue struct {
	value any
	style int
}

// Style represents a cell style.
type Style struct {
	Font         *Font
	Fill         Fill
	Alignment    *Alignment
	Border       []Border
	CustomNumFmt *string
}

// Font represents a font.
type Font struct {
	Family string
	Size   float64
	Bold   bool
	Color  string
	Italic bool
}

// Fill represents a fill pattern.
type Fill struct {
	Type    string
	Pattern int
	Color   []string
}

// Alignment represents cell alignment.
type Alignment struct {
	Horizontal string
	Vertical   string
	WrapText   bool
}

// Border represents a cell border.
type Border struct {
	Type  string
	Style int
	Color string
}

// Panes represents frozen panes.
type Panes struct {
	Freeze      bool
	YSplit      int
	XSplit      int
	TopLeftCell string
	ActivePane  string
}

// AutoFilterOptions is accepted for compatibility.
type AutoFilterOptions struct{}

// NewFile creates a new XLSX file with a default sheet.
func NewFile() *File {
	f := &File{
		sheets:      []string{"Sheet1"},
		sheetIndex:  map[string]int{"Sheet1": 0},
		cells:       map[string]map[string]cellValue{},
		colWidths:   map[string]map[string]float64{},
		rowHeights:  map[string]map[int]float64{},
		merges:      map[string][][2]string{},
		panes:       map[string]*Panes{},
		autoFilters: map[string]string{},
	}
	f.cells["Sheet1"] = map[string]cellValue{}
	return f
}

// Close closes the XLSX file.
func (f *File) Close() error { return nil }

// SetSheetName renames a sheet. Supports both (name) and (old, new) forms for compatibility.
func (f *File) SetSheetName(args ...string) error {
	if len(args) == 1 {
		return f.renameSheet(0, args[0])
	}
	if len(args) == 2 {
		idx, ok := f.sheetIndex[args[0]]
		if !ok {
			return fmt.Errorf("%w: %s", errSheetNotFound, args[0])
		}
		return f.renameSheet(idx, args[1])
	}
	return errInvalidSheetName
}

func (f *File) renameSheet(idx int, name string) error {
	if idx < 0 || idx >= len(f.sheets) {
		return errSheetIndexOutOf
	}
	old := f.sheets[idx]
	if old == name {
		return nil
	}
	delete(f.sheetIndex, old)
	f.sheets[idx] = name
	f.sheetIndex[name] = idx
	f.cells[name] = f.cells[old]
	delete(f.cells, old)
	f.colWidths[name] = f.colWidths[old]
	delete(f.colWidths, old)
	f.rowHeights[name] = f.rowHeights[old]
	delete(f.rowHeights, old)
	f.merges[name] = f.merges[old]
	delete(f.merges, old)
	f.panes[name] = f.panes[old]
	delete(f.panes, old)
	f.autoFilters[name] = f.autoFilters[old]
	delete(f.autoFilters, old)
	return nil
}

// NewSheet creates a new sheet.
func (f *File) NewSheet(name string) (int, error) {
	if _, exists := f.sheetIndex[name]; exists {
		return f.sheetIndex[name], nil
	}
	f.sheets = append(f.sheets, name)
	idx := len(f.sheets) - 1
	f.sheetIndex[name] = idx
	f.cells[name] = map[string]cellValue{}
	return idx, nil
}

// GetSheetIndex gets the index of a sheet.
func (f *File) GetSheetIndex(name string) (int, error) {
	idx, ok := f.sheetIndex[name]
	if !ok {
		return -1, fmt.Errorf("%w: %s", errSheetNotFound, name)
	}
	return idx, nil
}

// SetActiveSheet sets the active sheet.
func (f *File) SetActiveSheet(idx int) {
	f.active = idx
}

// NewStyle creates a new style and returns its ID.
func (f *File) NewStyle(s *Style) (int, error) {
	if s == nil {
		return 0, nil
	}
	cp := *s
	f.styles = append(f.styles, &cp)
	return len(f.styles), nil // 1-based, 0 means default
}

// SetCellValue sets a cell value.
func (f *File) SetCellValue(sheet, cell string, value any) error {
	m := f.ensureSheet(sheet)
	cv := m[cell]
	cv.value = value
	m[cell] = cv
	return nil
}

// SetCellStyle sets style for a range (excelize-compatible): (sheet, hCell, vCell, styleID).
func (f *File) SetCellStyle(sheet, hCell, vCell string, styleID int) error {
	m := f.ensureSheet(sheet)
	startCol, startRow, err := cellRef(hCell)
	if err != nil {
		return err
	}
	endCol, endRow, err := cellRef(vCell)
	if err != nil {
		endCol, endRow = startCol, startRow
	}
	if endCol < startCol {
		startCol, endCol = endCol, startCol
	}
	if endRow < startRow {
		startRow, endRow = endRow, startRow
	}
	for c := startCol; c <= endCol; c++ {
		colName, _ := ColumnNumberToName(c)
		for r := startRow; r <= endRow; r++ {
			cell := fmt.Sprintf("%s%d", colName, r)
			cv := m[cell]
			cv.style = styleID
			m[cell] = cv
		}
	}
	return nil
}

// SetSheetRow sets a row starting at cell. Accepts slice or pointer to slice.
func (f *File) SetSheetRow(sheet, cell string, row any) error {
	values, ok := toAnySlice(row)
	if !ok {
		return fmt.Errorf("%w: %T", errUnsupportedRowType, row)
	}
	col, rowNum, err := cellRef(cell)
	if err != nil {
		return err
	}
	for i, v := range values {
		name, err := ColumnNumberToName(col + i)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(sheet, fmt.Sprintf("%s%d", name, rowNum), v); err != nil {
			return err
		}
	}
	return nil
}

func toAnySlice(v any) ([]any, bool) {
	switch r := v.(type) {
	case []any:
		return r, true
	case *[]any:
		if r == nil {
			return nil, true
		}
		return *r, true
	case []string:
		out := make([]any, len(r))
		for i, s := range r {
			out[i] = s
		}
		return out, true
	case *[]string:
		if r == nil {
			return nil, true
		}
		out := make([]any, len(*r))
		for i, s := range *r {
			out[i] = s
		}
		return out, true
	default:
		return nil, false
	}
}

// MergeCell merges a range.
func (f *File) MergeCell(sheet, hCell, vCell string) error {
	f.merges[sheet] = append(f.merges[sheet], [2]string{hCell, vCell})
	return nil
}

// SetColWidth sets width for a column range (excelize-compatible).
func (f *File) SetColWidth(sheet, startCol, endCol string, width float64) error {
	if f.colWidths[sheet] == nil {
		f.colWidths[sheet] = map[string]float64{}
	}
	start, err := columnNameToNumber(startCol)
	if err != nil {
		return err
	}
	end, err := columnNameToNumber(endCol)
	if err != nil {
		return err
	}
	if end < start {
		start, end = end, start
	}
	for c := start; c <= end; c++ {
		name, _ := ColumnNumberToName(c)
		f.colWidths[sheet][name] = width
	}
	return nil
}

// SetRowHeight sets row height.
func (f *File) SetRowHeight(sheet string, row int, height float64) error {
	if f.rowHeights[sheet] == nil {
		f.rowHeights[sheet] = map[int]float64{}
	}
	f.rowHeights[sheet][row] = height
	return nil
}

// SetPanes sets freeze panes.
func (f *File) SetPanes(sheet string, panes *Panes) error {
	f.panes[sheet] = panes
	return nil
}

// AutoFilter sets autofilter. Accepts optional options for compatibility.
func (f *File) AutoFilter(sheet, ref string, _ ...any) error {
	f.autoFilters[sheet] = normalizeRangeRef(ref)
	return nil
}

func normalizeRangeRef(ref string) string {
	parts := strings.Split(ref, ":")
	if len(parts) != 2 {
		return ref
	}
	startCol, startRow, err1 := cellRef(parts[0])
	endCol, endRow, err2 := cellRef(parts[1])
	if err1 != nil || err2 != nil {
		return ref
	}
	startName, err1 := ColumnNumberToName(startCol)
	endName, err2 := ColumnNumberToName(endCol)
	if err1 != nil || err2 != nil {
		return ref
	}
	return fmt.Sprintf("$%s$%d:$%s$%d", startName, startRow, endName, endRow)
}

// AddTable is a no-op compatibility helper.
func (f *File) AddTable(_ string, _ any) error { return nil }

func (f *File) ensureSheet(sheet string) map[string]cellValue {
	m, ok := f.cells[sheet]
	if !ok {
		m = map[string]cellValue{}
		f.cells[sheet] = m
		if _, exists := f.sheetIndex[sheet]; !exists {
			f.sheets = append(f.sheets, sheet)
			f.sheetIndex[sheet] = len(f.sheets) - 1
		}
	}
	return m
}

func cellRef(cell string) (int, int, error) {
	col := 0
	i := 0
	for i < len(cell) {
		c := cell[i]
		if c >= 'A' && c <= 'Z' {
			col = col*26 + int(c-'A'+1)
			i++
			continue
		}
		if c >= 'a' && c <= 'z' {
			col = col*26 + int(c-'a'+1)
			i++
			continue
		}
		break
	}
	if col == 0 || i >= len(cell) {
		return 0, 0, fmt.Errorf("%w: %s", errInvalidCellRef, cell)
	}
	row, err := strconv.Atoi(cell[i:])
	if err != nil || row <= 0 {
		return 0, 0, fmt.Errorf("%w: %s", errInvalidCellRef, cell)
	}
	return col, row, nil
}

// ColumnNumberToName converts a 1-based column number to name.
func ColumnNumberToName(num int) (string, error) {
	if num <= 0 {
		return "", fmt.Errorf("%w: %d", errInvalidColumnNum, num)
	}
	name := ""
	for num > 0 {
		num--
		name = string(rune('A'+num%26)) + name
		num /= 26
	}
	return name, nil
}

// CoordinatesToCellName converts (col,row) 1-based to cell name.
func CoordinatesToCellName(col, row int, _ ...bool) (string, error) {
	name, err := ColumnNumberToName(col)
	if err != nil {
		return "", err
	}
	if row <= 0 {
		return "", fmt.Errorf("%w: %d", errInvalidRowNum, row)
	}
	return fmt.Sprintf("%s%d", name, row), nil
}

func columnNameToNumber(name string) (int, error) {
	col, _, err := cellRef(name + "1")
	return col, err
}

// JoinCellName joins column name and row number.
func JoinCellName(col string, row int) (string, error) {
	if _, err := columnNameToNumber(col); err != nil {
		return "", err
	}
	if row <= 0 {
		return "", fmt.Errorf("%w: %d", errInvalidRowNum, row)
	}
	return fmt.Sprintf("%s%d", strings.ToUpper(col), row), nil
}

// Write 把工作簿写成 XLSX 包。部件顺序固定，[Content_Types].xml 排在最前。
