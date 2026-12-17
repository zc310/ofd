package fontrepair

import (
	"bytes"
	"math/bits"
	"slices"
	"testing"
)

type format4Segment struct {
	first, last, delta uint16
	glyphs             []uint16
}

// 构造符合 OpenType cmap §Format 4 的段表，包括必需的末尾哨兵段。
func testFormat4(segments ...format4Segment) []byte {
	segments = append(slices.Clone(segments), format4Segment{first: 0xffff, last: 0xffff, delta: 1})
	count := len(segments)
	body := make([]byte, 16+8*count)
	be.PutUint16(body, 4)
	be.PutUint16(body[6:], uint16(2*count))
	selector := bits.Len(uint(count)) - 1
	search := 2 << selector
	be.PutUint16(body[8:], uint16(search))
	be.PutUint16(body[10:], uint16(selector))
	be.PutUint16(body[12:], uint16(2*count-search))
	for i, segment := range segments {
		be.PutUint16(body[14+2*i:], segment.last)
		be.PutUint16(body[16+2*count+2*i:], segment.first)
		be.PutUint16(body[16+4*count+2*i:], segment.delta)
		if segment.glyphs != nil {
			ref := 16 + 6*count + 2*i
			be.PutUint16(body[ref:], uint16(len(body)-ref))
			for _, glyph := range segment.glyphs {
				body = be.AppendUint16(body, glyph)
			}
		}
	}
	be.PutUint16(body[2:], uint16(len(body)))
	return body
}

func testCmapEncodings(entries ...encoding) []byte {
	position := 4 + 8*len(entries)
	size := position
	for _, entry := range entries {
		size += len(entry.data)
	}
	out := make([]byte, size)
	be.PutUint16(out[2:], uint16(len(entries)))
	for i, entry := range entries {
		record := out[4+8*i:]
		be.PutUint16(record, entry.platform)
		be.PutUint16(record[2:], entry.id)
		be.PutUint32(record[4:], uint32(position))
		copy(out[position:], entry.data)
		position += len(entry.data)
	}
	return out
}

func TestOrderedFormat4PreservesDeltaWrapZeroGlyphsAndUnicodeBoundaries(t *testing.T) {
	for _, body := range [][]byte{
		testFormat4(),
		testFormat4(format4Segment{first: 0, last: 2, delta: 0xffff}),
		testFormat4(format4Segment{first: 'A', last: 'D', delta: 0xffff, glyphs: []uint16{2, 0, 1, 0xffff}}),
		testFormat4(format4Segment{first: 0xd7fe, last: 0xe001}, format4Segment{first: 0xfffd, last: 0xfffe}),
	} {
		input := testCmapEncodings(encoding{platform: 3, id: 1, data: body})
		before := bytes.Clone(input)
		got, ok := orderedCmapCharacters(input)
		want := sortedMappings(cmapCharacters(input))
		if !ok || !slices.Equal(got, want) {
			t.Fatalf("format 4 的有序读取改变了模加、零字形或 Unicode 过滤：%v / %v", got, want)
		}
		if !bytes.Equal(input, before) {
			t.Fatal("有序读取修改了输入")
		}
		actual, err := withGlyphAddresses(input, 20)
		expected, expectedErr := referenceGlyphAddresses(input, 20)
		if err != nil || expectedErr != nil || !bytes.Equal(actual, expected) {
			t.Fatalf("format 4 补入字形地址后字节不同：%v / %v", err, expectedErr)
		}
	}
}

func TestOrderedCmapMergeKeepsEncodingPriorityAndMissingGlyphFallback(t *testing.T) {
	bmp := testFormat4(format4Segment{first: 'A', last: 'D', glyphs: []uint16{1, 2, 3, 4}})
	other := testFormat4(format4Segment{first: 'B', last: 'C', glyphs: []uint16{0, 8}})
	full, err := encodings(encodeCharacterGroups(nil, []cmapGroup{{'A', 'B', 0}, {'D', 'D', 9}, {0x10000, 0x10001, 20}}))
	if err != nil {
		t.Fatal(err)
	}
	// 覆盖低/高编码优先级、同类记录顺序、相同子表，以及空表与部分缺字。
	for _, entries := range [][]encoding{
		{{3, 1, bmp}, {0, 3, other}},
		{{0, 3, other}, {3, 1, bmp}},
		{full[0], {3, 1, bmp}},
		{{3, 1, bmp}, full[0]},
		{{0, 3, bmp}, {3, 1, bmp}, full[0]},
		{{3, 1, testFormat4()}, full[0]},
	} {
		input := testCmapEncodings(entries...)
		got, ok := orderedCmapCharacters(input)
		if !ok || !slices.Equal(got, sortedMappings(cmapCharacters(input))) {
			t.Fatal("多个有序子表的合并改变了编码优先级或用零 GID 覆盖了已有映射")
		}
	}
}

