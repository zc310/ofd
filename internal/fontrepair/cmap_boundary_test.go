package fontrepair

import (
	"bytes"
	"maps"
	"slices"
	"testing"
)

// 构造 format 12 子表，供混合编码测试独立指定原始段。
func testFormat12(groups ...cmapGroup) []byte {
	body := make([]byte, 16+12*len(groups))
	be.PutUint16(body, 12)
	be.PutUint32(body[4:], uint32(len(body)))
	be.PutUint32(body[12:], uint32(len(groups)))
	for i, group := range groups {
		record := body[16+12*i:]
		be.PutUint32(record, group.first)
		be.PutUint32(record[4:], group.last)
		be.PutUint32(record[8:], group.glyph)
	}
	return body
}

func TestMixedFormat4And12OverlappingGroupsKeepEncodingPriority(t *testing.T) {
	bmp := testFormat4(format4Segment{first: 'A', last: 'M', delta: 35})
	bmpOverride := testFormat4(
		format4Segment{first: 'C', last: 'F', glyphs: []uint16{0, 5, 6, 0}},
		format4Segment{first: 'K', last: 'M', glyphs: []uint16{6, 0, 9}},
	)
	full := testFormat12(cmapGroup{'B', 'D', 200}, cmapGroup{'F', 'H', 300}, cmapGroup{0x10000, 0x10002, 10})
	fullOverride := testFormat12(cmapGroup{'C', 'G', 400}, cmapGroup{'I', 'I', 0}, cmapGroup{0x10001, 0x10002, 20})
	// 完整 Unicode 子表在 BMP 子表之前时仍优先，同格式的后一个子表覆盖前一个。
	input := testCmapEncodings(
		encoding{0, 4, full}, encoding{3, 1, bmp},
		encoding{0, 3, bmpOverride}, encoding{3, 10, fullOverride},
	)
	want := map[uint32]uint16{
		'A': 100, 'B': 200, 'C': 400, 'D': 401, 'E': 402, 'F': 403, 'G': 404,
		'H': 302, 'I': 108, 'J': 109, 'K': 6, 'L': 111, 'M': 9,
		0x10000: 10, 0x10001: 20, 0x10002: 21,
	}
	ordered, ok := orderedCmapCharacters(input)
	if !ok || !slices.Equal(ordered, sortedMappings(want)) {
		t.Fatalf("混合编码映射不正确：%v", ordered)
	}
	if got := cmapCharacters(input); !maps.Equal(got, want) {
		t.Fatalf("原解析器的混合编码映射不正确：%v", got)
	}
	got, err := withGlyphAddresses(input, 6)
	expected, expectedErr := referenceGlyphAddresses(input, 6)
	if err != nil || expectedErr != nil || !bytes.Equal(got, expected) {
		t.Fatalf("混合编码补入字形地址后字节不同：%v / %v", err, expectedErr)
	}
}

func TestGlyphAddressReplacementSplitsAndRejoinsExistingGroups(t *testing.T) {
	for _, tc := range []struct {
		name   string
		input  cmapGroup
		groups []cmapGroup
	}{
		{
			name:   "保留跨私有区字符段的两端",
			input:  cmapGroup{0xeffff, 0xf0008, 100},
			groups: []cmapGroup{{0xeffff, 0xf0000, 100}, {0xf0001, 0xf0005, 1}, {0xf0006, 0xf0008, 107}},
		},
		{
			name:   "覆盖后的连续字符段重新合并",
			input:  cmapGroup{0xf0001, 0xf0008, 1},
			groups: []cmapGroup{{0xf0001, 0xf0008, 1}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := testCmapEncodings(encoding{3, 10, testFormat12(tc.input)})
			got, err := withGlyphAddresses(input, 6)
			expected, expectedErr := referenceGlyphAddresses(input, 6)
			if err != nil || expectedErr != nil || !bytes.Equal(got, expected) {
				t.Fatalf("补入字形地址后字节不同：%v / %v", err, expectedErr)
			}
			entries, err := encodings(got)
			if err != nil || len(entries) != 1 {
				t.Fatalf("读取补字结果失败：%v", err)
			}
			if !bytes.Equal(entries[0].data, testFormat12(tc.groups...)) {
				t.Fatalf("补字后的字符段不正确，期望 %v", tc.groups)
			}
		})
	}
}

func TestCmapOverlayCrossesPrivateBoundaryAndKeepsExplicitMappings(t *testing.T) {
	const first, last = 0xefff9, 0xf0006
	base := make(map[uint32]uint16)
	for code := uint32(first); code <= last; code++ {
		base[code] = uint16(20 + code - first)
	}
	requested := map[uint32]uint16{
		'A': 20, 'B': 23, 'C': 26, 'D': 27,
		0xefffb: 40, 0xf0002: 24, 0xf0007: 21,
	}
	repairer := &Repairer{ordered: sortedMappings(base)}
	groups := repairer.overlayCharacterGroups(maps.Clone(requested), replacedGlyphs(requested))
	got := encodeCharacterGroups(nil, groups)
	want := referenceReplaceCharacters(nil, referenceOverlay(base, requested))
	if !bytes.Equal(got, want) {
		t.Fatal("跨私有区补字与原映射覆盖规则不同")
	}
	mappings := cmapCharacters(got)
	for code, glyph := range map[uint32]uint16{
		0xefff9: 0, 0xefffa: 0, 0xefffb: 40, 0xefffc: 0, 0xefffd: 0,
		0xefffe: 25, 0xeffff: 0, 0xf0000: 27, 0xf0001: 28,
		0xf0002: 24, 0xf0003: 30, 0xf0006: 33, 0xf0007: 21,
	} {
		if mappings[code] != glyph {
			t.Errorf("%U 映射 = %d，期望 %d", code, mappings[code], glyph)
		}
	}
}
