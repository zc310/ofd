package fontrepair

// orderedCmapCharacters 线性读取有效的 Unicode format 4/12 子表。
// 不支持的格式或损坏子表交给原 map 解析路径，保留既有兼容行为。
func orderedCmapCharacters(b []byte) ([]cmapMapping, bool) {
	entries, err := encodings(b)
	if err != nil {
		return nil, false
	}
	return orderedEncodingCharacters(entries)
}

func orderedEncodingCharacters(entries []encoding) ([]cmapMapping, bool) {
	var ordered []cmapMapping
	// 按 cmapCharacters 的既有规则合并：完整 Unicode 优先，同类编码后者覆盖前者。
	// OpenType cmap §Encoding records 建议选择完整 Unicode 子表；此处继续保留
	// 原解析器从其他子表补充缺失映射的兼容行为。
	for _, full := range []bool{false, true} {
		for _, e := range entries {
			if !unicodeEncoding(e) {
				continue
			}
			format := be.Uint16(e.data)
			if format != 4 && format != 12 {
				return nil, false
			}
			if (format == 12) != full {
				continue
			}
			var current []cmapMapping
			var ok bool
			if format == 4 {
				current, ok = orderedCmap4(e.data)
			} else {
				current, ok = orderedCmap12(e.data)
			}
			if !ok {
				return nil, false
			}
			ordered = mergeCmapMappings(ordered, current)
		}
	}
	return ordered, ordered != nil
}

// orderedCmap4 按 OpenType cmap §Format 4 的段顺序生成字符表，不建立 map。
// idRangeOffset 相对当前偏移字段寻址；非零 GID 加 idDelta 后按 uint16 回绕。
func orderedCmap4(body []byte) ([]cmapMapping, bool) {
	if len(body) < 16 || len(body)%2 != 0 {
		return nil, false
	}
	countX2 := int(be.Uint16(body[6:]))
	count := countX2 / 2
	if countX2%2 != 0 || count == 0 || count > (len(body)-16)/8 {
		return nil, false
	}
	arrayStart := 16 + 8*count
	if be.Uint16(body[14+2*count:]) != 0 ||
		be.Uint16(body[14+2*(count-1):]) != 0xffff ||
		be.Uint16(body[16+2*count+2*(count-1):]) != 0xffff {
		return nil, false
	}
	size, previous := 0, -1
	for i := range count {
		first := int(be.Uint16(body[16+2*count+2*i:]))
		last := int(be.Uint16(body[14+2*i:]))
		if first > last || first <= previous {
			return nil, false
		}
		previous = last
		ref := 16 + 6*count + 2*i
		offset := int(be.Uint16(body[ref:]))
		if offset != 0 && (offset%2 != 0 || ref+offset < arrayStart || ref+offset+2*(last-first)+2 > len(body)) {
			return nil, false
		}
		size += last - first + 1
	}
	ordered := make([]cmapMapping, 0, size)
	for i := range count {
		first := int(be.Uint16(body[16+2*count+2*i:]))
		last := int(be.Uint16(body[14+2*i:]))
		delta := be.Uint16(body[16+4*count+2*i:])
		ref := 16 + 6*count + 2*i
		offset := int(be.Uint16(body[ref:]))
		for code := first; code <= last && code < 0xffff; code++ {
			glyph := uint16(code)
			if offset != 0 {
				glyph = be.Uint16(body[ref+offset+2*(code-first):])
				if glyph == 0 {
					continue
				}
			}
			glyph += delta
			if glyph != 0 && (code < 0xd800 || code > 0xdfff) {
				ordered = append(ordered, cmapMapping{code: uint32(code), glyph: glyph})
			}
		}
	}
	return ordered, true
}

// mergeCmapMappings 合并有序字符表，重复码位取后一个子表中的非零映射。
func mergeCmapMappings(base, override []cmapMapping) []cmapMapping {
	if len(base) == 0 {
		return override
	}
	if len(override) == 0 {
		return base
	}
	missing, next := 0, 0
	for _, m := range base {
		for next < len(override) && override[next].code < m.code {
			next++
		}
		if next == len(override) || override[next].code != m.code {
			missing++
		}
	}
	// 修复生成的 format 12 通常已覆盖全部 BMP 映射，可直接复用其字符表。
	if missing == 0 {
		return override
	}
	merged := make([]cmapMapping, 0, len(override)+missing)
	next = 0
	for _, m := range base {
		for next < len(override) && override[next].code < m.code {
			merged = append(merged, override[next])
			next++
		}
		if next < len(override) && override[next].code == m.code {
			merged = append(merged, override[next])
			next++
		} else {
			merged = append(merged, m)
		}
	}
	return append(merged, override[next:]...)
}
