package font

import (
	"encoding/binary"
	"testing"

	"github.com/tdewolff/test"
)

func TestParseOS2ToleratesTrailingBytes(t *testing.T) {
	for _, tc := range []struct {
		version uint16
		length  int
	}{
		{0, 70},
		{1, 88},
		{4, 98},
		{5, 102},
	} {
		b := make([]byte, tc.length)
		binary.BigEndian.PutUint16(b, tc.version)
		face := SFNT{Tables: map[string][]byte{"OS/2": b}}
		if err := face.parseOS2(); err != nil {
			t.Errorf("版本 %d 长度 %d 应接受尾部填充: %v", tc.version, tc.length, err)
		}
	}
	for _, tc := range []struct {
		version uint16
		length  int
	}{
		{1, 85},
		{4, 95},
		{5, 99},
	} {
		b := make([]byte, tc.length)
		binary.BigEndian.PutUint16(b, tc.version)
		face := SFNT{Tables: map[string][]byte{"OS/2": b}}
		if err := face.parseOS2(); err == nil {
			t.Errorf("版本 %d 长度 %d 应拒绝截断表", tc.version, tc.length)
		}
	}
}

func TestHmtxReadsSignedBearingsAndRepeatedAdvance(t *testing.T) {
	face := SFNT{
		Hhea: &hheaTable{NumberOfHMetrics: 2},
		Maxp: &maxpTable{NumGlyphs: 4},
		Tables: map[string][]byte{"hmtx": {
			0x01, 0x02, 0xff, 0xfe, // 字宽 258，左边距 -2
			0xff, 0xff, 0x00, 0x03, // 字宽 65535，后续字形共用
			0x80, 0x00, 0x7f, 0xff, // 后续字形各自的左边距
			0xaa, 0xbb, // 尾部填充
		}},
	}
	if err := face.parseHmtx(); err != nil {
		t.Fatal(err)
	}
	for i, want := range []hmtxLongHorMetric{{258, -2}, {65535, 3}, {65535, -32768}, {65535, 32767}} {
		gid := uint16(i)
		if got := face.Hmtx.Advance(gid); got != want.AdvanceWidth {
			t.Errorf("字形 %d 的字宽 = %d，期望 %d", gid, got, want.AdvanceWidth)
		}
		if got := face.Hmtx.LeftSideBearing(gid); got != want.LeftSideBearing {
			t.Errorf("字形 %d 的左边距 = %d，期望 %d", gid, got, want.LeftSideBearing)
		}
	}
	face.Tables["hmtx"] = face.Tables["hmtx"][:11]
	if err := face.parseHmtx(); err == nil {
		t.Fatal("应拒绝缺少最后一个完整左边距的表")
	}
}

func TestVmtxReadsSignedBearingsAndRepeatedAdvance(t *testing.T) {
	face := SFNT{
		Vhea: &vheaTable{NumberOfVMetrics: 2},
		Maxp: &maxpTable{NumGlyphs: 3},
		Tables: map[string][]byte{"vmtx": {
			0x00, 0x64, 0xff, 0xff,
			0x03, 0xe8, 0x00, 0x10,
			0x80, 0x00,
		}},
	}
	if err := face.parseVmtx(); err != nil {
		t.Fatal(err)
	}
	for i, want := range []struct {
		height  uint16
		bearing int16
	}{{100, -1}, {1000, 16}, {1000, -32768}} {
		gid := uint16(i)
		if got := face.Vmtx.Advance(gid); got != want.height {
			t.Errorf("字形 %d 的步进高度 = %d，期望 %d", gid, got, want.height)
		}
		if got := face.Vmtx.TopSideBearing(gid); got != want.bearing {
			t.Errorf("字形 %d 的顶边距 = %d，期望 %d", gid, got, want.bearing)
		}
	}
	face.Tables["vmtx"] = face.Tables["vmtx"][:9]
	if err := face.parseVmtx(); err == nil {
		t.Fatal("应拒绝截断的竖排度量表")
	}
}

// TestSFNTToleratesHmtxTrailingBytes checks that a font whose hmtx table has
// extra trailing bytes beyond what hhea/maxp require (e.g. numberOfHMetrics is
// short by one entry, as seen in some OFD subset fonts) is not rejected as a
// whole because of the harmless alignment padding.
func TestSFNTToleratesHmtxTrailingBytes(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	numTables := int(binary.BigEndian.Uint16(b[4:6]))
	hmtx := -1
	var insertAt int
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		if string(b[off:off+4]) != "hmtx" {
			continue
		}
		tableOffset := int(binary.BigEndian.Uint32(b[off+8 : off+12]))
		tableLength := int(binary.BigEndian.Uint32(b[off+12 : off+16]))
		insertAt = tableOffset + tableLength
		binary.BigEndian.PutUint32(b[off+12:off+16], uint32(tableLength+2))
		hmtx = off
		break
	}
	if hmtx < 0 {
		t.Fatal("hmtx table not found")
	}

	inserted := append(append(append([]byte{}, b[:insertAt]...), 0, 0), b[insertAt:]...)
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		tableOffset := int(binary.BigEndian.Uint32(inserted[off+8 : off+12]))
		if tableOffset >= insertAt {
			binary.BigEndian.PutUint32(inserted[off+8:off+12], uint32(tableOffset+2))
		}
	}

	sfnt, err := ParseSFNT(inserted, 0)
	test.Error(t, err)
	test.T(t, sfnt.NumGlyphs(), uint16(3528))
}

