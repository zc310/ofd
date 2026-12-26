//go:build !purego

package canvas

import (
	"image"
	"math"

	"golang.org/x/image/math/f64"
)

type rgbaSample struct {
	offset int
	x, y   float64
}

// 仅处理 renderImageFast 新建的带透明边框的 RGBA。边框宽于双线性
// 采样半径，因此四个采样点不全在图内时，结果必定全透明。
func transformPaddedRGBA(dst, src *image.RGBA, m f64.Aff3) bool {
	if !useVectorRows() || src.Rect.Min != (image.Point{}) || src.Rect.Dx() < 64 || src.Rect.Dy() < 64 {
		return false
	}
	det := float64(m[0]*m[4]) - float64(m[1]*m[3])
	if !(math.Abs(det) >= 0.25 && math.Abs(det) <= 4096) {
		return false
	}
	inv := f64.Aff3{
		m[4] / det, -m[1] / det, (float64(m[5]*m[1]) - float64(m[4]*m[2])) / det,
		-m[3] / det, m[0] / det, (float64(m[3]*m[2]) - float64(m[5]*m[0])) / det,
	}
	rect, ok := mappedBounds(src.Rect, m)
	if !ok {
		return false
	}
	rect = rect.Intersect(dst.Rect)
	if rect.Dx() < 64 || rect.Dx() > 16384 || rect.Dy() < 64 {
		return false
	}
	// 保持 x/image/draw 的坐标偏移和浮点运算顺序，避免增量累加误差。
	back, ok := mappedBounds(rect, inv)
	if !ok {
		return false
	}
	bx, by := back.Min.X-1, back.Min.Y-1
	inv[2] -= float64(bx)
	inv[5] -= float64(by)
	samples := make([]rgbaSample, rect.Dx())
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		dy := float64(y) + 0.5
		for i := range samples {
			dx := float64(rect.Min.X+i) + 0.5
			sx := float64(inv[0]*dx) + float64(inv[1]*dy) + inv[2] - 0.5
			sy := float64(inv[3]*dx) + float64(inv[4]*dy) + inv[5] - 0.5
			x0, y0 := int(sx)+bx, int(sy)+by
			if uint(x0) >= uint(src.Rect.Max.X-1) || uint(y0) >= uint(src.Rect.Max.Y-1) {
				samples[i].offset = -1
				continue
			}
			samples[i] = rgbaSample{y0*src.Stride + 4*x0, sx - float64(int(sx)), sy - float64(int(sy))}
		}
		start := dst.PixOffset(rect.Min.X, y)
		transformRow(dst.Pix[start:start+4*len(samples)], src.Pix, src.Stride, samples)
	}
	return true
}

func mappedBounds(r image.Rectangle, m f64.Aff3) (image.Rectangle, bool) {
	var out image.Rectangle
	for i, p := range [...]image.Point{r.Min, r.Max, {X: r.Min.X, Y: r.Max.Y}, {X: r.Max.X, Y: r.Min.Y}} {
		x := float64(m[0]*float64(p.X)) + float64(m[1]*float64(p.Y)) + m[2]
		y := float64(m[3]*float64(p.X)) + float64(m[4]*float64(p.Y)) + m[5]
		if !(math.Abs(x) < 1<<30 && math.Abs(y) < 1<<30) {
			return image.Rectangle{}, false
		}
		q := image.Pt(int(math.Floor(x)), int(math.Floor(y)))
		if i == 0 {
			out.Min, out.Max = q, q.Add(image.Pt(1, 1))
		} else {
			out = out.Union(image.Rectangle{Min: q, Max: q.Add(image.Pt(1, 1))})
		}
	}
	return out, true
}

//go:noescape
func transformRow(dst, src []byte, stride int, samples []rgbaSample)
