// 2018: This is the anti-aliasing algorithm from the golang
// translation of FreeType. It has been adapted for use by the scanx package
// which replaces the painter interface with the spanner interface.
// __
// Copyright 2010 The Freetype-Go Authors. All rights reserved.
// Use of this source code is governed by your choice of either the
// FreeType License or the GNU General Public License version 2 (or
// any later version), both of which can be found in the LICENSE file.
//_
// Package provides an anti-aliasing 2-D rasterizer.
// taken fron the larger Freetype suite of font-related packages, but the
// raster package is not specific to font rasterization, and can be used
// standalone without any other Freetype package.
// Rasterization is done by the same area/coverage accumulation algorithm as
// the Freetype "smooth" module, and the Anti-Grain Geometry library. A
// description of the area/coverage algorithm is at
// http://projects.tuxee.net/cl-vectors/section-the-cl-aa-algorithm

package scanx

import (
	"image"
	"math"
	"math/bits"
	"sort"

	"golang.org/x/image/math/fixed"
)

type (
	// SpanFunc type for span functions
	SpanFunc func(yi, xi0, xi1 int, alpha uint32)
	// Spanner consumes spans as they are created by the Scanner Draw function
	Spanner interface {
		SetColor(color any)
		// This returns a function that is efficient given the Spanner parameters.
		GetSpanFunc() SpanFunc
	}

	// rowSegment 是一条边在单个扫描行内的一段，按行分桶后稠密累积。
	rowSegment struct {
		x0, y0f, x1, y1f fixed.Int26_6
	}

	// A Span is a horizontal segment of pixels with constant alpha. X0 is an
	// inclusive bound and X1 is exclusive, the same as for slices. A fully opaque
	// Span has Alpha == 0xffff.
	// Span struct {
	// 	Y, X0, X1 int
	// 	Alpha     uint32
	// }

	// Scanner is a refactored version of the free type scanner
	Scanner struct {
		// If false, the behavior is to use the even-odd winding fill
		// rule during Rasterize.
		UseNonZeroWinding bool

		// The width of the Rasterizer. The height is implicit in len(rows).
		width int

		// The current pen position.
		a fixed.Point26_6
		// The current cell and its area/coverage being accumulated.
		xi, yi      int
		area, cover int
		clip        image.Rectangle

		// 按行分桶的边段。行内顺序无关，Draw 时用稠密缓冲累积。
		rows [][]rowSegment
		// Rows touched since the last Clear, so clearing is O(touched rows).
		usedRows []int

		// 稠密行缓冲：area/cover 按 x 索引，touched 标记非空单元。
		areaBuf, coverBuf []int
		touched           []uint64
		minWord, maxWord  int

		spanner                Spanner
		minX, minY, maxX, maxY fixed.Int26_6 // keep track of bounds
	}
)

func (s *Scanner) set(a fixed.Point26_6) {
	if s.maxX < a.X {
		s.maxX = a.X
	}
	if s.maxY < a.Y {
		s.maxY = a.Y
	}
	if s.minX > a.X {
		s.minX = a.X
	}
	if s.minY > a.Y {
		s.minY = a.Y
	}
}

// SetWinding set the winding rule for the polygons
func (s *Scanner) SetWinding(useNonZeroWinding bool) {
	s.UseNonZeroWinding = useNonZeroWinding
}

// SetColor accepts either a Color or ColorFunc
func (s *Scanner) SetColor(clr any) {
	s.spanner.SetColor(clr)
}

// saveCell 把已累积的 area/cover 写入当前行的稠密缓冲。
func (s *Scanner) saveCell() {
	if s.area != 0 || s.cover != 0 {
		xi := s.xi
		if xi < 0 {
			xi = -1
		} else if xi > s.width {
			xi = s.width
		}
		index := xi + 1
		s.areaBuf[index] += s.area
		s.coverBuf[index] += s.cover
		word := index >> 6
		if s.touched[word] == 0 {
			if word < s.minWord {
				s.minWord = word
			}
			if word > s.maxWord {
				s.maxWord = word
			}
		}
		s.touched[word] |= 1 << uint(index&63)
		s.area = 0
		s.cover = 0
	}
}

