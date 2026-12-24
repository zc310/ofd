package xlsx

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zip"

	"github.com/zc310/ofd/internal/ooxml"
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
func (f *File) Write(output io.Writer) error {
	pkg := ooxml.NewPackage(output)
	pkg.SetMainDocument("xl/workbook.xml")
	pkg.AddOverride("/xl/workbook.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml")
	pkg.AddOverride("/xl/styles.xml", "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml")
	for i := range f.sheets {
		pkg.AddOverride(fmt.Sprintf("/xl/worksheets/sheet%d.xml", i+1), "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml")
	}

	fail := func(err error) error {
		_ = pkg.Close()
		return err
	}
	if err := pkg.WriteContentTypes(); err != nil {
		return fail(err)
	}
	if err := pkg.WriteRootRels(); err != nil {
		return fail(err)
	}
	if err := pkg.WriteRaw("xl/workbook.xml", []byte(f.workbookXML())); err != nil {
		return fail(err)
	}
	if err := f.writeWorkbookRels(pkg); err != nil {
		return fail(err)
	}
	if err := pkg.WriteRaw("xl/styles.xml", []byte(f.stylesXML())); err != nil {
		return fail(err)
	}
	for i, name := range f.sheets {
		if err := pkg.WriteRaw(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), []byte(f.sheetXML(name))); err != nil {
			return fail(err)
		}
	}
	return pkg.Close()
}

// writeWorkbookRels 写出工作簿到工作表与样式的关系表。
func (f *File) writeWorkbookRels(pkg *ooxml.Package) error {
	rels := make([]ooxml.Relationship, 0, len(f.sheets)+1)
	for i := range f.sheets {
		rels = append(rels, ooxml.Relationship{
			ID:     fmt.Sprintf("rId%d", i+1),
			Type:   ooxml.NamespaceRelationships + "/worksheet",
			Target: fmt.Sprintf("worksheets/sheet%d.xml", i+1),
		})
	}
	rels = append(rels, ooxml.Relationship{
		ID:     fmt.Sprintf("rId%d", len(f.sheets)+1),
		Type:   ooxml.RelStyles,
		Target: "styles.xml",
	})
	return pkg.WriteRelationships("xl/_rels/workbook.xml.rels", rels)
}

func (f *File) workbookXML() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	b.WriteString(`<sheets>`)
	for i, name := range f.sheets {
		fmt.Fprintf(&b, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEscape(name), i+1, i+1)
	}
	b.WriteString(`</sheets>`)
	if f.active > 0 && f.active < len(f.sheets) {
		fmt.Fprintf(&b, `<bookViews><workbookView activeTab="%d"/></bookViews>`, f.active)
	}
	b.WriteString(`</workbook>`)
	return b.String()
}

type styleXF struct {
	fontID, fillID, borderID, numFmtID             int
	applyFont, applyFill, applyBorder, applyNumFmt bool
	align                                          *Alignment
}

type styleTables struct {
	numFmts []string
	fonts   []Font
	fills   []Fill
	borders [][]Border
	xfs     []styleXF
}

