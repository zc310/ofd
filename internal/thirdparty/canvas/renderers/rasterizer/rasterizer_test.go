package rasterizer

import (
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

func BenchmarkRenderPolylineFill(b *testing.B) {
	r := New(256, 32, canvas.DPMM(1), canvas.LinearColorSpace{})
	path := &canvas.Path{}
	path.MoveTo(0, 0)
	for x := range 256 {
		path.LineTo(float64(x), float64(12+x%3))
	}
	path.LineTo(255, 0)
	path.Close()
	b.ReportAllocs()
	for b.Loop() {
		r.RenderPath(path, canvas.DefaultStyle, canvas.Identity)
	}
}
