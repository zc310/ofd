package canvasfont

import (
	"encoding/binary"
	"errors"
	"io"
	"runtime"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/font"
	"github.com/zc310/ofd/pkg/spec"
)

// PDFReferenceFont 仅用于不嵌入外部字体的原生 PDF 文字。度量视图不进入
// Fonts 表，其他对象需要轮廓、指定字形或其他样式时仍加载完整字体。
func (p *Fonts) PDFReferenceFont(object spec.TextObject) drawing.FontFamily {
	if p.Document == nil || !systemFontLookupUsable() || runtime.GOOS == "android" ||
		len(object.CGTransform) != 0 || object.Italic || object.Weight != 0 && object.Weight != 400 ||
		object.ReadDirection != 0 || object.CharDirection != 0 || len(object.TextCode) == 0 {
		return nil
	}
	id := object.Font
	p.mu.Lock()
	if p.isClosed() || p.Fonts[id] != nil || len(p.fallbackFaces) != 0 || len(p.glyphMappings[id]) != 0 {
		p.mu.Unlock()
		return nil
	}
	family := p.pdfMetrics[id]
	p.mu.Unlock()
	for _, code := range object.TextCode {
		if !pdfMetricText(code.Value) {
			return nil
		}
	}
	if family == nil {
		ft := p.GetFont(spec.StID(id))
		if ft == nil || ft.FontFile != "" || ft.Bold || ft.Italic || ft.FontName == "" {
			return nil
		}
		family = p.loadPDFSystemFont(ft, "")
		if family == nil {
			return nil
		}
		p.mu.Lock()
		// 交替绘制模板与正文时复用本次文档的字体，避免每页重复查询文件。
		// 超过上限仍可命中按文件身份校验的共享缓存。
		if !p.isClosed() && len(p.pdfMetrics) < 16 {
			if p.pdfMetrics == nil {
				p.pdfMetrics = make(map[spec.StRefID]*canvas.FontFamily)
			}
			p.pdfMetrics[id] = family
		}
		p.mu.Unlock()
	}
	if !p.familyCoversText(family, object, drawing.FontRegular) {
		return nil
	}
	return family
}

// 普通横排的数字、金额与中西文标点同样只需要字体度量。组合符号、
// 双向文字和控制字符仍交给完整字体，避免丢失整形所需的轮廓信息。
func pdfMetricText(value string) bool {
	for _, r := range value {
		switch {
		case ' ' <= r && r <= '~', r == '¥', 0x4e00 <= r && r <= 0x9fff:
		case 0x3000 <= r && r <= 0x3002, 0xff01 <= r && r <= 0xff5e, r == '￥':
		default:
			return false
		}
	}
	return value != ""
}

var errPDFMetrics = errors.New("需要完整字体")

// metricDirectory 按 OpenType 1.9.1 TTC Header / Table Directory 读取指定字体面。
// 集合中共享表可位于所选目录之前，表偏移始终相对于文件起点。
func metricDirectory(src io.ReaderAt, size int64, index int) ([]byte, error) {
	var head [12]byte
	be := binary.BigEndian
	if _, err := src.ReadAt(head[:], 0); err != nil {
		return nil, err
	}
	var offset int64
	headerEnd := int64(12)
	if string(head[:4]) == "ttcf" {
		version, count := be.Uint32(head[4:]), int64(be.Uint32(head[8:]))
		if version != 0x10000 && version != 0x20000 || 12+4*count > size || index < 0 || int64(index) >= count {
			return nil, errPDFMetrics
		}
		headerEnd += 4 * count
		if version == 0x20000 {
			headerEnd += 12
		}
		if _, err := src.ReadAt(head[:4], 12+4*int64(index)); err != nil {
			return nil, err
		}
		offset = int64(be.Uint32(head[:4]))
		if offset < headerEnd || offset+12 > size {
			return nil, errPDFMetrics
		}
		if _, err := src.ReadAt(head[:], offset); err != nil {
			return nil, err
		}
	} else if index != 0 {
		return nil, errPDFMetrics
	}
	n := int(be.Uint16(head[4:]))
	if be.Uint32(head[:]) != 0x10000 || n == 0 || n > 128 || offset+12+int64(n)*16 > size {
		return nil, errPDFMetrics
	}
	dir := make([]byte, n*16)
	if _, err := src.ReadAt(dir, offset+12); err != nil {
		return nil, err
	}
	for i := 0; i < len(dir); i += 16 {
		start := int64(be.Uint32(dir[i+8:]))
		end := start + int64(be.Uint32(dir[i+12:]))
		if start < headerEnd || start >= size || end > size || start < offset+12+int64(len(dir)) && end > offset {
			return nil, errPDFMetrics
		}
	}
	return dir, nil
}

