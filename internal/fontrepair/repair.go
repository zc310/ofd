// Package fontrepair 修复内嵌 SFNT 字体，并将独立 CFF 数据封装为 OTF。
// 二进制格式按 OpenType 1.9.1 和 Adobe 技术文档 5176、5177 实现；
// 规范依据与兼容策略见 README.md。
package fontrepair

import (
	"bytes"
	"fmt"
	"slices"
	"sync"
	"unicode/utf8"
)

// GlyphMapping 将文档中的 Unicode 码位绑定到实际字形 ID。
type GlyphMapping struct {
	Rune  rune
	Glyph uint16
}

// GlyphRune 返回为内嵌字形引用预留的私有码位。
// 该码位仅用于寻址，文档原文另行保留。
func GlyphRune(glyphID uint16) rune { return 0xf0000 + rune(glyphID) }

// ContainsGlyphRune 判断文本是否包含 GlyphRune 生成的内部字形地址。
// 地址覆盖完整 uint16 范围，包括 Unicode 私用区终点之后的 U+FFFFE/U+FFFFF。
func ContainsGlyphRune(value string) bool {
	for _, r := range value {
		if r >= GlyphRune(0) && r <= GlyphRune(0xffff) {
			return true
		}
	}
	return false
}

// Repair 保留已有字体表，补齐缺失的 OS/2、name、post 和字形寻址 cmap 数据。
// 未知格式原样返回；已识别格式的结构损坏时，返回原数据和错误。
// 修复过程不修改输入字节。
func Repair(data []byte) ([]byte, error) {
	if isCFF(data) {
		out, err := wrapCFF(data)
		if err != nil {
			return data, err
		}
		return out, nil
	}
	if !sfntSignature(data) {
		return data, nil
	}
	d, changed, err := repairDirectory(data)
	if err != nil || !changed {
		return data, err
	}
	return d.encode(), nil
}

// 直接保留修复后的表，补字时可一次性编码，无需重新解析中间字体。
func repairDirectory(data []byte) (directory, bool, error) {
	d, err := readDirectory(data)
	if err != nil {
		return directory{}, false, err
	}
	changed := false
	if cff := d.get("CFF "); cff != nil {
		if fixed := repairCFFPrivate(cff); !bytes.Equal(fixed, cff) {
			d.put("CFF ", fixed)
			changed = true
		}
	}
	units := uint16(1000)
	if head := d.get("head"); len(head) >= 20 && be.Uint16(head[18:]) != 0 {
		units = be.Uint16(head[18:])
	}
	for _, tag := range []string{"OS/2", "name", "post"} {
		if d.get(tag) != nil {
			continue
		}
		var body []byte
		switch tag {
		case "OS/2":
			body = os2Table(units)
		case "name":
			body = nameTable()
		case "post":
			body = postTable()
		}
		d.put(tag, body)
		changed = true
	}
	if maxp := d.get("maxp"); len(maxp) >= 6 {
		count := be.Uint16(maxp[4:])
		if count != 0 && !hasGlyphAddress(d.get("cmap")) {
			body, err := withGlyphAddresses(d.get("cmap"), count)
			if err != nil {
				return directory{}, false, fmt.Errorf("repair cmap: %w", err)
			}
			d.put("cmap", body)
			changed = true
		}
	}
	return d, changed, nil
}

// Repairer 缓存只读的字体表和字符映射，供同一字体反复修复时复用。
// WithGlyphs 支持并发调用；调用方须在修复器存活期间保持输入字节不变。
type Repairer struct {
	base       []byte
	font       directory
	characters map[uint32]uint16
	err        error
	// 有效的 format 4/12 Unicode 子表直接读取、合并为有序字符表，其他编码按需排序一次。
	// 字符表属于修复器，不放进全局缓存，随文档一起释放。
	orderedOnce sync.Once
	ordered     []cmapMapping
}

func NewRepairer(data []byte) *Repairer {
	r := &Repairer{base: data}
	if sfntSignature(data) {
		var changed bool
		r.font, changed, r.err = repairDirectory(data)
		if changed {
			r.base = nil
		}
	} else {
		r.base, r.err = Repair(data)
		if r.err != nil || !sfntSignature(r.base) {
			return r
		}
		r.font, r.err = readDirectory(r.base)
	}
	if r.err == nil {
		if ordered, ok := orderedCmapCharacters(r.font.get("cmap")); ok {
			r.ordered = ordered
		} else {
			r.characters = cmapCharacters(r.font.get("cmap"))
		}
	}
	return r
}