// collectStyleTables 把业务样式去重为 OOXML 所需的字体、填充、边框、数字格式和 cellXfs 表。
func (f *File) collectStyleTables() styleTables {
	t := styleTables{
		// Excel 约定：font 0 为默认字体，fill 0 为无填充，fill 1 为 gray125，border 0 为空边框。
		fonts:   []Font{{Family: "Calibri", Size: 11, Color: "000000"}},
		fills:   []Fill{{}, {}},
		borders: [][]Border{{}},
		xfs:     make([]styleXF, 1, 1+len(f.styles)),
	}
	numFmtIDs := map[string]int{}

	fontIndex := func(font *Font) int {
		if font == nil {
			return 0
		}
		t.fonts = append(t.fonts, *font)
		return len(t.fonts) - 1
	}
	fillIndex := func(fill Fill) int {
		t.fills = append(t.fills, fill)
		return len(t.fills) - 1
	}
	borderIndex := func(bs []Border) int {
		if len(bs) == 0 {
			return 0
		}
		t.borders = append(t.borders, bs)
		return len(t.borders) - 1
	}
	numFmtIndex := func(code *string) int {
		if code == nil || *code == "" {
			return 0
		}
		if id, ok := numFmtIDs[*code]; ok {
			return id
		}
		id := 164 + len(t.numFmts)
		t.numFmts = append(t.numFmts, *code)
		numFmtIDs[*code] = id
		return id
	}

	for _, s := range f.styles {
		x := styleXF{}
		if s.Font != nil {
			x.fontID = fontIndex(s.Font)
			x.applyFont = true
		}
		if s.Fill.Type != "" || len(s.Fill.Color) > 0 {
			x.fillID = fillIndex(s.Fill)
			x.applyFill = true
		}
		if len(s.Border) > 0 {
			x.borderID = borderIndex(s.Border)
			x.applyBorder = true
		}
		if s.CustomNumFmt != nil {
			x.numFmtID = numFmtIndex(s.CustomNumFmt)
			x.applyNumFmt = x.numFmtID != 0
		}
		x.align = s.Alignment
		t.xfs = append(t.xfs, x)
	}
	return t
}

func (f *File) stylesXML() string {
	t := f.collectStyleTables()
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if len(t.numFmts) > 0 {
		fmt.Fprintf(&b, `<numFmts count="%d">`, len(t.numFmts))
		for i, fmtCode := range t.numFmts {
			fmt.Fprintf(&b, `<numFmt numFmtId="%d" formatCode="%s"/>`, 164+i, xmlEscape(fmtCode))
		}
		b.WriteString(`</numFmts>`)
	}
	writeFontsXML(&b, t.fonts)
	writeFillsXML(&b, t.fills)
	writeBordersXML(&b, t.borders)
	b.WriteString(`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>`)
	writeCellXfsXML(&b, t.xfs)
	b.WriteString(`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>`)
	b.WriteString(`</styleSheet>`)
	return b.String()
}

func writeFontsXML(b *strings.Builder, fonts []Font) {
	fmt.Fprintf(b, `<fonts count="%d">`, len(fonts))
	for _, font := range fonts {
		b.WriteString(`<font>`)
		if font.Bold {
			b.WriteString(`<b/>`)
		}
		if font.Italic {
			b.WriteString(`<i/>`)
		}
		if font.Size > 0 {
			fmt.Fprintf(b, `<sz val="%g"/>`, font.Size)
		}
		if font.Color != "" {
			fmt.Fprintf(b, `<color rgb="FF%s"/>`, strings.TrimPrefix(strings.ToUpper(font.Color), "#"))
		}
		name := font.Family
		if name == "" {
			name = "Calibri"
		}
		fmt.Fprintf(b, `<name val="%s"/>`, xmlEscape(name))
		b.WriteString(`</font>`)
	}
	b.WriteString(`</fonts>`)
}

func writeFillsXML(b *strings.Builder, fills []Fill) {
	fmt.Fprintf(b, `<fills count="%d">`, len(fills))
	for i, fill := range fills {
		switch i {
		case 0:
			b.WriteString(`<fill><patternFill patternType="none"/></fill>`)
		case 1:
			b.WriteString(`<fill><patternFill patternType="gray125"/></fill>`)
		default:
			b.WriteString(`<fill><patternFill`)
			pattern := "none"
			if (fill.Pattern == 1 || strings.EqualFold(fill.Type, "pattern")) &&
				len(fill.Color) > 0 && fill.Color[0] != "" {
				pattern = "solid"
			}
			fmt.Fprintf(b, ` patternType="%s">`, pattern)
			if pattern == "solid" {
				// solid 填充只用 fgColor；带 indexed="64" 的 bgColor 在部分软件里
				// 会被当作背景色，导致同一文件显示黑色或白色不一致。
				fmt.Fprintf(b, `<fgColor rgb="FF%s"/>`, strings.TrimPrefix(strings.ToUpper(fill.Color[0]), "#"))
			}
			b.WriteString(`</patternFill></fill>`)
		}
	}
	b.WriteString(`</fills>`)
}

