package font

import "testing"

func TestCmapFormat4GetHandlesDeltaAndGlyphArray(t *testing.T) {
	table := &cmapFormat4{
		StartCode:     []uint16{0x20, 0x41, 0xffff},
		EndCode:       []uint16{0x22, 0x43, 0xffff},
		IdDelta:       []int16{-31, 0, 1},
		IdRangeOffset: []uint16{0, 4, 0},
		GlyphIdArray:  []uint16{7, 9, 8},
	}
	for r, want := range map[rune]uint16{0x20: 1, 0x22: 3, 0x41: 7, 0x42: 9, 0x43: 8, 0xffff: 0} {
		if got, ok := table.Get(r); !ok || got != want {
			t.Errorf("%U 得到 (%d, %t)，期望字形 %d", r, got, ok, want)
		}
	}
	for _, r := range []rune{-1, 0x1f, 0x23, 0x40, 0x44, 0x10000} {
		if _, ok := table.Get(r); ok {
			t.Errorf("%U 不应命中", r)
		}
	}
}
