package pdf

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/zc310/ofd/internal/cidmap"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cfont "github.com/zc310/ofd/internal/thirdparty/font"
)

type pdfExternalFontKey struct {
	font      *canvas.Font
	reference pdfExternalReference
}

type pdfExternalReference struct {
	name   string
	family string
}

// 每个输出文档按原声明名称复用字体视图，不修改共享字体及其整形缓存。
func (w *pdfWriter) externalFontView(font *canvas.Font, name, family string) *canvas.Font {
	if !w.externalFont(font) || (name == "" && family == "") {
		return font
	}
	reference := pdfExternalReference{name: name, family: family}
	key := pdfExternalFontKey{font: font, reference: reference}
	if view := w.externalFonts[key]; view != nil {
		return view
	}
	view := &canvas.Font{SFNT: font.SFNT, Source: font.Source}
	w.externalFonts[key] = view
	w.externalNames[view] = reference
	return view
}

func (w *pdfWriter) externalReferenceName(font *canvas.Font) string {
	return w.externalNames[font].name
}

func (w *pdfWriter) externalReferenceFamily(font *canvas.Font) string {
	reference := w.externalNames[font]
	if reference.family != "" {
		return reference.family
	}
	return reference.name
}

func (w *pdfWriter) externalFont(font *canvas.Font) bool {
	return w.omitExternalFonts && font.Source == canvas.FontSourceExternal
}

// 中文字体使用公开字符集映射，避免将原字体的 GID 用于替代字体。
func externalCJK(font *canvas.Font) bool {
	return font.GlyphIndex('中') != 0 && font.GlyphIndex('文') != 0
}

// 转换机没有中文字形时，仍须按原文选择可跨机器替代的 CJK 映射。
func externalCJKText(value string) bool {
	for _, r := range value {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
			r >= 0x3000 && r <= 0x303f || r >= 0xff01 && r <= 0xff60 {
			return true
		}
	}
	return false
}

func externalGlyphCID(font *canvas.Font, glyph uint16, text string) (uint16, bool) {
	// CGTransform 等可能使显示字形与原文不同，优先保留实际字形。
	runes := []rune(text)
	if len(runes) != 1 || font.GlyphIndex(runes[0]) != glyph {
		for _, r := range font.GlyphToUnicode(glyph) {
			if cid, ok := cidmap.GB1CID(string(r)); ok {
				return cid, true
			}
		}
	}
	return cidmap.GB1CID(text)
}

func (w *pdfWriter) getOtherFont(font *canvas.Font, vertical bool, bank int) pdfRef {
	fonts := w.fontsOtherH
	if vertical {
		fonts = w.fontsOtherV
	}
	if fonts[font] == nil {
		fonts[font] = make(map[int]pdfRef)
	}
	if ref, ok := fonts[font][bank]; ok {
		return ref
	}
	w.objOffsets = append(w.objOffsets, 0)
	ref := pdfRef(len(w.objOffsets))
	fonts[font][bank] = ref
	if w.fontOtherSubset[font] == nil {
		w.fontOtherSubset[font] = newPDFFontSubsetter()
	}
	return ref
}

// 字宽计算和文字写出复用同一编码。资源引用仅在当前 PDF 内有效。
type externalGlyphEntry struct {
	font                 *canvas.Font
	text                 string
	ref                  pdfRef
	glyph, code, advance uint16
	vertical, simple     bool
}

func (w *pdfWriter) fontIsCJK(font *canvas.Font) bool {
	if w.cjkFont != font {
		w.cjkFont, w.isCJK = font, externalCJK(font)
	}
	return w.isCJK
}