func writeBordersXML(b *strings.Builder, borders [][]Border) {
	fmt.Fprintf(b, `<borders count="%d">`, len(borders))
	for _, bs := range borders {
		if len(bs) == 0 {
			b.WriteString(`<border><left/><right/><top/><bottom/><diagonal/></border>`)
			continue
		}
		b.WriteString(`<border>`)
		writeBorderSide(b, "left", bs)
		writeBorderSide(b, "right", bs)
		writeBorderSide(b, "top", bs)
		writeBorderSide(b, "bottom", bs)
		b.WriteString(`<diagonal/></border>`)
	}
	b.WriteString(`</borders>`)
}

func writeCellXfsXML(b *strings.Builder, xfs []styleXF) {
	fmt.Fprintf(b, `<cellXfs count="%d">`, len(xfs))
	for _, x := range xfs {
		fmt.Fprintf(b, `<xf numFmtId="%d" fontId="%d" fillId="%d" borderId="%d" xfId="0"`, x.numFmtID, x.fontID, x.fillID, x.borderID)
		if x.applyFont {
			b.WriteString(` applyFont="1"`)
		}
		if x.applyFill {
			b.WriteString(` applyFill="1"`)
		}
		if x.applyBorder {
			b.WriteString(` applyBorder="1"`)
		}
		if x.applyNumFmt {
			b.WriteString(` applyNumberFormat="1"`)
		}
		if x.align == nil {
			b.WriteString(`/>`)
			continue
		}
		b.WriteString(` applyAlignment="1"><alignment`)
		if x.align.Horizontal != "" {
			fmt.Fprintf(b, ` horizontal="%s"`, xmlEscape(x.align.Horizontal))
		}
		if x.align.Vertical != "" {
			fmt.Fprintf(b, ` vertical="%s"`, xmlEscape(x.align.Vertical))
		}
		if x.align.WrapText {
			b.WriteString(` wrapText="1"`)
		}
		b.WriteString(`/></xf>`)
	}
	b.WriteString(`</cellXfs>`)
}

func writeBorderSide(b *strings.Builder, name string, bs []Border) {
	var found *Border
	for i := range bs {
		if strings.EqualFold(bs[i].Type, name) {
			found = &bs[i]
			break
		}
	}
	if found == nil || found.Style == 0 {
		fmt.Fprintf(b, `<%s/>`, name)
		return
	}
	style := "thin"
	if found.Style == 2 {
		style = "medium"
	}
	fmt.Fprintf(b, `<%s style="%s">`, name, style)
	if found.Color != "" {
		fmt.Fprintf(b, `<color rgb="FF%s"/>`, strings.TrimPrefix(strings.ToUpper(found.Color), "#"))
	}
	fmt.Fprintf(b, `</%s>`, name)
}

func xmlEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&apos;")
		default:
			if r < 0x20 && r != '\n' && r != '\r' && r != '\t' {
				// skip control chars invalid in XML 1.0
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (f *File) sheetXML(name string) string {
	cells := f.cells[name]
	// collect rows
	rowMap := map[int]map[int]cellValue{}
	maxRow := 0
	maxCol := 0
	for ref, cv := range cells {
		col, row, err := cellRef(ref)
		if err != nil {
			continue
		}
		if rowMap[row] == nil {
			rowMap[row] = map[int]cellValue{}
		}
		rowMap[row][col] = cv
		if row > maxRow {
			maxRow = row
		}
		if col > maxCol {
			maxCol = col
		}
	}
	rows := make([]int, 0, len(rowMap))
	for r := range rowMap {
		rows = append(rows, r)
	}
	sort.Ints(rows)

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`)
	b.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">`)
	if maxCol == 0 {
		maxCol = 1
	}
	if maxRow == 0 {
		maxRow = 1
	}
	dimRef := fmt.Sprintf("A1:%s%d", mustColName(maxCol), maxRow)
	fmt.Fprintf(&b, `<dimension ref="%s"/>`, dimRef)

	// sheetViews/panes
	if p := f.panes[name]; p != nil && p.Freeze {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"`)
		if f.active >= 0 && f.active < len(f.sheets) && f.sheets[f.active] == name {
			b.WriteString(` tabSelected="1"`)
		}
		b.WriteString(`>`)
		topLeft := p.TopLeftCell
		if topLeft == "" {
			topLeft = "A2"
		}
		activePane := p.ActivePane
		if activePane == "" {
			activePane = "bottomLeft"
		}
		fmt.Fprintf(&b, `<pane ySplit="%d" topLeftCell="%s" activePane="%s" state="frozen"/>`, p.YSplit, xmlEscape(topLeft), xmlEscape(activePane))
		fmt.Fprintf(&b, `<selection pane="%s" activeCell="%s" sqref="%s"/>`, xmlEscape(activePane), xmlEscape(topLeft), xmlEscape(topLeft))
		b.WriteString(`</sheetView></sheetViews>`)
	} else {
		b.WriteString(`<sheetViews><sheetView workbookViewId="0"/></sheetViews>`)
	}

	// cols
	if widths := f.colWidths[name]; len(widths) > 0 {
		cols := make([]int, 0, len(widths))
		for k := range widths {
			n, err := columnNameToNumber(k)
			if err == nil {
				cols = append(cols, n)
			}
		}
		sort.Ints(cols)
		b.WriteString(`<cols>`)
		for _, c := range cols {
			name := mustColName(c)
			w := widths[name]
			fmt.Fprintf(&b, `<col min="%d" max="%d" width="%.2f" customWidth="1"/>`, c, c, w)
		}
		b.WriteString(`</cols>`)
	}

	b.WriteString(`<sheetData>`)
	for _, r := range rows {
		rowCells := rowMap[r]
		if len(rowCells) == 0 {
			continue
		}
		cols := make([]int, 0, len(rowCells))
		for c := range rowCells {
			cols = append(cols, c)
		}
		sort.Ints(cols)
		if ht, ok := f.rowHeights[name][r]; ok && ht > 0 {
			fmt.Fprintf(&b, `<row r="%d" ht="%.2f" customHeight="1">`, r, ht)
		} else {
			fmt.Fprintf(&b, `<row r="%d">`, r)
		}
		for _, c := range cols {
			cv := rowCells[c]
			ref := fmt.Sprintf("%s%d", mustColName(c), r)
			writeCell(&b, ref, cv)
		}
		b.WriteString(`</row>`)
	}
	b.WriteString(`</sheetData>`)

	// autofilter
	if af := f.autoFilters[name]; af != "" {
		fmt.Fprintf(&b, `<autoFilter ref="%s"/>`, xmlEscape(af))
	}

	// merges
	if merges := f.merges[name]; len(merges) > 0 {
		fmt.Fprintf(&b, `<mergeCells count="%d">`, len(merges))
		for _, m := range merges {
			fmt.Fprintf(&b, `<mergeCell ref="%s:%s"/>`, xmlEscape(m[0]), xmlEscape(m[1]))
		}
		b.WriteString(`</mergeCells>`)
	}

	b.WriteString(`</worksheet>`)
	return b.String()
}

func mustColName(col int) string {
	name, err := ColumnNumberToName(col)
	if err != nil {
		return "A"
	}
	return name
}

