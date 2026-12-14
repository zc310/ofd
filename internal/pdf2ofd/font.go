package pdf2ofd

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/benoitkugler/textlayout/fonts/glyphsnames"
	"github.com/benoitkugler/textlayout/fonts/simpleencodings"
	pdffont "github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/fontrepair"
	fontparser "github.com/zc310/ofd/internal/thirdparty/font"
)

func (p *pdfInterpreter) loadFont(font *pdfFontInfo, object types.Object) {
	dict, err := p.ctx.XRefTable.DereferenceDict(object)
	if err != nil || dict == nil {
		p.report("font.resource", fmt.Sprintf("无法读取字体资源: %v", err))
		return
	}
	if subtype, ok := dereferenceName(p.ctx, dict["Subtype"]); ok && subtype == "Type0" {
		font.codeBytes = 2
	}
	if encoding, ok := dereferenceName(p.ctx, dict["Encoding"]); ok {
		font.encoding = encoding
	}
	font.vertical = strings.HasSuffix(font.encoding, "-V")
	p.loadFontWritingMode(font, dict)
	if baseFont, ok := dereferenceName(p.ctx, dict["BaseFont"]); ok {
		font.familyName = decodePDFName(strings.TrimPrefix(baseFont, "/"))
	}
	firstCharObject, found := dict.Find("FirstChar")
	if value, ok := p.dereferencedNumber(firstCharObject); found && ok {
		widthsObject, found := dict.Find("Widths")
		if found {
			if widths, err := p.ctx.XRefTable.DereferenceArray(widthsObject); err == nil {
				for i, object := range widths {
					if width, ok := p.dereferencedNumber(object); ok {
						font.widths[int(value)+i] = width
					}
				}
			}
		}
	}
	descriptorObject, found := dict.Find("FontDescriptor")
	if !found {
		// Type0 字体的 FontDescriptor 在 DescendantFonts[0] 里。DescendantFonts 常用
		// 间接引用（/DescendantFonts 12 0 R），而 ArrayEntry 只做类型断言不解引用，
		// 直接读会得到 nil，于是子字体的 FontDescriptor 连同 FontFile3 一起丢失——
		// 中文字体全部退化成没有字形数据的空字体，页面上表现为文字不可见。
		// Widths 那里已经用 DereferenceArray，这里同样必须走解引用。
		if object, hasDescendants := dict.Find("DescendantFonts"); hasDescendants {
			if descendants, descendantsErr := p.ctx.XRefTable.DereferenceArray(object); descendantsErr == nil && len(descendants) > 0 {
				if descendant, descendantErr := p.ctx.XRefTable.DereferenceDict(descendants[0]); descendantErr == nil && descendant != nil {
					descriptorObject, found = descendant.Find("FontDescriptor")
				}
			}
		}
	}
	if descriptor, err := p.ctx.XRefTable.DereferenceDict(descriptorObject); found && err == nil && descriptor != nil {
		missingWidthObject, found := descriptor.Find("MissingWidth")
		if value, ok := p.dereferencedNumber(missingWidthObject); found && ok {
			font.defaultW = value
		}
		p.loadFontVerticalMetrics(font, descriptor)
		p.loadEmbeddedFont(font, descriptor)
	}
	if object, found := dict.Find("ToUnicode"); found {
		if stream, _, err := p.ctx.XRefTable.DereferenceStreamDict(object); err == nil && stream != nil {
			if err := p.decodeStream(stream, 0); err == nil {
				if font.encodingCMap != nil {
					font.encodedUnicode = make(map[uint64]string)
					parsePDFToUnicodeMapping(stream.Content, p.control, font.encodedUnicode)
				} else {
					font.toUnicode = parsePDFToUnicode(stream.Content, p.control)
				}
			} else {
				p.report("font.unicode", "字体 ToUnicode 无法解码: "+err.Error())
			}
		}
	}
	if len(font.data) > 0 {
		if sfnt, err := fontparser.ParseSFNT(font.data, 0); err == nil && sfnt != nil {
			font.sfnt = sfnt
			// 内嵌字体的实际字形范围可能超出 PDF 描述符的上伸、下伸度量。
			if sfnt.Head != nil && sfnt.Head.UnitsPerEm > 0 {
				scale := 1000 / float64(sfnt.Head.UnitsPerEm)
				font.ascent = math.Max(font.ascent, float64(sfnt.Head.YMax)*scale)
				font.descent = math.Max(font.descent, -float64(sfnt.Head.YMin)*scale)
			}
		}
	}
	// 部分字体（尤其 Type3 与无 ToUnicode 的子集字体）只提供 /Encoding 的
	// /Differences 字形名。必须按标准字形表补出 Unicode，否则解码会退化成
	// 原始字节，正文出现乱码。ToUnicode 优先，仅补齐缺失的编码。
	if font.codeBytes == 1 && font.predefined == nil && font.encodingCMap == nil {
		if mapping := p.applySimpleEncoding(font, dict); len(font.widths) == 0 {
			ctx := context.Background()
			if p.control != nil {
				ctx = p.control.ctx
			}
			if err := applyCoreFontWidths(ctx, font, mapping); err != nil {
				p.control.fail(err)
				return
			}
		}
	}
	font.codeToGID = p.pdfFontCodeToGID(*font, dict)
	font.glyphWidths = pdfFontGlyphWidths(font.sfnt, font.codeToGID)
	if object, hasDescendants := dict.Find("DescendantFonts"); hasDescendants {
		// 与上面读 FontDescriptor 同一原因：DescendantFonts 是间接引用时 ArrayEntry
		// 返回 nil，/DW、/W 与 CIDToGIDMap 会连同字体数据一起丢掉。
		if descendants, err := p.ctx.XRefTable.DereferenceArray(object); err == nil && len(descendants) > 0 {
			if descendant, descendantErr := p.ctx.XRefTable.DereferenceDict(descendants[0]); descendantErr == nil && descendant != nil {
				font.defaultW = 1000
				defaultWidthObject, found := descendant.Find("DW")
				if value, ok := p.dereferencedNumber(defaultWidthObject); found && ok {
					font.defaultW = value
				}
				if object, found := descendant.Find("W"); found {
					p.loadCIDWidths(font, object)
				}
				p.loadCIDToGID(font, descendant)
				if font.vertical {
					p.loadCIDVerticalMetrics(font, descendant)
				}
			}
		}
	}
	// CID 字体没有 /Encoding + /Widths 布局，/W 按 CID 给出字宽。嵌入字体的
	// hmtx 可能只是占位值（如 CFF 包装后统一为默认字宽），必须用 PDF /W 生成
	// DeltaX，否则阅读器按内嵌字体字宽排版会把文字挤在一起或错位。
	if font.codeBytes == 2 && font.sfnt != nil {
		font.glyphWidths = pdfCIDFontGlyphWidths(font.widths, font.sfnt)
	}
	prepareCIDUnicode(font)
	font.maxUnicodeBytes = 4
	if font.predefined != nil || font.encodingCMap != nil {
		font.maxUnicodeBytes = 8 // Adobe CID tables may return a base and variation selector.
	}
	for _, value := range font.toUnicode {
		if int64(len(value)) > font.maxUnicodeBytes {
			font.maxUnicodeBytes = int64(len(value))
		}
	}
	for _, value := range font.encodedUnicode {
		if int64(len(value)) > font.maxUnicodeBytes {
			font.maxUnicodeBytes = int64(len(value))
		}
	}
	if subtype, ok := dereferenceName(p.ctx, dict["Subtype"]); ok && subtype == "Type3" {
		p.loadType3Font(font, dict)
	}
	if font.vertical && font.type3 == nil && len(font.data) == 0 {
		p.loadVerticalSubstitute(font)
	}
}