// externalGlyph 返回资源、字符码和 PDF 实际使用的字宽。
func (w *pdfWriter) externalGlyph(font *canvas.Font, vertical bool, glyph uint16, text string) (pdfRef, uint16, uint16, bool) {
	if w.externalCache == nil {
		w.externalCache = new([256]externalGlyphEntry)
	}
	e := &w.externalCache[glyph&255]
	if e.font != font || e.glyph != glyph || e.vertical != vertical || e.text != text {
		e.ref, e.code, e.advance, e.simple = w.encodeExternalGlyph(font, vertical, glyph, text)
		e.font, e.glyph, e.vertical, e.text = font, glyph, vertical, text
	}
	return e.ref, e.code, e.advance, e.simple
}

// GB1 不含的字符，以及需要区分原文的重复 CID，使用独立的简单字体引用。
func (w *pdfWriter) encodeExternalGlyph(font *canvas.Font, vertical bool, glyph uint16, text string) (pdfRef, uint16, uint16, bool) {
	advance := font.GlyphAdvance(glyph)
	if w.fontIsCJK(font) || vertical || externalCJKText(text) {
		ref := w.getFont(font, vertical)
		subset := w.fontSubset[font]
		cid, ok := externalGlyphCID(font, glyph, text)
		if ok {
			if subset.cidTexts == nil {
				subset.cidTexts = make(map[uint16]string)
				subset.cidGlyphs = make(map[uint16]uint16)
				subset.cids = []uint16{0}
			}
			oldText, exists := subset.cidTexts[cid]
			if !exists || oldText == text {
				if !exists {
					subset.cidTexts[cid] = text
					subset.cidGlyphs[cid] = glyph
				}
				code := subset.Get(glyph, text)
				for len(subset.cids) <= int(code) {
					subset.cids = append(subset.cids, 0)
				}
				subset.cids[code] = cid
				return ref, code, font.GlyphAdvance(subset.cidGlyphs[cid]), false
			}
		}
	}
	w.getOtherFont(font, vertical, 0)
	subset := w.fontOtherSubset[font]
	code := subset.Get(glyph, text)
	if code == 0 { // 字符码耗尽时保留子集写入器的错误。
		return w.getOtherFont(font, vertical, 0), 0, advance, true
	}
	bank := (int(code) - 1) / 255
	local := uint16((int(code)-1)%255 + 1)
	return w.getOtherFont(font, vertical, bank), local, advance, true
}

func externalGlyphName(font *canvas.Font, glyph uint16, text string) pdfName {
	runes := []rune(text)
	if len(runes) != 1 || font.GlyphIndex(runes[0]) != glyph {
		if mapped := font.GlyphToUnicode(glyph); len(mapped) > 0 {
			runes = mapped[:1]
		}
	}
	if len(runes) == 0 {
		return pdfName(".notdef")
	}
	r := runes[0]
	if name := cfont.StandardGlyphName(r); name != "" {
		return pdfName(name)
	}
	if r <= 0xFFFF {
		return pdfName(fmt.Sprintf("uni%04X", r))
	}
	return pdfName(fmt.Sprintf("u%X", r))
}

func (w *pdfWriter) externalBaseFont(font *canvas.Font) string {
	if name := w.externalReferenceName(font); name != "" {
		return strings.ReplaceAll(name, " ", "")
	}
	name := font.Name()
	if records := font.SFNT.Name.Get(cfont.NamePostScript); len(records) > 0 {
		name = records[0].String()
	}
	return strings.ReplaceAll(name, " ", "")
}

func externalFontFlags(font *canvas.Font) int {
	flags := 32 // NonSymbolic: 简单字体按 Encoding 的字形名查询。
	if font.Post.IsFixedPitch != 0 {
		flags |= 1
	}
	if family := font.OS2.SFamilyClass >> 8; 1 <= family && family <= 7 {
		flags |= 2
	}
	if font.Post.ItalicAngle != 0 {
		flags |= 64
	}
	return flags
}