// TestSFNTToleratesHeadTrailingBytes checks that a font whose head table has
// extra trailing bytes beyond the 54 bytes the specification defines (e.g.
// 56 bytes, as seen in some OFD subset fonts) is not rejected as a whole.
func TestSFNTToleratesHeadTrailingBytes(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	numTables := int(binary.BigEndian.Uint16(b[4:6]))
	head := -1
	var insertAt int
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		if string(b[off:off+4]) != "head" {
			continue
		}
		tableOffset := int(binary.BigEndian.Uint32(b[off+8 : off+12]))
		tableLength := int(binary.BigEndian.Uint32(b[off+12 : off+16]))
		insertAt = tableOffset + tableLength
		binary.BigEndian.PutUint32(b[off+12:off+16], uint32(tableLength+2))
		head = off
		break
	}
	if head < 0 {
		t.Fatal("head table not found")
	}

	inserted := append(append(append([]byte{}, b[:insertAt]...), 0, 0), b[insertAt:]...)
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		tableOffset := int(binary.BigEndian.Uint32(inserted[off+8 : off+12]))
		if tableOffset >= insertAt {
			binary.BigEndian.PutUint32(inserted[off+8:off+12], uint32(tableOffset+2))
		}
	}

	sfnt, err := ParseSFNT(inserted, 0)
	test.Error(t, err)
	test.T(t, sfnt.NumGlyphs(), uint16(3528))
	test.T(t, sfnt.Head.UnitsPerEm, uint16(2048))
}

// insertTableTrailingBytes 在指定表末尾插入 extra 个零字节，并同步修正表长度
// 和后续表的偏移，用于构造带对齐填充的字体。
func insertTableTrailingBytes(t *testing.T, b []byte, tag string, extra int) []byte {
	t.Helper()
	numTables := int(binary.BigEndian.Uint16(b[4:6]))
	tableOffset, tableLength := -1, 0
	for i := range numTables {
		off := 12 + i*16
		if string(b[off:off+4]) != tag {
			continue
		}
		tableOffset = int(binary.BigEndian.Uint32(b[off+8 : off+12]))
		tableLength = int(binary.BigEndian.Uint32(b[off+12 : off+16]))
		binary.BigEndian.PutUint32(b[off+12:off+16], uint32(tableLength+extra))
		break
	}
	if tableOffset < 0 {
		t.Fatalf("%s table not found", tag)
	}

	insertAt := tableOffset + tableLength
	inserted := append(append(append([]byte{}, b[:insertAt]...), make([]byte, extra)...), b[insertAt:]...)
	for i := range numTables {
		off := 12 + i*16
		offset := int(binary.BigEndian.Uint32(inserted[off+8 : off+12]))
		if offset >= insertAt {
			binary.BigEndian.PutUint32(inserted[off+8:off+12], uint32(offset+extra))
		}
	}
	return inserted
}

// TestSFNTToleratesOS2TrailingBytes checks that a font whose OS/2 table has
// extra trailing bytes beyond the version's fixed length is not rejected as a
// whole. Some OFD subset fonts carry 2 bytes of alignment padding, which used
// to make the embedded font unusable and fall back to a system font with
// different advances.
func TestSFNTToleratesOS2TrailingBytes(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	sfnt, err := ParseSFNT(insertTableTrailingBytes(t, b, "OS/2", 2), 0)
	test.Error(t, err)
	test.T(t, sfnt.NumGlyphs(), uint16(3528))
	test.T(t, sfnt.OS2.SCapHeight, int16(1493))
}

