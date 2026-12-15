package canvas

import (
	"github.com/zc310/ofd/internal/thirdparty/scanx"
)

// ToScanxScanner rasterizes the path to *scanx.Scanner using the given rasterizer, height, and resolution.
func (p *Path) ToScanxScanner(ras *scanx.Scanner, dy float64, resolution Resolution) {
	dpmm := resolution.DPMM()
	tolerance := PixelTolerance / dpmm
	var q *Path
	for i := 0; i < len(p.d); {
		cmd := p.d[i]
		switch cmd {
		case MoveToCmd:
			ras.Start(fixedPoint26_6(p.d[i+1]*dpmm, dy-p.d[i+2]*dpmm))
		case LineToCmd:
			ras.Line(fixedPoint26_6(p.d[i+1]*dpmm, dy-p.d[i+2]*dpmm))
		case QuadToCmd, CubeToCmd, ArcToCmd:
			if q == nil {
				q = &Path{d: make([]float64, 0, 32)}
			}
			q.d = q.d[:0]
			var start Point
			if 0 < i {
				start = Point{p.d[i-3], p.d[i-2]}
			}
			if cmd == QuadToCmd {
				flattenQuadraticBezierTo(q, start, Point{p.d[i+1], p.d[i+2]}, Point{p.d[i+3], p.d[i+4]}, tolerance)
			} else if cmd == CubeToCmd {
				flattenCubicBezierTo(q, start, Point{p.d[i+1], p.d[i+2]}, Point{p.d[i+3], p.d[i+4]}, Point{p.d[i+5], p.d[i+6]}, tolerance)
			} else {
				large, sweep := toArcFlags(p.d[i+4])
				q = flattenEllipticArc(start, p.d[i+1], p.d[i+2], p.d[i+3], large, sweep, Point{p.d[i+5], p.d[i+6]}, tolerance)
			}
			for j := 4; j < len(q.d); j += 4 {
				ras.Line(fixedPoint26_6(q.d[j+1]*dpmm, dy-q.d[j+2]*dpmm))
			}
		case CloseCmd:
			ras.Line(fixedPoint26_6(p.d[i+1]*dpmm, dy-p.d[i+2]*dpmm))
		default:
			panic("quadratic and cubic Béziers and arcs should have been replaced")
		}
		i += cmdLen(cmd)
	}
}

// ToScanxScannerTransform 只读扫描路径，在细分曲线前变换控制点，
// 与 Copy().Transform(matrix).ToScanxScanner 保持相同的设备空间容差。
// 圆弧保留原椭圆变换算法，避免改变反射、错切及退化变换的行为。
func (p *Path) ToScanxScannerTransform(ras *scanx.Scanner, dy float64, resolution Resolution, matrix Matrix) {
	if matrix.IsIdentity() {
		p.ToScanxScanner(ras, dy, resolution)
		return
	}
	for i := 0; i < len(p.d); i += cmdLen(p.d[i]) {
		if p.d[i] == ArcToCmd {
			p.Copy().Transform(matrix).ToScanxScanner(ras, dy, resolution)
			return
		}
	}
	dpmm := resolution.DPMM()
	tolerance := PixelTolerance / dpmm
	var start Point
	var buffer [32]float64
	q := &Path{d: buffer[:0]}
	point := func(i int) Point { return matrix.Dot(Point{p.d[i], p.d[i+1]}) }
	for i := 0; i < len(p.d); {
		cmd := p.d[i]
		end := point(i + cmdLen(cmd) - 3)
		switch cmd {
		case MoveToCmd:
			ras.Start(fixedPoint26_6(end.X*dpmm, dy-end.Y*dpmm))
		case LineToCmd, CloseCmd:
			ras.Line(fixedPoint26_6(end.X*dpmm, dy-end.Y*dpmm))
		case QuadToCmd, CubeToCmd:
			q.d = q.d[:0]
			if cmd == QuadToCmd {
				flattenQuadraticBezierTo(q, start, point(i+1), end, tolerance)
			} else {
				flattenCubicBezierTo(q, start, point(i+1), point(i+3), end, tolerance)
			}
			for j := 4; j < len(q.d); j += 4 {
				ras.Line(fixedPoint26_6(q.d[j+1]*dpmm, dy-q.d[j+2]*dpmm))
			}
		}
		start = end
		i += cmdLen(cmd)
	}
}
