package font

import (
	"reflect"
	"testing"
)

func TestCmapFormat12ToUnicodePreservesMultipleMappings(t *testing.T) {
	table := &cmapFormat12{
		StartCharCode: []uint32{0x20, 0x10000, 0x20000},
		EndCharCode:   []uint32{0x25, 0x10005, 0x30001},
		StartGlyphID:  []uint32{10, 10, 10},
	}
	for _, tt := range []struct {
		glyph uint16
		want  []rune
	}{
		{10, []rune{0x20, 0x10000, 0x20000, 0x30000}},
		{11, []rune{0x21, 0x10001, 0x20001, 0x30001}},
		{9, []rune{0x2ffff}},
	} {
		if got := table.ToUnicode(tt.glyph); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("glyph %d: 得到 %U，期望 %U", tt.glyph, got, tt.want)
		}
	}
}