// loadFontVerticalMetrics 保留 PDF 字体的垂直范围，供 OFD Boundary 包住下伸笔画。
// FontBBox 与 Ascent/Descent 取并集，缺失度量时由内嵌字体的 head 表补充。
func (p *pdfInterpreter) loadFontVerticalMetrics(font *pdfFontInfo, descriptor types.Dict) {
	if value, ok := p.dereferencedNumber(descriptor["Ascent"]); ok {
		font.ascent = math.Max(0, value)
	}
	if value, ok := p.dereferencedNumber(descriptor["Descent"]); ok {
		font.descent = math.Max(0, -value)
	}
	if box, err := p.ctx.XRefTable.DereferenceArray(descriptor["FontBBox"]); err == nil && len(box) == 4 {
		if value, ok := p.dereferencedNumber(box[1]); ok {
			font.descent = math.Max(font.descent, -value)
		}
		if value, ok := p.dereferencedNumber(box[3]); ok {
			font.ascent = math.Max(font.ascent, value)
		}
	}
}

// prepareCIDUnicode 为没有 /ToUnicode 的 CID 字体开启 cmap 反查。
//
// 不能靠遍历 /W 来预生成映射：子集字体的 /W 通常只列少数几个 CID（其余用 /DW
// 默认宽度），这份文档三个中文字体的 /W 各只有 2、8、7 项，而实际用到 74、25、20
// 个字形。因此改为由 pdfFontInfo.cidUnicode 按正文实际出现的 CID 惰性反查。
func prepareCIDUnicode(font *pdfFontInfo) {
	// 有 ToUnicode 时以它为准，不用字符集反查的结果覆盖。
	if len(font.toUnicode) > 0 || len(font.encodedUnicode) > 0 || (font.codeBytes != 2 && font.encodingCMap == nil) || font.sfnt == nil {
		return
	}
	font.cidFromCmap = true
	if font.toUnicode == nil {
		font.toUnicode = map[uint32]string{}
	}
	if font.encodingCMap != nil && font.encodedUnicode == nil {
		font.encodedUnicode = map[uint64]string{}
	}
}