func TestOrderedFormat4MalformedSegmentsKeepLegacyFallback(t *testing.T) {
	valid := testFormat4(format4Segment{first: 'A', last: 'B', glyphs: []uint16{2, 3}})
	for _, mutate := range []func([]byte){
		func(b []byte) { be.PutUint16(b[6:], 3) },       // 段数不是偶数。
		func(b []byte) { be.PutUint16(b[18:], 1) },      // reservedPad 非零。
		func(b []byte) { be.PutUint16(b[16:], 0xfffe) }, // 缺少末尾哨兵。
		func(b []byte) { be.PutUint16(b[22:], 'A') },    // 哨兵段与首段重叠。
		func(b []byte) { be.PutUint16(b[20:], 'Z') },    // 首段起点大于终点。
		func(b []byte) { be.PutUint16(b[28:], 1) },      // 未对齐的 glyphIdArray 偏移。
		func(b []byte) { be.PutUint16(b[28:], 2) },      // 偏移指向 idRangeOffset 数组。
		func(b []byte) { be.PutUint16(b[28:], 0xfffe) }, // 数组越界。
		func(b []byte) { be.PutUint16(b[14:], 0xfffe) }, // 字形数组未覆盖整个码位段。
	} {
		body := bytes.Clone(valid)
		mutate(body)
		input := testCmapEncodings(encoding{platform: 3, id: 1, data: body})
		if _, ok := orderedCmapCharacters(input); ok {
			t.Fatal("损坏的 format 4 不应进入有序快路径")
		}
		got, err := withGlyphAddresses(input, 20)
		want, wantErr := referenceGlyphAddresses(input, 20)
		if err != nil || wantErr != nil || !bytes.Equal(got, want) {
			t.Fatalf("损坏子表未保留原解析器的前缀映射及容错行为：%v / %v", err, wantErr)
		}
	}
}

func TestEncodeCharacterGroupsWritesSortedDirectoryAndSingleFormat12(t *testing.T) {
	oldFull := make([]byte, 16)
	be.PutUint16(oldFull, 12)
	be.PutUint32(oldFull[4:], uint32(len(oldFull)))
	variation := make([]byte, 10)
	be.PutUint16(variation, 14)
	be.PutUint32(variation[2:], uint32(len(variation)))
	bmp := testFormat4(format4Segment{first: 'A', last: 'B', glyphs: []uint16{1, 2}})
	entries := []encoding{
		{platform: 3, id: 10, data: oldFull},
		{platform: 0, id: 5, data: variation},
		{platform: 3, id: 1, data: bmp},
	}
	groups := []cmapGroup{{'A', 'C', 7}, {0x10000, 0x10001, 9}}
	out := encodeCharacterGroups(entries, groups)
	parsed, err := encodings(out)
	if err != nil {
		t.Fatal(err)
	}
	// 旧 [3/10] 子表应被替换，其他编码按平台/编号稳定排序后原样保留。
	if len(parsed) != 3 || parsed[0].platform != 0 || parsed[0].id != 5 ||
		parsed[1].platform != 3 || parsed[1].id != 1 || parsed[2].platform != 3 || parsed[2].id != 10 {
		t.Fatalf("编码记录排序或替换不正确：%+v", parsed)
	}
	if !bytes.Equal(parsed[0].data, variation) || !bytes.Equal(parsed[1].data, bmp) {
		t.Fatal("保留的 cmap 子表字节改变")
	}
	if bytes.Equal(parsed[2].data, oldFull) {
		t.Fatal("旧的 [3/10] 子表未被替换")
	}
	got, ok := orderedCmap12(parsed[2].data)
	want := []cmapMapping{{'A', 7}, {'B', 8}, {'C', 9}, {0x10000, 9}, {0x10001, 10}}
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("新 format 12 字符映射不正确：%v", got)
	}
	// 直接写入输出区后，各子表应紧邻且偏移与长度一致。
	position := 4 + 8*len(parsed)
	for i, entry := range parsed {
		offset := int(be.Uint32(out[4+8*i+4:]))
		if offset != position || !bytes.Equal(out[offset:offset+len(entry.data)], entry.data) {
			t.Fatalf("第 %d 个编码记录偏移不连续：%d != %d", i, offset, position)
		}
		position += len(entry.data)
	}
	if position != len(out) {
		t.Fatalf("编码数据区末尾有多余字节：%d != %d", position, len(out))
	}
}