// setCell sets the (xi, yi) cell that r is accumulating area/coverage for.
func (s *Scanner) setCell(xi, yi int) {
	if s.xi != xi || s.yi != yi {
		s.saveCell()
		s.xi, s.yi = xi, yi
	}
}

// scan accumulates area/coverage for the yi'th scanline, going from
// x0 to x1 in the horizontal direction (in 26.6 fixed point co-ordinates)
// and from y0f to y1f fractional vertical units within that scanline.
func (s *Scanner) scan(yi int, x0, y0f, x1, y1f fixed.Int26_6) {
	// Break the 26.6 fixed point X co-ordinates into integral and fractional parts.
	x0i := int(x0) / 64
	x0f := x0 - fixed.Int26_6(64*x0i)
	x1i := int(x1) / 64
	x1f := x1 - fixed.Int26_6(64*x1i)
	// 行内片段可以乱序回放：先把上一片段挂起的 area/cover 归到它自己的 cell。
	s.setCell(x0i, yi)

	dx, dy := x1-x0, y1f-y0f
	// A single cell scan.
	if x0i == x1i {
		s.area += int((x0f + x1f) * dy)
		s.cover += int(dy)
		return
	}
	// There are at least two cells. Apart from the first and last cells,
	// all intermediate cells go through the full width of the cell,
	// or 64 units in 26.6 fixed point format.
	var (
		p, q, edge0, edge1 fixed.Int26_6
		xiDelta            int
	)
	if dx > 0 {
		p, q = (64-x0f)*dy, dx
		edge0, edge1, xiDelta = 0, 64, 1
	} else {
		p, q = x0f*dy, -dx
		edge0, edge1, xiDelta = 64, 0, -1
	}
	yDelta, yRem := p/q, p%q
	if yRem < 0 {
		yDelta--
		yRem += q
	}
	// Do the first cell.
	xi, y := x0i, y0f
	s.area += int((x0f + edge1) * yDelta)
	s.cover += int(yDelta)
	xi, y = xi+xiDelta, y+yDelta
	s.setCell(xi, yi)
	if xi != x1i {
		// Do all the intermediate cells.
		p = 64 * (y1f - y + yDelta)
		fullDelta, fullRem := p/q, p%q
		if fullRem < 0 {
			fullDelta--
			fullRem += q
		}
		yRem -= q
		for xi != x1i {
			yDelta = fullDelta
			yRem += fullRem
			if yRem >= 0 {
				yDelta++
				yRem -= q
			}
			s.area += int(64 * yDelta)
			s.cover += int(yDelta)
			xi, y = xi+xiDelta, y+yDelta
			s.setCell(xi, yi)
		}
	}
	// Do the last cell.
	yDelta = y1f - y
	s.area += int((edge0 + x1f) * yDelta)
	s.cover += int(yDelta)
}

// Start starts a new path at the given point.
func (s *Scanner) Start(a fixed.Point26_6) {
	s.set(a)
	s.a = a
}

// addSegment 把一条边在单个扫描行内的片段按行分桶，Draw 时统一稠密累积。
func (s *Scanner) addSegment(yi int, x0, y0f, x1, y1f fixed.Int26_6) {
	// 水平片段的面积和覆盖增量均为零，路径范围已由 Line 更新。
	if y0f == y1f || yi < 0 || yi >= len(s.rows) {
		return
	}
	if len(s.rows[yi]) == 0 {
		s.usedRows = append(s.usedRows, yi)
	}
	s.rows[yi] = append(s.rows[yi], rowSegment{x0: x0, y0f: y0f, x1: x1, y1f: y1f})
}