// unicodeForGlyph 从 cmap 的反向映射里取出该字形对应的真实 Unicode。
//
// 修复后的 CID CFF 里同一个 GID 有两条码位：私有区的 F0000+CID 与字符集给出的
// Unicode。私有区码位必须排除，否则正文会写进 U+F0000 一段的字符。
func unicodeForGlyph(sfnt *fontparser.SFNT, glyph uint16) (string, bool) {
	for _, r := range sfnt.GlyphToUnicode(glyph) {
		if r < 0 || isPrivateUseRune(r) {
			continue
		}
		return string(r), true
	}
	return "", false
}

// isPrivateUseRune 判断码位是否落在 Unicode 三个私有区。fontrepair 用 F0000 段
// 承载 CID→字形映射，这里排除的正是它自己写进去的那些码位。
func isPrivateUseRune(r rune) bool {
	switch {
	case r >= 0xE000 && r <= 0xF8FF: // BMP 私有区
		return true
	case r >= 0xF0000 && r <= 0xFFFFD: // 私有区 A
		return true
	case r >= 0x100000 && r <= 0x10FFFD: // 私有区 B
		return true
	}
	return false
}

// applySimpleEncoding 按简单字体的 /Encoding 补齐 code→Unicode 映射。Type3 与
// 部分子集字体没有 /ToUnicode，只给出 /Encoding 的 /Differences（标准字形名）。
// 不补齐时 decodePDFText 会退回原始字节，正文出现乱码。已有 ToUnicode 的编码
// 保持不变，仅补充缺失项。
//
// 返回本次按 /Encoding 得到的 code→Unicode 映射，供基础 14 字体补字宽复用。
func (p *pdfInterpreter) applySimpleEncoding(font *pdfFontInfo, dict types.Dict) map[uint32]string {
	encodingObject, found := dict.Find("Encoding")
	if !found {
		switch coreFontName(font.familyName) {
		case "Symbol":
			font.encoding = "SymbolEncoding"
		case "ZapfDingbats":
			font.encoding = "ZapfDingbatsEncoding"
		default:
			return nil
		}
		mapping := map[uint32]string{}
		fillPDFBaseEncoding(font.encoding, mapping)
		if font.toUnicode == nil {
			font.toUnicode = map[uint32]string{}
		}
		for code, value := range mapping {
			if _, exists := font.toUnicode[code]; !exists {
				font.toUnicode[code] = value
			}
		}
		return mapping
	}
	mapping := map[uint32]string{}
	switch value := encodingObject.(type) {
	case types.Name:
		fillPDFBaseEncoding(value.Value(), mapping)
	default:
		if name, ok := dereferenceName(p.ctx, encodingObject); ok {
			fillPDFBaseEncoding(name, mapping)
			break
		}
		encodingDict, err := p.ctx.XRefTable.DereferenceDict(encodingObject)
		if err != nil || encodingDict == nil {
			return nil
		}
		base := "StandardEncoding"
		if baseName := encodingDict.NameEntry("BaseEncoding"); baseName != nil {
			base = *baseName
		}
		fillPDFBaseEncoding(base, mapping)
		differences, found := encodingDict.Find("Differences")
		if !found {
			break
		}
		values, err := p.ctx.XRefTable.DereferenceArray(differences)
		if err != nil {
			break
		}
		code := -1
		for _, item := range values {
			if number, ok := integerValue(item); ok {
				code = number
				continue
			}
			name, ok := item.(types.Name)
			if !ok || code < 0 || code > 255 {
				continue
			}
			glyphName := strings.TrimPrefix(name.Value(), "/")
			if font.sfnt != nil && font.sfnt.IsCFF && isCustomCFFGlyphName(glyphName) && font.sfnt.FindGlyphName(glyphName) != 0 {
				// 某些 CFF 子集把 G21、G36 等内部名称用作任意字形名；
				// 字形名库可能恰好把它们别名到无关 ASCII 字符。
				delete(mapping, uint32(code))
			} else if r, ok := glyphsnames.GlyphToRune(glyphName); ok {
				mapping[uint32(code)] = string(r)
			} else {
				// Differences 会覆盖 BaseEncoding。未知自定义字形名不能沿用
				// 同一码值原有的 ASCII 字符，否则会丢失后续按 GID 渲染的含义。
				delete(mapping, uint32(code))
			}
			code++
		}
	}
	if len(mapping) == 0 {
		return nil
	}
	if font.toUnicode == nil {
		font.toUnicode = map[uint32]string{}
	}
	for code, value := range mapping {
		if _, exists := font.toUnicode[code]; !exists {
			font.toUnicode[code] = value
		}
	}
	return mapping
}