func writeCell(b *strings.Builder, ref string, cv cellValue) {
	styleAttr := ""
	if cv.style > 0 {
		styleAttr = fmt.Sprintf(` s="%d"`, cv.style)
	}
	switch v := cv.value.(type) {
	case nil:
		// skip empty nil? but style may exist
		if cv.style > 0 {
			fmt.Fprintf(b, `<c r="%s"%s/>`, ref, styleAttr)
		}
	case int:
		fmt.Fprintf(b, `<c r="%s"%s><v>%d</v></c>`, ref, styleAttr, v)
	case int64:
		fmt.Fprintf(b, `<c r="%s"%s><v>%d</v></c>`, ref, styleAttr, v)
	case float64:
		fmt.Fprintf(b, `<c r="%s"%s><v>%s</v></c>`, ref, styleAttr, strconv.FormatFloat(v, 'f', -1, 64))
	case float32:
		fmt.Fprintf(b, `<c r="%s"%s><v>%s</v></c>`, ref, styleAttr, strconv.FormatFloat(float64(v), 'f', -1, 32))
	case bool:
		val := 0
		if v {
			val = 1
		}
		fmt.Fprintf(b, `<c r="%s"%s t="b"><v>%d</v></c>`, ref, styleAttr, val)
	default:
		s := fmt.Sprint(v)
		fmt.Fprintf(b, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, styleAttr, xmlEscape(s))
	}
}

// OpenReader opens an XLSX workbook from a reader (minimal, for tests/inspection).
// OpenReader 为测试读取提供最小兼容接口。
func OpenReader(r io.Reader) (*ReadFile, error) {
	var ra io.ReaderAt
	var size int64
	switch v := r.(type) {
	case *bytes.Reader:
		ra = v
		size = int64(v.Len())
	default:
		// read all into memory
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		br := bytes.NewReader(b)
		ra = br
		size = int64(len(b))
	}
	zr, err := zip.NewReader(ra, size)
	if err != nil {
		return nil, err
	}
	rf := &ReadFile{zr: zr, sheets: map[string]string{}, nameByIndex: map[int]string{}}
	// read workbook
	wb, err := rf.readFile("xl/workbook.xml")
	if err != nil {
		return nil, err
	}
	// parse sheet names and rIds
	type wbSheet struct {
		Name string `xml:"name,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
		RID  string `xml:"id,attr"`   //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
	}
	var wbDoc struct {
		Sheets []wbSheet `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal([]byte(wb), &wbDoc); err == nil {
		// read rels
		relsMap := map[string]string{}
		if rels, err := rf.readFile("xl/_rels/workbook.xml.rels"); err == nil {
			var relsDoc struct {
				Rels []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			if xml.Unmarshal([]byte(rels), &relsDoc) == nil {
				for _, rel := range relsDoc.Rels {
					relsMap[rel.ID] = rel.Target
				}
			}
		}
		for i, sh := range wbDoc.Sheets {
			rf.nameByIndex[i] = sh.Name
			target := relsMap[sh.RID]
			if target == "" {
				target = fmt.Sprintf("worksheets/sheet%d.xml", i+1)
			}
			target = strings.TrimPrefix(target, "/")
			if !strings.HasPrefix(target, "xl/") {
				target = "xl/" + strings.TrimPrefix(target, "/")
			}
			rf.sheets[sh.Name] = target
		}
	}
	return rf, nil
}

type ReadFile struct {
	zr          *zip.Reader
	sheets      map[string]string // name -> path
	nameByIndex map[int]string
}

func (f *ReadFile) Close() error { return nil }

func (f *ReadFile) GetSheetIndex(name string) (int, error) {
	for i, n := range f.nameByIndex {
		if n == name {
			return i, nil
		}
	}
	// try by scanning
	for i := 0; i < len(f.nameByIndex); i++ {
		if f.nameByIndex[i] == name {
			return i, nil
		}
	}
	return -1, fmt.Errorf("%w: %s", errSheetNotFound, name)
}

func (f *ReadFile) GetSheetList() []string {
	out := make([]string, 0, len(f.nameByIndex))
	for i := 0; i < len(f.nameByIndex); i++ {
		out = append(out, f.nameByIndex[i])
	}
	return out
}

// GetPanes returns pane settings for a sheet (minimal parser for tests).
func (f *ReadFile) GetPanes(sheet string) (*Panes, error) {
	path, ok := f.sheets[sheet]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errSheetNotFound, sheet)
	}
	content, err := f.readFile(path)
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(strings.NewReader(content))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return &Panes{}, nil
		}
		if err != nil {
			return nil, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "pane" {
			continue
		}
		p := &Panes{}
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "ySplit":
				p.YSplit, _ = strconv.Atoi(a.Value)
			case "xSplit":
				p.XSplit, _ = strconv.Atoi(a.Value)
			case "topLeftCell":
				p.TopLeftCell = a.Value
			case "activePane":
				p.ActivePane = a.Value
			case "state":
				p.Freeze = a.Value == "frozen"
			}
		}
		return p, nil
	}
}

