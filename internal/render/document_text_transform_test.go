package render

import (
	"math"
	"testing"

	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
)

// GB/T 33190—2016 §8.1.4/5、§11.3：对象与父级 CTM 共同作用于字形，
// Boundary 平移不能被字符旋转或水平缩放再次变换。
func TestTextPageTransformKeepsGlyphAxesAndIndependentRunOrigins(t *testing.T) {
	for _, tc := range []struct {
		name      string
		ctm       *spec.CTM
		parent    *spec.CTM
		direction int
		want      [2]geom.Matrix
	}{
		{
			name: "水平压缩",
			want: [2]geom.Matrix{
				{{0.5, 0, 9}, {0, -1, 16}},
				{{0.5, 0, 4}, {0, -1, 15}},
			},
		},
		{
			name:      "字符旋转",
			direction: 90,
			want: [2]geom.Matrix{
				{{0, 1, 9}, {0.5, 0, 16}},
				{{0, 1, 4}, {0.5, 0, 15}},
			},
		},
		{
			name:      "父级与对象倾斜后旋转",
			ctm:       &spec.CTM{2, 0.5, 0.25, 3, 4, 6},
			parent:    &spec.CTM{1, 0.2, -0.5, 1.5, 2, -3},
			direction: 90,
			want: [2]geom.Matrix{
				{{-0.625, 1.75, 7.25}, {2.275, 1.15, 42.85}},
				{{-0.625, 1.75, -0.25}, {2.275, 1.15, 32.55}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			object := spec.TextObject{
				Boundary: spec.StBox{X: 7, Y: 11}, CTM: tc.ctm,
				HScale: 0.5, CharDirection: tc.direction,
			}
			transform := textPageTransform(object, tc.parent)
			if transform == nil {
				t.Fatal("有效文字对象缺少变换")
			}
			for range 2 {
				for i, origin := range []geom.Point{{X: 2, Y: 5}, {X: -3, Y: 4}} {
					got := transform(origin.X, origin.Y)
					for row := range got {
						for column := range got[row] {
							if math.Abs(got[row][column]-tc.want[i][row][column]) > 1e-12 {
								t.Fatalf("run %v 的矩阵=%v，期望 %v", origin, got, tc.want[i])
							}
						}
					}
				}
			}
		})
	}
}