func isCustomCFFGlyphName(name string) bool {
	if len(name) != 3 || name[0] != 'G' {
		return false
	}
	for _, value := range name[1:] {
		if !((value >= '0' && value <= '9') || (value >= 'A' && value <= 'F') || (value >= 'a' && value <= 'f')) {
			return false
		}
	}
	return true
}

// coreFontName 归一化 /BaseFont 并判断是否属于 PDF 基础 14 字体。子集前缀
// （ABCDEF+Helvetica）要去掉；非基础 14 返回空串。
func coreFontName(baseFont string) string {
	name := baseFont
	// Type1 的子集前缀固定为 6 个字母加 '+'（如 LTHEGL+FZHTK--GBK1-0）。
	if index := strings.IndexByte(name, '+'); index >= 0 && index == 6 {
		name = name[index+1:]
	}
	if pdffont.IsCoreFont(name) {
		return name
	}
	return ""
}

// applyCoreFontWidths 用基础 14 字体的内置字宽补齐 font.widths。
//
// 这 14 个字体按 PDF 规范不要求写 /Widths，阅读器必须自带度量。不补时
// pdfCodeWidth 会对每个字符回落到 defaultW（500），整段文字按等宽推进，
// 字距与实际排版不符（"Hello ASCII" 会算成 27.16mm，正确值是 25.53mm）。
//
// mapping 是 applySimpleEncoding 得到的 code→Unicode；字体没写 /Encoding 时
// 按规范默认使用标准编码。
func applyCoreFontWidths(ctx context.Context, font *pdfFontInfo, mapping map[uint32]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name := coreFontName(font.familyName)
	if name == "" {
		return nil
	}
	if len(mapping) == 0 {
		// 无 /Encoding：基础 14 默认标准编码。
		mapping = map[uint32]string{}
		fillPDFBaseEncoding("StandardEncoding", mapping)
	}
	widths := make(map[int]float64, len(mapping))
	for code, text := range mapping {
		r, size := utf8.DecodeRuneInString(text)
		if r == utf8.RuneError || size == 0 {
			continue
		}
		// 只用首码位查字宽：/Differences 指向的合成字形（uniXXXX、字母加
		// 变音符）没有独立宽度，查不到时交给 defaultW。
		width, err := pdffont.CharWidth(ctx, name, r)
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || width <= 0 {
			continue
		}
		widths[int(code)] = float64(width)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(widths) > 0 {
		font.widths = widths
	}
	return nil
}

// fillPDFBaseEncoding 填充简单字体的基础编码（WinAnsi/MacRoman/标准编码等）。
func fillPDFBaseEncoding(name string, out map[uint32]string) {
	var table simpleencodings.Encoding
	switch strings.TrimPrefix(name, "/") {
	case "WinAnsiEncoding":
		table = simpleencodings.WinAnsi
	case "MacRomanEncoding":
		table = simpleencodings.MacRoman
	case "MacExpertEncoding":
		table = simpleencodings.MacExpert
	case "SymbolEncoding", "Symbol":
		table = simpleencodings.Symbol
	case "ZapfDingbatsEncoding", "ZapfDingbats":
		table = simpleencodings.ZapfDingbats
	default:
		table = simpleencodings.AdobeStandard
	}
	for code, r := range table.ByteToRune() {
		out[uint32(code)] = string(r)
	}
}

func (p *pdfInterpreter) loadCIDToGID(font *pdfFontInfo, descendant types.Dict) {
	object, found := descendant.Find("CIDToGIDMap")
	if !found {
		return
	}
	if name, ok := dereferenceName(p.ctx, object); ok && name == "Identity" {
		return
	}
	stream, _, err := p.ctx.XRefTable.DereferenceStreamDict(object)
	if err != nil || stream == nil {
		return
	}
	if err := p.decodeStream(stream, 0); err != nil {
		p.report("font.glyphmap", err.Error())
		return
	}
	font.cidToGID = pdfCIDToGIDMap(stream.Content)
}

const maxCIDToGIDEntries = 1 << 16

func pdfCIDToGIDMap(data []byte) map[uint16]uint16 {
	entries := len(data) / 2
	if entries > maxCIDToGIDEntries {
		entries = maxCIDToGIDEntries
	}
	mapping := make(map[uint16]uint16, entries)
	for index := 0; index < entries*2; index += 2 {
		mapping[uint16(index/2)] = uint16(data[index])<<8 | uint16(data[index+1])
	}
	return mapping
}

func (p *pdfInterpreter) pdfFontCodeToGID(font pdfFontInfo, dict types.Dict) map[uint32]uint16 {
	if font.sfnt == nil || font.codeBytes != 1 || font.predefined != nil || font.encodingCMap != nil {
		return nil
	}
	// loadFont 已解析修复后的字体；映射和字宽共享同一份只读 SFNT。
	sfnt := font.sfnt
	names := make(map[int]string, 256)
	for code := 32; code <= 126; code++ {
		names[code] = pdfStandardGlyphName(rune(code))
	}
	if encoding, found := dict.Find("Encoding"); found {
		if encodingDict, dictErr := p.ctx.XRefTable.DereferenceDict(encoding); dictErr == nil && encodingDict != nil {
			if differences, found := encodingDict.Find("Differences"); found {
				if values, arrayErr := p.ctx.XRefTable.DereferenceArray(differences); arrayErr == nil {
					code := -1
					for _, value := range values {
						if number, ok := integerValue(value); ok {
							code = number
							continue
						}
						if name, ok := value.(types.Name); ok && code >= 0 && code <= 255 {
							names[code] = strings.TrimPrefix(name.Value(), "/")
							code++
						}
					}
				}
			}
		}
	}
	result := make(map[uint32]uint16)
	for code, name := range names {
		if name == "" {
			continue
		}
		if glyph := sfnt.FindGlyphName(name); glyph != 0 {
			result[uint32(code)] = glyph
		}
	}
	// 子集字体可能使用非标准字形名（如 ReportLab 的 uF00XX），无法按标准
	// 字形名解析。此时改用字体自身的 cmap：按字符编码（优先 ToUnicode）
	// 查询 glyph，使转换器能输出 CGTransform，让阅读器直接使用内嵌字形。
	for code := 0; code <= 255; code++ {
		if _, ok := result[uint32(code)]; ok {
			continue
		}
		value := rune(code)
		if mapped, ok := font.toUnicode[uint32(code)]; ok {
			if runes := []rune(mapped); len(runes) == 1 {
				value = runes[0]
			}
		}
		if glyph := sfnt.GlyphIndex(value); glyph != 0 {
			// 非标准单字节子集可能用原始代码索引 cmap；ToUnicode 命中
			// 的另一个字形不一定是源 PDF 绘制的字形。仅在字宽能明确
			// 区分两个候选时采用原始代码，其他情况保留原有选择。
			if raw := sfnt.GlyphIndex(rune(code)); raw != 0 && raw != glyph &&
				pdfRawGlyphWidthMatches(font, code, glyph, raw) {
				glyph = raw
			}
			result[uint32(code)] = glyph
			continue
		}
		// 部分子集字体的 cmap 使用平台 1（Mac Roman）字节键，字符编码本身
		// 就是键；ToUnicode 给出的 Unicode 值反而查不到字形时回退到原始编码。
		if value != rune(code) {
			if glyph := sfnt.GlyphIndex(rune(code)); glyph != 0 {
				result[uint32(code)] = glyph
			}
		}
	}
	return result
}

// pdfRawGlyphWidthMatches 用 PDF 声明的推进宽度区分两个 cmap 候选。
// 字宽只是兼容性线索，并不能证明两个等宽字形的身份。
func pdfRawGlyphWidthMatches(font pdfFontInfo, code int, unicodeGlyph, rawGlyph uint16) bool {
	if font.sfnt == nil || font.sfnt.Head == nil || font.sfnt.Hmtx == nil || font.sfnt.Head.UnitsPerEm == 0 {
		return false
	}
	declared, ok := font.widths[code]
	if !ok || declared <= 0 {
		return false
	}
	scale := 1000 / float64(font.sfnt.Head.UnitsPerEm)
	const tolerance = 50.0
	rawDiff := math.Abs(float64(font.sfnt.GlyphAdvance(rawGlyph))*scale - declared)
	unicodeDiff := math.Abs(float64(font.sfnt.GlyphAdvance(unicodeGlyph))*scale - declared)
	return rawDiff <= tolerance && unicodeDiff > tolerance
}

// pdfFontGlyphWidths 返回字体自身 cmap 给出的逐字符宽度，换算到与 PDF
// /Widths 相同的千分之一 em 单位，用于检测内嵌字体字宽是否可信。
func pdfFontGlyphWidths(sfnt *fontparser.SFNT, codeToGID map[uint32]uint16) map[uint16]float64 {
	if len(codeToGID) == 0 || sfnt == nil || sfnt.Head == nil {
		return nil
	}
	upem := float64(sfnt.Head.UnitsPerEm)
	if upem <= 0 {
		return nil
	}
	widths := make(map[uint16]float64, len(codeToGID))
	for code, glyph := range codeToGID {
		widths[uint16(code)] = float64(sfnt.GlyphAdvance(glyph)) / upem * 1000
	}
	return widths
}

// pdfCIDFontGlyphWidths 对 CID 字体按 /W 中出现的 CID 生成"内嵌字体字形宽度"
// 表，供 pdfTextDeltas 检测 hmtx 与 PDF /W 不一致后按 /W 输出 DeltaX。CFF 包装
// 的内嵌字体通常没有真实 hmtx（统一为占位字宽），CID 与字形序也不连续，因此按
// fontrepair 私有区映射 F0000+CID 找字形再取字宽。
func pdfCIDFontGlyphWidths(pdfWidths map[int]float64, sfnt *fontparser.SFNT) map[uint16]float64 {
	if sfnt == nil || sfnt.Head == nil {
		return nil
	}
	upem := float64(sfnt.Head.UnitsPerEm)
	if upem <= 0 {
		return nil
	}
	widths := make(map[uint16]float64, len(pdfWidths))
	for code := range pdfWidths {
		if code < 0 || code > math.MaxUint16 {
			continue
		}
		if glyph := sfnt.GlyphIndex(fontrepair.GlyphRune(uint16(code))); glyph != 0 {
			widths[uint16(code)] = float64(sfnt.GlyphAdvance(glyph)) / upem * 1000
		}
	}
	return widths
}

// pdfFontCoversGlyph 判断嵌入字体是否包含指定 glyph id。CID 字体（如 TeX
// 生产者的子集）可能使用不连续的 CID 编号：code(CID) 的数值大于 numGlyphs，
// 但字形确实存在于内嵌字体中，由 fontrepair 私有区映射 F0000+CID 指向。仅凭
// code < numGlyphs 会误判字形缺失并丢弃整段 CGTransform，使斜体等文字退回
// Unicode 排版后布局与字形错乱（出现方块或错字）。
func pdfFontCoversGlyph(font pdfFontInfo, glyph uint32) bool {
	if glyph < embeddedFontGlyphCount(font.data) {
		return true
	}
	if glyph > math.MaxUint16 || font.sfnt == nil {
		return false
	}
	return font.sfnt.GlyphIndex(fontrepair.GlyphRune(uint16(glyph))) != 0
}

func pdfStandardGlyphName(value rune) string {
	if value >= '0' && value <= '9' {
		return [...]string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}[value-'0']
	}
	if value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z' {
		return string(value)
	}
	switch value {
	case ' ':
		return "space"
	case '!':
		return "exclam"
	case '"':
		return "quotedbl"
	case '#':
		return "numbersign"
	case '$':
		return "dollar"
	case '%':
		return "percent"
	case '&':
		return "ampersand"
	case '\'':
		return "quotesingle"
	case '(':
		return "parenleft"
	case ')':
		return "parenright"
	case '*':
		return "asterisk"
	case '+':
		return "plus"
	case ',':
		return "comma"
	case '-':
		return "hyphen"
	case '.':
		return "period"
	case '/':
		return "slash"
	case ':':
		return "colon"
	case ';':
		return "semicolon"
	case '<':
		return "less"
	case '=':
		return "equal"
	case '>':
		return "greater"
	case '?':
		return "question"
	case '@':
		return "at"
	case '[':
		return "bracketleft"
	case '\\':
		return "backslash"
	case ']':
		return "bracketright"
	case '^':
		return "asciicircum"
	case '_':
		return "underscore"
	case '`':
		return "grave"
	case '{':
		return "braceleft"
	case '|':
		return "bar"
	case '}':
		return "braceright"
	case '~':
		return "asciitilde"
	}
	return ""
}