func (f *ReadFile) readFile(name string) (string, error) {
	for _, zf := range f.zr.File {
		if zf.Name == name {
			rc, err := zf.Open()
			if err != nil {
				return "", err
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			return string(b), err
		}
	}
	return "", fmt.Errorf("%w: %s", errFileNotFound, name)
}

// GetCellValue returns the display/value of a cell as string.
func (f *ReadFile) GetCellValue(sheet, cell string) (string, error) {
	path, ok := f.sheets[sheet]
	if !ok {
		return "", fmt.Errorf("%w: %s", errSheetNotFound, sheet)
	}
	content, err := f.readFile(path)
	if err != nil {
		return "", err
	}
	// parse rows/cells
	dec := xml.NewDecoder(strings.NewReader(content))
	var inC, inV, inIs, inT bool
	var curR, curT string
	var curS int
	var curVal, curText strings.Builder
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "c":
				inC = true
				curR = ""
				curT = ""
				curS = 0
				curVal.Reset()
				curText.Reset()
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "r":
						curR = a.Value
					case "t":
						curT = a.Value
					case "s":
						curS, _ = strconv.Atoi(a.Value)
					}
				}
			case "v":
				if inC {
					inV = true
				}
			case "is":
				if inC {
					inIs = true
				}
			case "t":
				if inIs {
					inT = true
				}
			}
		case xml.CharData:
			if inV {
				curVal.Write(t)
			}
			if inT {
				curText.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "is":
				inIs = false
			case "c":
				if curR == cell {
					if curT == "inlineStr" {
						return curText.String(), nil
					}
					return f.formatCellValue(curVal.String(), curS), nil
				}
				inC = false
			}
		}
	}
}

func (f *ReadFile) formatCellValue(val string, styleID int) string {
	if val == "" || styleID <= 0 {
		return val
	}
	style, err := f.GetStyle(styleID)
	if err != nil || style == nil || style.CustomNumFmt == nil {
		return val
	}
	fmtCode := *style.CustomNumFmt
	// Minimal formatting for money formats used in reports.
	if strings.Contains(fmtCode, "0.00") {
		n, err := strconv.ParseFloat(val, 64)
		if err != nil {
			return val
		}
		// keep sign as stored (excel shows negative with format; our tests expect "-113.00" via value maybe? but test checks prefix "-")
		return strconv.FormatFloat(n, 'f', 2, 64)
	}
	return val
}