func TestAnoOrderedCmapRepairMatchesLegacyBytes(t *testing.T) {
	for name, data := range ofdFontSources(t, "ano") {
		t.Run(name, func(t *testing.T) {
			directory, err := readDirectory(data)
			if err != nil {
				t.Fatal(err)
			}
			count := be.Uint16(directory.get("maxp")[4:])
			gotCmap, err := withGlyphAddresses(directory.get("cmap"), count)
			wantCmap, wantErr := referenceGlyphAddresses(directory.get("cmap"), count)
			if err != nil || wantErr != nil || !bytes.Equal(gotCmap, wantCmap) {
				t.Fatalf("真实字体的补字地址改变了输出字节：%v / %v", err, wantErr)
			}
			repairer := NewRepairer(data)
			if repairer.err != nil {
				t.Fatal(repairer.err)
			}
			// 对照先输出完整修复字体、再读回目录并补字的两阶段流程。
			base, err := Repair(data)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := readDirectory(base)
			if err != nil {
				t.Fatal(err)
			}
			reference := &Repairer{
				base: base, font: parsed,
				characters: cmapCharacters(parsed.get("cmap")),
			}
			for _, mappings := range [][]GlyphMapping{
				nil, {{'文', 1}, {'字', 2}}, {{GlyphRune(1), 2}, {'中', count - 1}, {'A', 20}},
			} {
				got, err := repairer.WithGlyphReferences(mappings)
				want, wantErr := reference.WithGlyphReferences(mappings)
				if err != nil || wantErr != nil || !bytes.Equal(got, want) {
					t.Fatalf("有序 cmap 改变了真实字体的映射修复：%v / %v", err, wantErr)
				}
			}
			if name == "Doc_0/Res/font_84_84.cff" && (repairer.characters != nil || len(repairer.ordered) < 50000) {
				t.Fatal("format 4 与修复后 format 12 共存时仍在展开 map")
			}
		})
	}
}

func FuzzOrderedCmapMatchesLegacyMappings(f *testing.F) {
	bmp := testFormat4(
		format4Segment{first: 'A', last: 'D', delta: 0xffff, glyphs: []uint16{2, 0, 1, 20}},
	)
	f.Add(testCmapEncodings(encoding{platform: 3, id: 1, data: bmp}))
	f.Add(encodeCharacterGroups(nil, []cmapGroup{{'A', 'C', 1}}))
	f.Add(encodeCharacterGroups([]encoding{{3, 1, bmp}}, []cmapGroup{{'C', 'E', 7}}))
	f.Fuzz(func(t *testing.T, input []byte) {
		if len(input) > 4096 {
			t.Skip()
		}
		if got, ok := orderedCmapCharacters(input); ok && !slices.Equal(got, sortedMappings(cmapCharacters(input))) {
			t.Fatal("有序读取与原字符映射不一致")
		}
	})
}

func BenchmarkAnoCmapCharacterLoading(b *testing.B) {
	data := ofdFontSources(b, "ano")["Doc_0/Res/font_84_84.cff"]
	directory, err := readDirectory(data)
	if err != nil {
		b.Fatal(err)
	}
	original := directory.get("cmap")
	repaired, err := withGlyphAddresses(original, be.Uint16(directory.get("maxp")[4:]))
	if err != nil {
		b.Fatal(err)
	}
	for _, input := range []struct {
		name string
		data []byte
	}{{"format4", original}, {"format4_and_12", repaired}} {
		for _, legacy := range []bool{true, false} {
			method := "ordered"
			if legacy {
				method = "map_sort"
			}
			b.Run(input.name+"/"+method, func(b *testing.B) {
				b.ReportAllocs()
				for range b.N {
					if legacy {
						_ = sortedMappings(cmapCharacters(input.data))
					} else if _, ok := orderedCmapCharacters(input.data); !ok {
						b.Fatal("有效的真实字体未走有序读取")
					}
				}
			})
		}
	}
}