// TestSFNTToleratesUnsupportedCmapSubtable checks that a font carrying a legacy
// cmap subtable that cannot be decoded, such as the Macintosh format 2
// high-byte mapping, is not rejected as a whole when it also has a usable
// subtable. Such records are common in OFD subset fonts and the rendering only
// needs the Unicode subtable.
func TestSFNTToleratesUnsupportedCmapSubtable(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	orig, err := ParseSFNT(b, 0)
	test.Error(t, err)
	glyphA := orig.Cmap.Get('A')
	test.T(t, glyphA, uint16(36))
	numSubtables := len(orig.Cmap.Subtables)

	// append a legacy format 2 subtable record, the way OFD subset fonts often
	// carry a Macintosh high-byte mapping next to a usable Unicode subtable
	cmap := orig.Tables["cmap"]
	numRecords := int(binary.BigEndian.Uint16(cmap[2:4]))
	header := 4 + 8*(numRecords+1) // the extra record shifts all subtables
	legacy := make([]byte, 518)
	binary.BigEndian.PutUint16(legacy[0:2], 2)   // format
	binary.BigEndian.PutUint16(legacy[2:4], 518) // length
	binary.BigEndian.PutUint16(legacy[4:6], 0)   // language

	legacyOffset := header + len(cmap) - (4 + 8*numRecords)
	for legacyOffset%4 != 0 {
		legacyOffset++
	}
	newCmap := make([]byte, legacyOffset+len(legacy))
	binary.BigEndian.PutUint16(newCmap[0:2], 0)
	binary.BigEndian.PutUint16(newCmap[2:4], uint16(numRecords+1))
	copy(newCmap[header:legacyOffset], cmap[4+8*numRecords:])
	for i := 0; i < numRecords; i++ {
		off := 4 + i*8
		copy(newCmap[off:off+8], cmap[off:off+8])
		binary.BigEndian.PutUint32(newCmap[off+4:off+8], binary.BigEndian.Uint32(cmap[off+4:off+8])+8)
	}
	off := 4 + numRecords*8
	binary.BigEndian.PutUint16(newCmap[off:off+2], 1)    // platformID: Macintosh
	binary.BigEndian.PutUint16(newCmap[off+2:off+4], 25) // encodingID
	binary.BigEndian.PutUint32(newCmap[off+4:off+8], uint32(legacyOffset))
	copy(newCmap[legacyOffset:], legacy)
	orig.Tables["cmap"] = newCmap

	sfnt, err := ParseSFNT(orig.Write(), 0)
	test.Error(t, err)
	test.T(t, sfnt.NumGlyphs(), orig.NumGlyphs())
	test.T(t, sfnt.Cmap.Get('A'), glyphA)
	test.T(t, len(sfnt.Cmap.Subtables), numSubtables)
	test.T(t, len(sfnt.Cmap.EncodingRecords), numRecords)
}

func TestSFNTDejaVuSerifTTF(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	sfnt, err := ParseSFNT(b, 0)
	test.Error(t, err)

	test.T(t, sfnt.Head.UnitsPerEm, uint16(2048))
	test.T(t, sfnt.Hhea.Ascender, int16(1901))
	test.T(t, sfnt.Hhea.Descender, int16(-483))
	test.T(t, sfnt.OS2.SCapHeight, int16(1493)) // height of H glyph
	test.T(t, sfnt.Head.XMin, int16(-1576))
	test.T(t, sfnt.Head.YMin, int16(-710))
	test.T(t, sfnt.Head.XMax, int16(4312))
	test.T(t, sfnt.Head.YMax, int16(2272))

	id := sfnt.GlyphIndex(' ')
	contour, err := sfnt.Glyf.Contour(id)
	test.Error(t, err)
	test.T(t, contour.GlyphID, id)
	test.T(t, len(contour.XCoordinates), 0)
}

func TestSFNTWrite(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	sfnt, err := ParseSFNT(b, 0)
	test.Error(t, err)

	b2 := sfnt.Write()
	sfnt2, err := ParseSFNT(b2, 0)
	test.Error(t, err)

	test.T(t, sfnt2.GlyphIndex('A'), sfnt.GlyphIndex('A'))
	test.T(t, sfnt2.GlyphIndex('B'), sfnt.GlyphIndex('B'))
	test.T(t, sfnt2.GlyphIndex('C'), sfnt.GlyphIndex('C'))

	//ioutil.WriteFile("out.otf", subset, 0644)
}

func TestSFNTSubset(t *testing.T) {
	b, err := readFontFixture(t, "resources/DejaVuSerif.ttf")
	test.Error(t, err)

	sfnt, err := ParseSFNT(b, 0)
	test.Error(t, err)

	sfntSubset, err := sfnt.Subset([]uint16{0, 3, 6, 36, 37, 38, 55, 131}, SubsetOptions{Tables: KeepAllTables}) // .notdef, space, #, A, B, C, T, Á
	test.Error(t, err)

	test.T(t, sfntSubset.NumGlyphs(), uint16(9)) // Á is a composite glyph containing two simple glyphs: 36 and 3452

	test.T(t, sfntSubset.GlyphIndex('A'), uint16(3))
	test.T(t, sfntSubset.GlyphIndex('B'), uint16(4))
	test.T(t, sfntSubset.GlyphIndex('C'), uint16(5))

	//ioutil.WriteFile("out.otf", subset, 0644)
}
