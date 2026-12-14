package pdf

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"math"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cfont "github.com/zc310/ofd/internal/thirdparty/font"
)

func standardFontName(font *canvas.Font) string {
	switch strings.ToLower(font.Name()) {
	case "courier":
		if font.Style() == canvas.FontRegular {
			return "Courier"
		} else if font.Style() == canvas.FontBold {
			return "Courier-Bold"
		} else if font.Style() == canvas.FontItalic {
			return "Courier-Oblique"
		} else if font.Style() == canvas.FontBold|canvas.FontItalic {
			return "Courier-BoldOblique"
		}
	case "dingbats":
		if font.Style() == canvas.FontRegular {
			return "ZapfDingbats"
		}
	case "helvetica":
		if font.Style() == canvas.FontRegular {
			return "Helvetica"
		} else if font.Style() == canvas.FontBold {
			return "Helvetica-Bold"
		} else if font.Style() == canvas.FontItalic {
			return "Helvetica-Oblique"
		} else if font.Style() == canvas.FontBold|canvas.FontItalic {
			return "Helvetica-BoldOblique"
		}
	case "symbol":
		if font.Style() == canvas.FontRegular {
			return "Symbol"
		}
	case "times":
		if font.Style() == canvas.FontRegular {
			return "Times-Roman"
		} else if font.Style() == canvas.FontBold {
			return "Times-Bold"
		} else if font.Style() == canvas.FontItalic {
			return "Times-Italic"
		} else if font.Style() == canvas.FontBold|canvas.FontItalic {
			return "Times-BoldItalic"
		}
	}
	return ""
}

func (w *pdfWriter) getFont(font *canvas.Font, vertical bool) pdfRef {
	fonts := w.fontsH
	if vertical {
		fonts = w.fontsV
	}
	if ref, ok := fonts[font]; ok {
		return ref
	}
	if ref, ok := w.fontsStd[font]; ok {
		return ref
	}
	if standardFont := standardFontName(font); standardFont != "" && font.Source == canvas.FontSourceUnknown {
		// handle 14 embedded standard fonts in PDF if name and style match
		dict := pdfDict{
			"Type":     pdfName("Font"),
			"Subtype":  pdfName("Type1"),
			"BaseFont": pdfName(standardFont),
			"Encoding": pdfName("WinAnsiEncoding"),
		}
		ref := w.writeObject(dict)
		w.fontsStd[font] = ref
		// don't set fontSubset
		return ref
	}

	w.objOffsets = append(w.objOffsets, 0)
	ref := pdfRef(len(w.objOffsets))
	fonts[font] = ref
	if w.fontSubset[font] == nil {
		w.fontSubset[font] = newPDFFontSubsetter()
	}
	return ref
}

// subsetTag returns a deterministic six-uppercase-letter subset tag derived
// from the embedded font program so that identical programs yield identical tags
// Some PostScript printers cache embedded fonts by name.
func subsetTag(fontProgram []byte) string {
	var tag [6]byte
	checksum := crc32.ChecksumIEEE(fontProgram)
	for i := 0; i < 6; i++ {
		tag[i] = 'A' + byte(checksum%26)
		checksum >>= 5 // divide by 32, 6 times comes to 2^30, inside the checksum range
	}
	return string(tag[:])
}

// PDF 字体描述符使用排版度量，避免 Windows/hhea 为容纳重音而扩大的行框
// 干扰相邻文字行的提取。OS/2 缺少有效值时回退 hhea。
// ISO 32000-1 §9.8.1 表122规定 Descent 为负，Ascent 不含重音字符高度。
func fontDescriptorMetrics(font *canvas.Font) (int, int) {
	sfnt := font.SFNT
	ascent, descent := sfnt.Hhea.Ascender, sfnt.Hhea.Descender
	if sfnt.OS2 != nil && sfnt.OS2.STypoAscender > 0 && sfnt.OS2.STypoDescender < 0 {
		ascent, descent = sfnt.OS2.STypoAscender, sfnt.OS2.STypoDescender
	}
	scale := 1000.0 / float64(sfnt.Head.UnitsPerEm)
	return int(scale * float64(ascent)), -int(scale * math.Abs(float64(descent)))
}

