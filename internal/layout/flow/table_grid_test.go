package flow

import (
	"errors"
	"math"
	"testing"
)

func TestGridSkipsCoveredColumnsAndReleasesExpiredSpans(t *testing.T) {
	grid := NewTableGrid(4, 3, 0, false)
	for r, row := range [][]CellPosition{
		{{0, 2, 1}, {1, 1, 1}, {2, 3, 1}},
		{{1, 2, 1}},
		{{0, 1, 1}},
		{{0, 1, 3}},
	} {
		for _, want := range row {
			got, err := grid.Place(want.RowSpan, want.ColSpan)
			if err != nil || got != want {
				t.Fatalf("第 %d 行：得到 %+v，期望 %+v，错误 %v", r+1, got, want, err)
			}
		}
		if err := grid.EndRow(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGridRejectsOversizedSpansBeforeIndexing(t *testing.T) {
	grid := NewTableGrid(2, 2, 0, false)
	if _, err := grid.Place(0, 0); err != nil {
		t.Fatal(err)
	}
	for _, spans := range [][2]int{{math.MaxInt, 1}, {1, math.MaxInt}} {
		if _, err := grid.Place(spans[0], spans[1]); !errors.Is(err, errGridBounds) {
			t.Fatalf("极大跨度未拒绝：%v", err)
		}
	}
}