// Line adds a linear segment to the current curve.
func (s *Scanner) Line(b fixed.Point26_6) {
	s.set(b)
	x0, y0 := s.a.X, s.a.Y
	x1, y1 := b.X, b.Y
	dx, dy := x1-x0, y1-y0
	// Break the 26.6 fixed point Y co-ordinates into integral and fractional
	// parts.
	y0i := int(y0) / 64
	y0f := y0 - fixed.Int26_6(64*y0i)
	y1i := int(y1) / 64
	y1f := y1 - fixed.Int26_6(64*y1i)

	if y0i == y1i {
		// There is only one scanline.
		s.addSegment(y0i, x0, y0f, x1, y1f)
	} else {
		// There are at least two scanlines. Apart from the first and last
		// scanlines, all intermediate scanlines go through the full height of
		// the row, or 64 units in 26.6 fixed point format.
		var (
			p, q, edge0, edge1 fixed.Int26_6
			yiDelta            int
		)
		if dy > 0 {
			p, q = (64-y0f)*dx, dy
			edge0, edge1, yiDelta = 0, 64, 1
		} else {
			p, q = y0f*dx, -dy
			edge0, edge1, yiDelta = 64, 0, -1
		}
		xDelta, xRem := p/q, p%q
		if xRem < 0 {
			xDelta--
			xRem += q
		}
		// Do the first scanline.
		x, yi := x0, y0i
		s.addSegment(yi, x, y0f, x+xDelta, edge1)
		x, yi = x+xDelta, yi+yiDelta
		if yi != y1i {
			// Do all the intermediate scanlines.
			p = 64 * dx
			fullDelta, fullRem := p/q, p%q
			if fullRem < 0 {
				fullDelta--
				fullRem += q
			}
			xRem -= q
			for yi != y1i {
				xDelta = fullDelta
				xRem += fullRem
				if xRem >= 0 {
					xDelta++
					xRem -= q
				}
				s.addSegment(yi, x, edge0, x+xDelta, edge1)
				x, yi = x+xDelta, yi+yiDelta
			}
		}
		// Do the last scanline.
		s.addSegment(yi, x, edge0, x1, y1f)
	}
	// The next lineTo starts from b.
	s.a = b
}

// areaToAlpha converts an area value to a uint32 alpha value. A completely
// filled pixel corresponds to an area of 64*64*2, and an alpha of 0xffff. The
// conversion of area values greater than this depends on the winding rule:
// even-odd or non-zero.
func (s *Scanner) areaToAlpha(area int) uint32 {
	// The C Freetype implementation (version 2.3.12) does "alpha := area>>1"
	// without the +1. Round-to-nearest gives a more symmetric result than
	// round-down. The C implementation also returns 8-bit alpha, not 16-bit
	// alpha.
	a := (area + 1) >> 1
	if a < 0 {
		a = -a
	}
	alpha := uint32(a)
	if s.UseNonZeroWinding {
		if alpha > 0x0fff {
			alpha = 0x0fff
		}
	} else {
		alpha &= 0x1fff
		if alpha > 0x1000 {
			alpha = 0x2000 - alpha
		} else if alpha == 0x1000 {
			alpha = 0x0fff
		}
	}
	// alpha is now in the range [0x0000, 0x0fff]. Convert that 12-bit alpha to
	// 16-bit alpha.
	return alpha<<4 | alpha>>8
}

// Draw converts r's accumulated curves into Spans for p. The Spans passed
// to the spanner are non-overlapping, and sorted by Y and then X. They all have non-zero
// width (and 0 <= X0 < X1 <= r.width) and non-zero A, except for the final
// Span, which has Y, X0, X1 and A all equal to zero.
func (s *Scanner) Draw() {
	b := image.Rect(0, 0, s.width, len(s.rows))
	if s.clip.Dx() != 0 && s.clip.Dy() != 0 {
		b = b.Intersect(s.clip)
	}
	span := s.spanner.GetSpanFunc()
	// 行之间互不影响，但 span 消费者（如 LinkListSpanner）要求按 y 递增。
	sort.Ints(s.usedRows)
	for _, yi := range s.usedRows {
		if yi < b.Min.Y || yi >= b.Max.Y {
			continue
		}
		s.minWord = len(s.touched)
		s.maxWord = -1
		s.area, s.cover = 0, 0
		for _, segment := range s.rows[yi] {
			s.scan(yi, segment.x0, segment.y0f, segment.x1, segment.y1f)
		}
		s.saveCell()
		s.drawRow(yi, b, span)
	}
}