// pdfFontStyleFlags 依据 PDF 字体族/PostScript 名推断 OFD 逻辑字体的粗体、
// 斜体、衬线与等宽标志。非嵌入字体没有可用的字形数据，这些标志用于让阅读器
// 回退到风格一致的系统字体（如 NimbusRomNo9L-Medi 是粗体衬线）。
func pdfFontStyleFlags(name string) (bold, italic, serif, fixedWidth bool) {
	lower := strings.ToLower(name)
	bold = strings.Contains(lower, "bold") || strings.Contains(lower, "medi") ||
		strings.Contains(lower, "semi") || strings.Contains(lower, "demi") ||
		strings.Contains(lower, "black") || strings.Contains(lower, "heavy")
	italic = strings.Contains(lower, "italic") || strings.Contains(lower, "ital") ||
		strings.Contains(lower, "oblique") || strings.Contains(lower, "slant")
	fixedWidth = strings.Contains(lower, "nimbusmon") || strings.Contains(lower, "mono") ||
		strings.Contains(lower, "courier") || strings.Contains(lower, "typewriter") ||
		strings.Contains(lower, "cmtt")
	serif = !fixedWidth && (strings.Contains(lower, "nimbusrom") || strings.Contains(lower, "roman") ||
		strings.Contains(lower, "serif") || strings.Contains(lower, "times") ||
		strings.Contains(lower, "cmr") || strings.Contains(lower, "cmsy") ||
		strings.Contains(lower, "cmmi") || strings.Contains(lower, "bookman") ||
		strings.Contains(lower, "schoolbook") || strings.Contains(lower, "georgia"))
	return bold, italic, serif, fixedWidth
}

