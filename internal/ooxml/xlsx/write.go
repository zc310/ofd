package xlsx

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/zc310/ofd/internal/ooxml"
)

func (f *File) Write(output io.Writer) error {
	if output == nil {
		return errNilOutput
	}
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
			Type:   ooxml.RelWorksheet,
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