// drawRow 按 x 顺序回放当前行累积的 cell，逻辑与上游 Draw 的内层循环一致。
func (s *Scanner) drawRow(yi int, b image.Rectangle, span SpanFunc) {
	xi, cover := 0, 0
	for word := s.minWord; word <= s.maxWord; word++ {
		wordBits := s.touched[word]
		s.touched[word] = 0
		for wordBits != 0 {
			index := word*64 + bits.TrailingZeros64(wordBits)
			wordBits &= wordBits - 1
			cellX := index - 1
			area, cov := s.areaBuf[index], s.coverBuf[index]
			s.areaBuf[index], s.coverBuf[index] = 0, 0
			if cover != 0 && cellX > xi {
				alpha := s.areaToAlpha(cover * 64 * 2)
				if alpha != 0 {
					xi0, xi1 := xi, cellX
					if xi0 < b.Min.X {
						xi0 = b.Min.X
					}
					if xi1 > b.Max.X {
						xi1 = b.Max.X
					}
					if xi0 < xi1 {
						span(yi, xi0, xi1, alpha)
					}
				}
			}
			cover += cov
			alpha := s.areaToAlpha(cover*64*2 - area)
			xi = cellX + 1
			if alpha != 0 {
				xi0, xi1 := cellX, xi
				if xi0 < b.Min.X {
					xi0 = b.Min.X
				}
				if xi1 > b.Max.X {
					xi1 = b.Max.X
				}
				if xi0 < xi1 {
					span(yi, xi0, xi1, alpha)
				}
			}
		}
	}
}

// GetPathExtent returns the bounds of the accumulated path extent
func (s *Scanner) GetPathExtent() fixed.Rectangle26_6 {
	return fixed.Rectangle26_6{
		Min: fixed.Point26_6{X: s.minX, Y: s.minY},
		Max: fixed.Point26_6{X: s.maxX, Y: s.maxY}}
}

// Clear cancels any previous accumulated scans
func (s *Scanner) Clear() {
	s.a = fixed.Point26_6{}
	s.xi = 0
	s.yi = 0
	s.area = 0
	s.cover = 0
	for _, yi := range s.usedRows {
		s.rows[yi] = s.rows[yi][:0]
	}
	s.usedRows = s.usedRows[:0]
	const mxfi = fixed.Int26_6(math.MaxInt32)
	s.minX, s.minY, s.maxX, s.maxY = mxfi, mxfi, -mxfi, -mxfi
}

// SetBounds sets the maximum width and height of the rasterized image and
// calls Clear. The width and height are in pixels, not fixed.Int26_6 units.
func (s *Scanner) SetBounds(width, height int) {
	if width < 0 {
		width = 0
	}
	if height < 0 {
		height = 0
	}
	for _, yi := range s.usedRows {
		s.rows[yi] = s.rows[yi][:0]
	}
	s.usedRows = s.usedRows[:0]
	s.width = width
	if height > cap(s.rows) {
		s.rows = make([][]rowSegment, height)
	}
	s.rows = s.rows[:height]
	span := width + 2
	if span > cap(s.areaBuf) {
		s.areaBuf = make([]int, span)
		s.coverBuf = make([]int, span)
	} else {
		s.areaBuf = s.areaBuf[:span]
		s.coverBuf = s.coverBuf[:span]
	}
	words := (span + 63) / 64
	if words > cap(s.touched) {
		s.touched = make([]uint64, words)
	} else {
		s.touched = s.touched[:words]
		clear(s.touched)
	}
	s.Clear()
}

// NewScanner creates a new Scanner with the given bounds.
func NewScanner(xs Spanner, width, height int) *Scanner {
	sc := &Scanner{spanner: xs, UseNonZeroWinding: true}
	sc.SetBounds(width, height)
	return sc
}

// SetClip will not affect accumulation of scans, but it will
// clip drawing of the spans int the Draw func by the clip rectangle.
func (s *Scanner) SetClip(r image.Rectangle) {
	s.clip = r
}
