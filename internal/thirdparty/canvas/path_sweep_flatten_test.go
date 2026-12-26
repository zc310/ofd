package canvas

import (
	"slices"
	"testing"
)

func TestSweepFlattenMatchesPathReplacement(t *testing.T) {
	for _, data := range []string{
		"M0 0 L10 0 A3 3 0 0 1 13 3 L13 7 A3 3 0 0 1 10 10 Z",
		"M0 0 A5 5 0 1 0 8 0 L8 3 L4 7 Z",
		"M0 0 L10 0 A1 1 0 0 0 10 2 L0 2 A1 1 0 0 0 0 0 Z",
		"M0 0 A1 1 0 0 1 2 0 A1 1 0 0 1 0 0 Z",
		"M0 0 L1 0 A1 2 30 0 1 3 0 Z",
		"M0 0 L1 2 C3 4 5 6 7 8 Z",
		"M1 2 L3 4 L5 3 Z",
	} {
		p := MustParseSVGPath(data)
		original := slices.Clone(p.d)
		for _, tolerance := range []float64{0.001, 0.1, 0.5, 1.5} {
			want := p.Flatten(tolerance)
			got := flattenSweepPath(p, tolerance)
			if !slices.Equal(got.d, want.d) || !slices.Equal(p.d, original) {
				t.Fatalf("轮廓 %s 容差 %g：展开结果不同或输入被修改", data, tolerance)
			}
		}
	}
}