func embeddedFontGlyphCount(data []byte) uint32 {
	if len(data) < 12 {
		return 0
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	if 12+numTables*16 > len(data) {
		return 0
	}
	for index := 0; index < numTables; index++ {
		entry := data[12+index*16 : 28+index*16]
		if string(entry[:4]) != "maxp" {
			continue
		}
		offset := int(binary.BigEndian.Uint32(entry[8:12]))
		length := int(binary.BigEndian.Uint32(entry[12:16]))
		if offset < 0 || length < 6 || offset > len(data) || length > len(data)-offset {
			return 0
		}
		return uint32(binary.BigEndian.Uint16(data[offset+4 : offset+6]))
	}
	return 0
}

func (p *pdfInterpreter) loadEmbeddedFont(font *pdfFontInfo, descriptor types.Dict) {
	var object types.Object
	var found bool
	format := ""
	if object, found = descriptor.Find("FontFile2"); found {
		format = "ttf"
	} else if object, found = descriptor.Find("FontFile3"); found {
		stream, _, err := p.ctx.XRefTable.DereferenceStreamDict(object)
		if err != nil || stream == nil {
			return
		}
		subtype := stream.NameEntry("Subtype")
		switch {
		case subtype != nil && (*subtype == "OpenType" || *subtype == "CIDFontType0C"):
			format = "otf"
		case subtype != nil && *subtype == "Type1C":
			format = "otf"
		default:
			p.report("font.format", "内嵌字体流格式尚未支持")
			return
		}
	}
	if !found {
		if _, hasType1 := descriptor.Find("FontFile"); hasType1 {
			p.report("font.type1", "内嵌 Type1 字体程序尚未支持，使用逻辑字体回退")
		}
		return
	}
	stream, _, err := p.ctx.XRefTable.DereferenceStreamDict(object)
	if err != nil || stream == nil {
		p.report("font.decode", fmt.Sprintf("内嵌字体流不可用: %v", err))
		return
	}
	maximum := int64(0)
	if p.control != nil {
		maximum = p.control.options.Limits.MaxFontBytes
	}
	if err := p.decodeStream(stream, maximum); err != nil {
		p.report("font.decode", err.Error())
		return
	}
	if len(stream.Content) == 0 {
		p.report("font.decode", "内嵌字体流为空")
		return
	}
	data := append([]byte(nil), stream.Content...)
	originalData := data
	if format == "ttf" {
		if normalized, normalizeErr := normalizeEmbeddedTrueType(data); normalizeErr == nil {
			data = normalized
		}
		if repaired, repairErr := fontrepair.Repair(data); repairErr == nil {
			data = repaired
		}
	}
	if format == "otf" {
		if repaired, repairErr := fontrepair.Repair(data); repairErr == nil {
			data = repaired
		} else if len(data) < 4 || string(data[:4]) != "OTTO" {
			p.report("font.decode", "内嵌 CFF 字体无法修复或解析")
			return
		}
	}
	font.format = format
	if p.control != nil && int64(len(data)) > maximum {
		p.control.limit("font_bytes", int64(len(data)), maximum)
		return
	}
	// 字形映射与度量继续使用修复结果，写包时按选项选择原始或修复后的字节。
	font.data = data
	if p.control == nil || !p.control.options.SaveRepairedFonts {
		font.originalData = originalData
	}
}

// normalizeEmbeddedTrueType 去掉损坏的 PDF 子集 hmtx 表尾部多余填充。少数
// 生产者会多写两个字节，导致原本可用的字体被严格的 SFNT 读取器和 canvas 拒绝。
func normalizeEmbeddedTrueType(data []byte) ([]byte, error) {
	if len(data) < 12 || binary.BigEndian.Uint32(data[:4]) != 0x00010000 {
		return data, nil
	}
	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	directoryEnd := 12 + numTables*16
	if numTables == 0 || directoryEnd > len(data) {
		return nil, errors.New("TrueType 字体目录无效")
	}
	type table struct {
		tag  [4]byte
		data []byte
	}
	tables := make([]table, 0, numTables)
	hhea, maxp, hmtx := -1, -1, -1
	for index := 0; index < numTables; index++ {
		entry := data[12+index*16 : 28+index*16]
		offset := int(binary.BigEndian.Uint32(entry[8:12]))
		length := int(binary.BigEndian.Uint32(entry[12:16]))
		if offset < 0 || length < 0 || offset > len(data) || length > len(data)-offset {
			return nil, errors.New("TrueType 字体表超出范围")
		}
		var tag [4]byte
		copy(tag[:], entry[:4])
		tables = append(tables, table{tag: tag, data: append([]byte(nil), data[offset:offset+length]...)})
		switch string(tag[:]) {
		case "hhea":
			hhea = index
		case "maxp":
			maxp = index
		case "hmtx":
			hmtx = index
		}
	}
	if hhea < 0 || maxp < 0 || hmtx < 0 || len(tables[hhea].data) < 36 || len(tables[maxp].data) < 6 {
		return data, nil
	}
	numGlyphs := int(binary.BigEndian.Uint16(tables[maxp].data[4:6]))
	numHMetrics := int(binary.BigEndian.Uint16(tables[hhea].data[34:36]))
	if numGlyphs <= 0 || numHMetrics <= 0 || numHMetrics > numGlyphs {
		return data, nil
	}
	required := 4*numHMetrics + 2*(numGlyphs-numHMetrics)
	if len(tables[hmtx].data) < required {
		return nil, errors.New("TrueType hmtx 表长度不足")
	}
	if len(tables[hmtx].data) == required {
		return data, nil
	}
	tables[hmtx].data = tables[hmtx].data[:required]
	var output bytes.Buffer
	output.Write(data[:4])
	var header [8]byte
	binary.BigEndian.PutUint16(header[0:2], uint16(numTables))
	// 保留原有的 search 字段；表数量不变时读取器不要求重新计算这些值。
	copy(header[2:], data[6:12])
	output.Write(header[:])
	directory := make([]byte, numTables*16)
	dataOffset := 12 + len(directory)
	for index := range tables {
		dataOffset = (dataOffset + 3) &^ 3
		entry := directory[index*16 : index*16+16]
		copy(entry[:4], tables[index].tag[:])
		binary.BigEndian.PutUint32(entry[8:12], uint32(dataOffset))
		binary.BigEndian.PutUint32(entry[12:16], uint32(len(tables[index].data)))
		dataOffset += len(tables[index].data)
	}
	output.Write(directory)
	for index := range tables {
		for output.Len()%4 != 0 {
			output.WriteByte(0)
		}
		output.Write(tables[index].data)
	}
	return output.Bytes(), nil
}

func (p *pdfInterpreter) loadCIDWidths(font *pdfFontInfo, object types.Object) {
	widths, err := p.ctx.XRefTable.DereferenceArray(object)
	if err != nil {
		return
	}
	for index := 0; index < len(widths); {
		first, ok := p.dereferencedNumber(widths[index])
		if !ok {
			index++
			continue
		}
		if first < 0 || first > math.MaxUint16 || first != math.Trunc(first) {
			p.report("font.widths", "CID 字宽的起始码位无效")
			return
		}
		index++
		if index >= len(widths) {
			break
		}
		if values, err := p.ctx.XRefTable.DereferenceArray(widths[index]); err == nil {
			index++
			for offset, value := range values {
				if p.control.consumeOperations(1) != nil {
					return
				}
				if int(first)+offset > math.MaxUint16 {
					p.report("font.widths", "CID 字宽超出码位范围")
					return
				}
				if width, ok := p.dereferencedNumber(value); ok {
					font.widths[int(first)+offset] = width
				}
			}
			continue
		}
		second, ok := p.dereferencedNumber(widths[index])
		if !ok || index+1 >= len(widths) {
			break
		}
		if second < first || second > math.MaxUint16 || second != math.Trunc(second) {
			p.report("font.widths", "CID 字宽的结束码位无效")
			return
		}
		width, ok := p.dereferencedNumber(widths[index+1])
		if !ok {
			index++
			continue
		}
		for code := int(first); code <= int(second); code++ {
			if p.control.consumeOperations(1) != nil {
				return
			}
			font.widths[code] = width
		}
		index += 2
	}
}

func (p *pdfInterpreter) dereferencedNumber(object types.Object) (float64, bool) {
	value, err := p.ctx.XRefTable.Dereference(object)
	if err != nil {
		return 0, false
	}
	return numberValue(value)
}
