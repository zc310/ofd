package font

import (
	"reflect"
	"testing"
)

func TestCmapFormat12GetHonorsRangeBoundariesAndGaps(t *testing.T) {
	table := &cmapFormat12{
		StartCharCode: []uint32{0x20, 0x41, 0x10000},
		EndCharCode:   []uint32{0x22, 0x41, 0x10002},
		StartGlyphID:  []uint32{0, 7, 42},
	}
	for r, want := range map[rune]uint16{0x20: 0, 0x21: 1, 0x22: 2, 0x41: 7, 0x10000: 42, 0x10002: 44} {
		if got, ok := table.Get(r); !ok || got != want {
			t.Errorf("%U 得到 (%d, %t)，期望字形 %d", r, got, ok, want)
		}
	}
	for _, r := range []rune{-1, 0x1f, 0x23, 0x40, 0x42, 0xffff, 0x10003} {
		if _, ok := table.Get(r); ok {
			t.Errorf("%U 不应命中", r)
		}
	}
}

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