func (w *pdfWriter) writeFont(ref pdfRef, font *canvas.Font, vertical bool) {
	// CFF 子集保留数值 CID 并按新 GID 重建 FDSelect（Adobe 5176 §13、§18）。
	// 页内字符码经 Encoding 映射到 CID，不能把子集 GID 当成原始 CID。
	sfnt := font.SFNT
	fontSubset := w.fontSubset[font]
	glyphIDs := fontSubset.List() // also when not subsetting, to minimize cmap table
	if err := fontSubset.err; err != nil {
		w.err = err
		return
	}
	embed := !w.omitExternalFonts || font.Source != canvas.FontSourceExternal
	subset := w.subset && embed
	if subset {
		sfntSubset, err := sfnt.Subset(glyphIDs, cfont.SubsetOptions{Tables: cfont.KeepPDFTables})
		if err == nil {
			sfnt = sfntSubset
		} else {
			w.err = fmt.Errorf("font subsetting failed: %w", err)
			return
		}
	}
	var fontProgram []byte
	if embed {
		fontProgram = sfnt.Write()
	}
	var cffCIDs []uint16
	cffCIDKeyed := false
	cidSystemInfo := pdfDict{"Registry": "Adobe", "Ordering": "Identity", "Supplement": 0}
	if !embed && w.externalFont(font) {
		cidSystemInfo = pdfDict{"Registry": "Adobe", "Ordering": "GB1", "Supplement": 5}
		cffCIDs = make([]uint16, len(glyphIDs))
		copy(cffCIDs, fontSubset.cids)
	} else if embed && sfnt.IsCFF && sfnt.CFF != nil {
		registry, ordering, supplement, cidKeyed := sfnt.CFF.CIDSystemInfo()
		cffCIDKeyed = cidKeyed
		if cidKeyed {
			cidSystemInfo = pdfDict{"Registry": registry, "Ordering": ordering, "Supplement": supplement}
			// Embed the original CFF directly as CIDFontType0C. OpenType streams
			// make some readers derive a GID map from ToUnicode instead of the
			// CFF charset when the Encoding CMap is nonidentity.
			if embed {
				fontProgram = sfnt.Tables["CFF "]
			}
		}
		cffCIDs = make([]uint16, len(glyphIDs))
		for i, glyphID := range glyphIDs {
			if subset {
				glyphID = uint16(i)
			}
			cid := glyphID // name-keyed OpenType CFF uses glyph IDs
			if cidKeyed {
				var ok bool
				if cid, ok = sfnt.CFF.GlyphCID(glyphID); !ok {
					w.err = fmt.Errorf("CFF charset has no CID for glyph %d", glyphID)
					return
				}
			}
			cffCIDs[i] = cid
		}
	}

	// calculate the character widths for the W array and shorten it
	f := 1000.0 / float64(font.Head.UnitsPerEm)
	widths := make([]int, len(glyphIDs)+1)
	for subsetGlyphID, glyphID := range glyphIDs {
		widths[subsetGlyphID] = int(f*float64(font.GlyphAdvance(glyphID)) + 0.5)
	}
	DW := widths[0]
	W := pdfArray{}
	i, j := 1, 1
	for k, width := range widths {
		if k != 0 && width != widths[j] {
			if 4 < k-j { // at about 5 equal widths, it would be shorter using the other notation format
				if i < j {
					arr := pdfArray{}
					for _, w := range widths[i:j] {
						arr = append(arr, w)
					}
					W = append(W, i, arr)
				}
				if widths[j] != DW {
					W = append(W, j, k-1, widths[j])
				}
				i = k
			}
			j = k
		}
	}
	if i < len(widths) {
		arr := pdfArray{}
		for _, w := range widths[i:] {
			arr = append(arr, w)
		}
		W = append(W, i, arr)
	}
	if cffCIDs != nil {
		// W is indexed by CID, while ToUnicode and page strings use the compact
		// character codes. CIDToGIDMap is defined only for CIDFontType2.
		byCID := make(map[uint16]int, len(cffCIDs))
		for i, cid := range cffCIDs {
			if _, exists := byCID[cid]; !exists {
				byCID[cid] = widths[i]
			}
		}
		ids := make([]int, 0, len(byCID))
		for cid := range byCID {
			ids = append(ids, int(cid))
		}
		sort.Ints(ids)
		W = pdfArray{}
		for _, cid := range ids {
			if width := byCID[uint16(cid)]; width != DW {
				W = append(W, cid, pdfArray{width})
			}
		}
	}

	// create ToUnicode CMap
	toUnicode := bytes.Buffer{}
	_, _ = fmt.Fprintf(&toUnicode, `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo <</Registry(Adobe)/Ordering(UCS)/Supplement 0>> def
/CMapName /Adobe-Identity-UCS def
/CMapType 2 def
1 begincodespacerange
<0000> <FFFF> endcodespacerange`)
	for start := 1; start < len(glyphIDs); start += 100 {
		end := min(start+100, len(glyphIDs))
		_, _ = fmt.Fprintf(&toUnicode, "\n%d beginbfchar", end-start)
		for code := start; code < end; code++ {
			value, known := fontSubset.Text(code)
			if !known {
				value = "\uFFFD"
				if runes := font.GlyphToUnicode(glyphIDs[code]); len(runes) > 0 {
					value = string(runes[0])
				}
			}
			_, _ = fmt.Fprintf(&toUnicode, "\n<%04X> <", code)
			for _, unit := range utf16.Encode([]rune(value)) {
				_, _ = fmt.Fprintf(&toUnicode, "%04X", unit)
			}
			toUnicode.WriteByte('>')
		}
		toUnicode.WriteString("\nendbfchar")
	}
	//nolint:dupword // 两个 end 分别结束 CMap 所在字典和 CIDInit 字典，不是重复文字。
	_, _ = fmt.Fprintf(&toUnicode, `
endcmap
CMapName currentdict /CMap defineresource pop
end
end`)
	toUnicodeStream := pdfStream{
		dict:   pdfDict{},
		stream: toUnicode.Bytes(),
	}
	if w.compress {
		toUnicodeStream.dict["Filter"] = pdfFilterFlate
	}
	toUnicodeRef := w.writeObject(toUnicodeStream)

	fontProgramStream := pdfStream{
		dict:   pdfDict{},
		stream: fontProgram,
	}
	if w.compress {
		fontProgramStream.dict["Filter"] = pdfFilterFlate
	}

	// write font program
	var cidSubtype string
	var fontfileKey pdfName
	var fontfileRef pdfRef
	switch {
	case !embed:
		// 无字体程序时由阅读器选择替代字体，不写原字体的字形编号。
		cidSubtype = "CIDFontType2"
	case font.IsTrueType:
		cidSubtype = "CIDFontType2"
		fontfileKey = "FontFile2"
		fontfileRef = w.writeObject(fontProgramStream)
	case font.IsCFF:
		cidSubtype = "CIDFontType0"
		fontfileKey = "FontFile3"
		fontProgramStream.dict["Subtype"] = pdfName("OpenType")
		if cffCIDKeyed {
			fontProgramStream.dict["Subtype"] = pdfName("CIDFontType0C")
		}
		fontfileRef = w.writeObject(fontProgramStream)
	}

	// get name and CID subtype
	name := font.Name()
	if records := font.SFNT.Name.Get(cfont.NamePostScript); 0 < len(records) {
		name = records[0].String()
	}
	baseFont := strings.ReplaceAll(name, " ", "")
	if !embed {
		baseFont = w.externalBaseFont(font)
	}
	if subset {
		baseFont = subsetTag(fontProgram) + "+" + baseFont
	}

	var encoding interface{} = pdfName("Identity-H")
	if vertical {
		encoding = pdfName("Identity-V")
	}
	if cffCIDs != nil {
		mode := 0
		if vertical {
			mode = 1
		}
		var cmap strings.Builder
		_, _ = fmt.Fprintf(&cmap, "/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n/CMapName /CanvasGlyphs def\n/CMapType 1 def\n/WMode %d def\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n", mode)
		for start := 0; start < len(cffCIDs); start += 100 {
			end := min(start+100, len(cffCIDs))
			_, _ = fmt.Fprintf(&cmap, "%d begincidchar\n", end-start)
			for code := start; code < end; code++ {
				_, _ = fmt.Fprintf(&cmap, "<%04X> %d\n", code, cffCIDs[code])
			}
			cmap.WriteString("endcidchar\n")
		}
		cmap.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
		stream := pdfStream{dict: pdfDict{"Type": pdfName("CMap"), "CMapName": pdfName("CanvasGlyphs"), "CIDSystemInfo": cidSystemInfo, "WMode": mode}, stream: []byte(cmap.String())}
		if w.compress {
			stream.dict["Filter"] = pdfFilterFlate
		}
		encoding = w.writeObject(stream)
	}

	// Type0 fonts support two-byte page codes. Their descendant metrics and
	// CFF charset are indexed by CID; ToUnicode remains indexed by page code.
	ascent, descent := fontDescriptorMetrics(font)
	descriptor := pdfDict{
		"Type":     pdfName("FontDescriptor"),
		"FontName": pdfName(baseFont),
		"Flags":    4, // Symbolic
		"FontBBox": pdfArray{
			int(f * float64(font.Head.XMin)),
			int(f * float64(font.Head.YMin)),
			int(f * float64(font.Head.XMax)),
			int(f * float64(font.Head.YMax)),
		},
		"ItalicAngle": float64(font.Post.ItalicAngle),
		"Ascent":      ascent,
		"Descent":     descent,
		"CapHeight":   int(f * float64(font.OS2.SCapHeight)),
		"StemV":       80, // taken from Inkscape, should be calculated somehow, maybe use: 10+220*(usWeightClass-50)/900
	}
	descendant := pdfDict{
		"Type":           pdfName("Font"),
		"Subtype":        pdfName(cidSubtype),
		"BaseFont":       pdfName(baseFont),
		"DW":             DW,
		"W":              W,
		"CIDSystemInfo":  cidSystemInfo,
		"FontDescriptor": descriptor,
	}
	dict := pdfDict{
		"Type":            pdfName("Font"),
		"Subtype":         pdfName("Type0"),
		"BaseFont":        pdfName(baseFont),
		"Encoding":        encoding,
		"ToUnicode":       toUnicodeRef,
		"DescendantFonts": pdfArray{descendant},
	}
	if embed && fontfileKey != "" {
		descriptor[fontfileKey] = fontfileRef
	}

	if embed && !subset && font.IsTrueType {
		cidToGIDMap := make([]byte, 2*len(glyphIDs))
		for subsetGlyphID, glyphID := range glyphIDs {
			j := int(subsetGlyphID) * 2
			cidToGIDMap[j+0] = byte((glyphID & 0xFF00) >> 8)
			cidToGIDMap[j+1] = byte(glyphID & 0x00FF)
		}
		cidToGIDMapStream := pdfStream{
			dict:   pdfDict{},
			stream: cidToGIDMap,
		}
		if w.compress {
			cidToGIDMapStream.dict["Filter"] = pdfFilterFlate
		}
		cidToGIDMapRef := w.writeObject(cidToGIDMapStream)
		descendant["CIDToGIDMap"] = cidToGIDMapRef
	} else if embed && font.IsTrueType {
		// CIDs equal the new (subset) glyph IDs; Identity is the spec default
		// when CIDToGIDMap is absent, but strict RIPs are happier with it
		// spelled out (matches Acrobat/Affinity output).
		descendant["CIDToGIDMap"] = pdfName("Identity")
	}

	w.objOffsets[ref-1] = w.pos
	w.write("%v 0 obj\n", ref)
	w.writeVal(dict)
	w.write("\nendobj\n")
}

func (w *pdfWriter) writeFonts(fontMap map[*canvas.Font]pdfRef, vertical bool) {
	// sort fonts by ref to make PDF deterministic
	refs := make([]pdfRef, 0, len(fontMap))
	refMap := make(map[pdfRef]*canvas.Font, len(fontMap))
	for font, ref := range fontMap {
		refs = append(refs, ref)
		refMap[ref] = font
	}
	sort.Slice(refs, func(i, j int) bool {
		return refs[i] < refs[j]
	})
	for _, ref := range refs {
		w.writeFont(ref, refMap[ref], vertical)
	}
}
