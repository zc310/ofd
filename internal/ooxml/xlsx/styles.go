package xlsx

import (
	"fmt"
	"strings"
)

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