// RepairWithGlyphs 修复字体，并应用文档提供的权威 Unicode 到 GID 映射。
// 无效 Unicode 标量和超出 maxp.numGlyphs 范围的 GID 会被忽略。
// 结果与 NewRepairer(data).WithGlyphs 相同。
func RepairWithGlyphs(data []byte, mappings []GlyphMapping) ([]byte, error) {
	return NewRepairer(data).WithGlyphs(mappings)
}

// WithGlyphReferences 应用 OFD 文档中的字形引用，并兼容保留原 CID 的稀疏 CFF 子集。
// 只有发现超出实际 GID 范围、却能由原私有 cmap 定位的引用时，才启用 CID 兼容。
// 此时落在 GID 范围内的引用也按原 CID 地址解释，避免编号碰撞导致错字。
// 所有可解析的 CID（包括超出 GID 范围的引用）先转换为实际 GID，
// 再写入 Unicode 映射，避免内嵌字体有字形却被缺字检测误判。
func (r *Repairer) WithGlyphReferences(mappings []GlyphMapping) ([]byte, error) {
	if r == nil || r.err != nil || len(r.font.get("CFF ")) == 0 {
		return r.WithGlyphs(mappings)
	}
	maxp := r.font.get("maxp")
	if len(maxp) < 6 {
		return r.WithGlyphs(mappings)
	}
	count := be.Uint16(maxp[4:])
	sparseCID := false
	for _, m := range mappings {
		if m.Glyph >= count && r.characterGlyph(uint32(GlyphRune(m.Glyph))) != 0 {
			sparseCID = true
			break
		}
	}
	if !sparseCID {
		return r.WithGlyphs(mappings)
	}
	resolved := slices.Clone(mappings)
	for i, m := range resolved {
		if m.Glyph > 0 {
			if glyph := r.characterGlyph(uint32(GlyphRune(m.Glyph))); glyph != 0 {
				resolved[i].Glyph = glyph
			}
		}
	}
	return r.WithGlyphs(resolved)
}

// 未补字时也返回独立的字节切片，避免调用方修改共享表。
func (r *Repairer) baseBytes() []byte {
	if r.base == nil && r.font.tables != nil {
		return r.font.encode()
	}
	return slices.Clone(r.base)
}

func (r *Repairer) WithGlyphs(mappings []GlyphMapping) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("nil font repairer")
	}
	if r.err != nil {
		return r.base, r.err
	}
	if r.characters == nil && r.ordered == nil || len(mappings) == 0 {
		return r.baseBytes(), nil
	}
	requested := make(map[uint32]uint16, len(mappings))
	var glyphCount uint16
	if maxp := r.font.get("maxp"); len(maxp) >= 6 {
		glyphCount = be.Uint16(maxp[4:])
	}
	for _, m := range mappings {
		if m.Rune > 0 && utf8.ValidRune(m.Rune) && m.Glyph != 0 && m.Glyph < glyphCount {
			requested[uint32(m.Rune)] = m.Glyph
		}
	}
	if len(requested) == 0 {
		return r.baseBytes(), nil
	}
	// 先移除显式指定字形的旧别名，再统一应用全部请求映射，
	// 避免 map 遍历顺序影响结果。
	byGlyph := make(map[uint16]struct{}, len(requested))
	for _, glyph := range requested {
		byGlyph[glyph] = struct{}{}
	}
	d := r.font
	d.tables = slices.Clone(d.tables)
	entries, err := encodings(d.get("cmap"))
	if err != nil {
		return r.baseBytes(), err
	}
	// 保留异体选择符子表。其他编码可能让字体消费者在回退查询时命中旧别名，
	// 因此将权威映射统一写入一个 Unicode 子表。
	entries = slices.DeleteFunc(entries, func(e encoding) bool { return be.Uint16(e.data) != 14 })
	d.put("cmap", encodeCharacterGroups(entries, r.overlayCharacterGroups(requested, byGlyph)))
	return d.encode(), nil
}