// loadPDFTables 保留 TrueType 原始 GID、cmap 和 hmtx，只有印章需要
// 补入选中字形的轮廓；此视图不能用于嵌入。
func loadPDFTables(family *canvas.FontFamily, src io.ReaderAt, size int64, index int, sealText string) error {
	dir, err := metricDirectory(src, size, index)
	if err != nil {
		return err
	}
	be := binary.BigEndian
	tables := make(map[string][]byte, len(dir)/16)
	var glyfOffset, glyfSize int64
	remaining := int64(1 << 20)
	for ; len(dir) > 0; dir = dir[16:] {
		tag := string(dir[:4])
		offset, length := int64(be.Uint32(dir[8:])), int64(be.Uint32(dir[12:]))
		if _, exists := tables[tag]; exists {
			return errPDFMetrics
		}
		switch tag {
		case "GPOS", "kerx", "fvar", "CFF ", "CFF2", "COLR", "sbix", "CBLC":
			return errPDFMetrics
		case "EBDT", "EBLC":
			continue
		case "glyf":
			glyfOffset, glyfSize = offset, length
			tables[tag] = nil
			continue
		}
		remaining -= length
		if remaining < 0 {
			return errPDFMetrics
		}
		tables[tag] = make([]byte, length)
		if _, err := src.ReadAt(tables[tag], offset); err != nil {
			return err
		}
	}
	loca := tables["loca"]
	if glyfSize == 0 || len(tables["head"]) < 54 || len(tables["maxp"]) < 6 {
		return errPDFMetrics
	}
	format := be.Uint16(tables["head"][50:])
	count := int(be.Uint16(tables["maxp"][4:]))
	if format > 1 || len(loca) != (count+1)*(2<<format) {
		return errPDFMetrics
	}
	glyphOffset := func(i int) int64 {
		if format == 0 {
			return int64(be.Uint16(loca[2*i:])) * 2
		}
		return int64(be.Uint32(loca[4*i:]))
	}
	if glyphOffset(count) > glyfSize {
		return errPDFMetrics
	}
	tables["loca"] = make([]byte, len(loca))
	data := (&font.SFNT{IsTrueType: true, Tables: tables}).Write()
	if sealText != "" {
		if !sealShapingSupported(tables) {
			return errPDFMetrics
		}
		probe, err := font.ParseSFNT(data, 0)
		if err != nil {
			return err
		}
		selectUnicodeCmap(&canvas.Font{SFNT: probe})
		if err := collectSealOutlines(probe, sealText, io.NewSectionReader(src, glyfOffset, glyfSize), glyphOffset); err != nil {
			return err
		}
		data = probe.Write()
	}
	if err := family.LoadFont(data, 0, canvas.FontRegular); err != nil {
		return err
	}
	f := family.Face(1, canvas.FontRegular).Font
	// OS/2 v0、v1 未记录 xHeight 和 CapHeight。与 estimateOS2 一致，
	// 在切换 Unicode cmap 前按原映射读取 x、H 的 glyf 头部 yMax。
	if f.OS2 != nil && f.OS2.Version <= 1 {
		for r, height := range map[rune]*int16{'x': &f.OS2.SxHeight, 'H': &f.OS2.SCapHeight} {
			id := int(f.GlyphIndex(r))
			if id >= count {
				return errPDFMetrics
			}
			start, end := glyphOffset(id), glyphOffset(id+1)
			if start == end {
				continue
			}
			var header [10]byte
			if end-start < 10 || end > glyfSize {
				return errPDFMetrics
			}
			if _, err := src.ReadAt(header[:], glyfOffset+start); err != nil {
				return err
			}
			*height = int16(be.Uint16(header[8:]))
		}
	}
	return finishExternalFont(family, drawing.FontRegular)
}