// 无嵌入字体程序的简单字体用 Unicode 字形名，让阅读器通过替代字体的 cmap 显示。
func (w *pdfWriter) writeOtherFont(ref pdfRef, font *canvas.Font, bank int) {
	subset := w.fontOtherSubset[font]
	if subset.err != nil {
		w.err = subset.err
		return
	}
	start := 1 + bank*255
	end := min(start+255, len(subset.glyphs))
	var cmap bytes.Buffer
	_, _ = fmt.Fprint(&cmap, `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo <</Registry(Adobe)/Ordering(UCS)/Supplement 0>> def
/CMapName /CanvasExternalUCS def
/CMapType 2 def
1 begincodespacerange
<00> <FF> endcodespacerange`)
	for first := start; first < end; first += 100 {
		last := min(first+100, end)
		_, _ = fmt.Fprintf(&cmap, "\n%d beginbfchar", last-first)
		for i := first; i < last; i++ {
			value, _ := subset.Text(i)
			_, _ = fmt.Fprintf(&cmap, "\n<%02X> <", i-start+1)
			for _, unit := range utf16.Encode([]rune(value)) {
				_, _ = fmt.Fprintf(&cmap, "%04X", unit)
			}
			cmap.WriteByte('>')
		}
		cmap.WriteString("\nendbfchar")
	}
	//nolint:dupword // 两个 end 分别结束 CMap 所在字典和 CIDInit 字典。
	cmap.WriteString("\nendcmap\nCMapName currentdict /CMap defineresource pop\nend\nend")
	stream := pdfStream{dict: pdfDict{}, stream: cmap.Bytes()}
	if w.compress {
		stream.dict["Filter"] = pdfFilterFlate
	}
	toUnicode := w.writeObject(stream)
	scale := 1000.0 / float64(font.Head.UnitsPerEm)
	differences, widths := pdfArray{1}, pdfArray{}
	for i := start; i < end; i++ {
		text, _ := subset.Text(i)
		differences = append(differences, externalGlyphName(font, subset.glyphs[i], text))
		widths = append(widths, int(scale*float64(font.GlyphAdvance(subset.glyphs[i]))+0.5))
	}
	first, last := 1, end-start
	if last == 0 {
		first, last = 0, 0
		widths = append(widths, 0)
	}
	name := w.externalBaseFont(font)
	ascent, descent := fontDescriptorMetrics(font)
	descriptor := pdfDict{
		"Type": pdfName("FontDescriptor"), "FontName": pdfName(name), "Flags": externalFontFlags(font),
		"FontBBox": pdfArray{
			int(scale * float64(font.Head.XMin)), int(scale * float64(font.Head.YMin)),
			int(scale * float64(font.Head.XMax)), int(scale * float64(font.Head.YMax)),
		},
		"ItalicAngle": font.Post.ItalicAngle, "Ascent": ascent, "Descent": descent,
		"CapHeight": int(scale * float64(font.OS2.SCapHeight)), "StemV": 80,
	}
	dict := pdfDict{
		"Type": pdfName("Font"), "Subtype": pdfName("TrueType"), "BaseFont": pdfName(name),
		"FirstChar": first, "LastChar": last, "Widths": widths,
		"Encoding":       pdfDict{"Type": pdfName("Encoding"), "Differences": differences},
		"ToUnicode":      toUnicode,
		"FontDescriptor": descriptor,
	}
	if family := w.externalReferenceFamily(font); family != "" {
		descriptor["FontFamily"] = pdfTextString(family)
	}
	w.objOffsets[ref-1] = w.pos
	w.write("%v 0 obj\n", ref)
	w.writeVal(dict)
	w.write("\nendobj\n")
}

func (w *pdfWriter) writeOtherFonts(fonts map[*canvas.Font]map[int]pdfRef) {
	type entry struct {
		ref  pdfRef
		font *canvas.Font
		bank int
	}
	var entries []entry
	for font, banks := range fonts {
		for bank, ref := range banks {
			entries = append(entries, entry{ref, font, bank})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ref < entries[j].ref })
	for _, e := range entries {
		w.writeOtherFont(e.ref, e.font, e.bank)
	}
}