// GetRows returns rows as string slices.
func (f *ReadFile) GetRows(sheet string) ([][]string, error) {
	path, ok := f.sheets[sheet]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errSheetNotFound, sheet)
	}
	content, err := f.readFile(path)
	if err != nil {
		return nil, err
	}
	type cell struct {
		col int
		val string
	}
	rowMap := map[int][]cell{}
	maxRow := 0
	dec := xml.NewDecoder(strings.NewReader(content))
	var inC, inV, inIs, inT bool
	var curR, curT string
	var curVal, curText strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "c":
				inC = true
				curR, curT = "", ""
				curVal.Reset()
				curText.Reset()
				for _, a := range t.Attr {
					if a.Name.Local == "r" {
						curR = a.Value
					}
					if a.Name.Local == "t" {
						curT = a.Value
					}
				}
			case "v":
				if inC {
					inV = true
				}
			case "is":
				if inC {
					inIs = true
				}
			case "t":
				if inIs {
					inT = true
				}
			}
		case xml.CharData:
			if inV {
				curVal.Write(t)
			}
			if inT {
				curText.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				inT = false
			case "is":
				inIs = false
			case "c":
				col, row, err := cellRef(curR)
				if err == nil {
					val := curVal.String()
					if curT == "inlineStr" {
						val = curText.String()
					}
					rowMap[row] = append(rowMap[row], cell{col: col, val: val})
					if row > maxRow {
						maxRow = row
					}
				}
				inC = false
			}
		}
	}
	rows := make([][]string, maxRow)
	for r := 1; r <= maxRow; r++ {
		cells := rowMap[r]
		maxCol := 0
		for _, c := range cells {
			if c.col > maxCol {
				maxCol = c.col
			}
		}
		rowVals := make([]string, maxCol)
		for _, c := range cells {
			if c.col-1 < len(rowVals) {
				rowVals[c.col-1] = c.val
			}
		}
		rows[r-1] = rowVals
	}
	return rows, nil
}

type ReadStyle struct {
	CustomNumFmt *string
	Alignment    *Alignment
}

func (f *ReadFile) GetCellStyle(sheet, cell string) (int, error) {
	path, ok := f.sheets[sheet]
	if !ok {
		return 0, fmt.Errorf("%w: %s", errSheetNotFound, sheet)
	}
	content, err := f.readFile(path)
	if err != nil {
		return 0, err
	}
	dec := xml.NewDecoder(strings.NewReader(content))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "c" {
			continue
		}
		var r string
		s := 0
		for _, a := range se.Attr {
			if a.Name.Local == "r" {
				r = a.Value
			}
			if a.Name.Local == "s" {
				s, _ = strconv.Atoi(a.Value)
			}
		}
		if r == cell {
			return s, nil
		}
	}
}

func (f *ReadFile) GetStyle(styleID int) (*ReadStyle, error) {
	content, err := f.readFile("xl/styles.xml")
	if err != nil {
		return nil, err
	}
	// parse numFmts and cellXfs minimally
	numFmts := map[int]string{}
	var stylesDoc struct {
		NumFmts struct {
			Items []struct {
				NumFmtID int    `xml:"numFmtId,attr"`   //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
				Code     string `xml:"formatCode,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
			} `xml:"numFmt"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
		} `xml:"numFmts"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
		CellXfs struct {
			Xfs []struct {
				NumFmtID   int  `xml:"numFmtId,attr"`       //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
				ApplyAlign bool `xml:"applyAlignment,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
				Alignment  *struct {
					Horizontal string `xml:"horizontal,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
					Vertical   string `xml:"vertical,attr"`   //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
					WrapText   int    `xml:"wrapText,attr"`   //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
				} `xml:"alignment"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
			} `xml:"xf"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
		} `xml:"cellXfs"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376 规范
	}
	if err := xml.Unmarshal([]byte(content), &stylesDoc); err != nil {
		return nil, err
	}
	for _, n := range stylesDoc.NumFmts.Items {
		numFmts[n.NumFmtID] = n.Code
	}
	// built-in defaults
	if _, ok := numFmts[0]; !ok {
		numFmts[0] = ""
	}
	rs := &ReadStyle{}
	if styleID >= 0 && styleID < len(stylesDoc.CellXfs.Xfs) {
		xf := stylesDoc.CellXfs.Xfs[styleID]
		if code, ok := numFmts[xf.NumFmtID]; ok && code != "" {
			c := code
			rs.CustomNumFmt = &c
		}
		if xf.Alignment != nil {
			rs.Alignment = &Alignment{Horizontal: xf.Alignment.Horizontal, Vertical: xf.Alignment.Vertical, WrapText: xf.Alignment.WrapText == 1}
		}
	}
	return rs, nil
}
