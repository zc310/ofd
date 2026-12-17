package fontrepair

import (
	"cmp"
	"slices"
)

type cmapMapping struct {
	code  uint32
	glyph uint16
}

func sortedMappings(characters map[uint32]uint16) []cmapMapping {
	ordered := make([]cmapMapping, 0, len(characters))
	for code, glyph := range characters {
		if glyph != 0 {
			ordered = append(ordered, cmapMapping{code: code, glyph: glyph})
		}
	}
	slices.SortFunc(ordered, func(a, b cmapMapping) int { return cmp.Compare(a.code, b.code) })
	return ordered
}

// orderedCmap12 按 OpenType cmap §Format 12 的有序、不重叠段读取字符表。
func orderedCmap12(body []byte) ([]cmapMapping, bool) {
	if len(body) < 16 {
		return nil, false
	}
	n := be.Uint32(body[12:])
	if uint64(n) > uint64((len(body)-16)/12) {
		return nil, false
	}
	size := 0
	var previous uint32
	for i := range n {
		record := body[16+12*i:]
		first, last, glyph := be.Uint32(record), be.Uint32(record[4:]), be.Uint32(record[8:])
		if first > last || last > 0x10ffff || i > 0 && first <= previous {
			return nil, false
		}
		previous = last
		if glyph <= 65535 {
			size += int(min(last-first+1, 65536-glyph))
		}
	}
	ordered := make([]cmapMapping, 0, size)
	for i := range n {
		record := body[16+12*i:]
		first, last, glyph := be.Uint32(record), be.Uint32(record[4:]), be.Uint32(record[8:])
		if glyph > 65535 {
			continue
		}
		last = min(last, first+65535-glyph)
		for code := first; code <= last; code++ {
			g := glyph + code - first
			if g != 0 && (code < 0xd800 || code > 0xdfff) {
				ordered = append(ordered, cmapMapping{code: code, glyph: uint16(g)})
			}
		}
	}
	return ordered, true
}

func (r *Repairer) characterGlyph(code uint32) uint16 {
	if r.characters != nil {
		return r.characters[code]
	}
	index, found := slices.BinarySearchFunc(r.ordered, code, func(m cmapMapping, code uint32) int {
		return cmp.Compare(m.code, code)
	})
	if found {
		return r.ordered[index].glyph
	}
	return 0
}

// overlayCharacterGroups 只排序本次新增/覆盖的映射，再与只读基础字符表线性合并。
// 保持显式映射优先、删除旧 Unicode 别名及保留已有 CID 地址的既有规则；
// 不在每次逐页补字时复制并重新排序整份 CJK cmap。
func (r *Repairer) overlayCharacterGroups(requested map[uint32]uint16, replaced map[uint16]struct{}) []cmapGroup {
	r.orderedOnce.Do(func() {
		if r.ordered == nil {
			r.ordered = sortedMappings(r.characters)
		}
	})
	// GID 是 uint16；位图避免合并大型字符表时对每个字形做 map 查询。
	var replacedBits [1024]uint64
	for glyph := range replaced {
		replacedBits[glyph/64] |= uint64(1) << (glyph % 64)
		address := uint32(GlyphRune(glyph))
		if r.characterGlyph(address) != 0 {
			continue
		}
		if _, explicit := requested[address]; !explicit {
			requested[address] = glyph
		}
	}
	changes := sortedMappings(requested)
	groups := make([]cmapGroup, 0, len(changes))
	next := 0
	for _, base := range r.ordered {
		for next < len(changes) && changes[next].code < base.code {
			change := changes[next]
			groups = appendCharacterGroup(groups, change.code, change.glyph)
			next++
		}
		if next < len(changes) && changes[next].code == base.code {
			groups = appendCharacterGroup(groups, base.code, changes[next].glyph)
			next++
			continue
		}
		if base.code < 0xf0000 {
			if replacedBits[base.glyph/64]&(uint64(1)<<(base.glyph%64)) != 0 {
				continue
			}
		}
		groups = appendCharacterGroup(groups, base.code, base.glyph)
	}
	for _, change := range changes[next:] {
		groups = appendCharacterGroup(groups, change.code, change.glyph)
	}
	return groups
}
