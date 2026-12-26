package canvas

import (
	"image"
	"math"

	"golang.org/x/image/math/f64"
)

// scaleNRGBAOver 对无旋转图片预计算采样位置，半透明图片复用两行水平插值结果。
// 采样中心、预乘精度和舍入顺序与 x/image/draw.ApproxBiLinear.Transform 一致。
func scaleNRGBAOver(dst *image.RGBA, src *image.NRGBA, m f64.Aff3) bool {
	if m[1] != 0 || m[3] != 0 || src.Rect.Min != (image.Point{}) ||
		!(math.Abs(m[0]) >= 0.5 && math.Abs(m[0]) <= 64 && math.Abs(m[4]) >= 0.5 && math.Abs(m[4]) <= 64) ||
		!(math.Abs(m[2]) < 1<<30 && math.Abs(m[5]) < 1<<30) ||
		(m[0] == 1 && m[4] == 1) {
		return false
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	x0, y0 := int(math.Floor(m[2])), int(math.Floor(m[5]))
	x1 := int(math.Floor(float64(m[0]*float64(w)) + m[2]))
	y1 := int(math.Floor(float64(m[4]*float64(h)) + m[5]))
	rect := image.Rect(min(x0, x1), min(y0, y1), max(x0, x1)+1, max(y0, y1)+1).Intersect(dst.Rect)
	if rect.Dx() < 64 || rect.Dy() < 64 || max(rect.Dx(), rect.Dy()) > 16384 {
		return false
	}
	det := m[0] * m[4]
	xs := bilinearAxis(rect.Min.X, rect.Max.X, w, m[4]/det, -m[4]*m[2]/det)
	ys := bilinearAxis(rect.Min.Y, rect.Max.Y, h, m[0]/det, -m[0]*m[5]/det)
	opaque := src.Opaque()
	if opaque && !useVectorRows() {
		scaleOpaqueNRGBA(dst, src, rect, xs, ys)
		return true
	}
	scaleRow := scaleNRGBARow
	blendRow := blendNRGBARows
	if useVectorRows() {
		scaleRow, blendRow = scaleRowAVX2, blendRowAVX2
		if opaque {
			blendRow = blendOpaqueRowAVX2
		}
	} else if mostlyBinaryAlpha(src) {
		scaleRow = scaleBinaryNRGBARow
	}
	rows := [2][]linearPixel{make([]linearPixel, len(xs)), make([]linearPixel, len(xs))}
	cached := [2]int{-1, -1}
	for i, y := range ys {
		if y.lo < 0 {
			continue
		}
		for _, sy := range [2]int{y.lo, y.hi} {
			if cached[sy&1] != sy {
				start := sy * src.Stride
				scaleRow(rows[sy&1], src.Pix[start:start+4*w], xs)
				cached[sy&1] = sy
			}
		}
		start := dst.PixOffset(rect.Min.X, rect.Min.Y+i)
		blendRow(dst.Pix[start:start+4*len(xs)], rows[y.lo&1], rows[y.hi&1], y.frac)
	}
	return true
}

// 不透明源在 draw.Over 下直接覆盖目标，省去预乘和背景混合。
func scaleOpaqueNRGBA(dst *image.RGBA, src *image.NRGBA, rect image.Rectangle, xs, ys []axisSample) {
	for i, y := range ys {
		if y.lo < 0 {
			continue
		}
		top, bottom := src.Pix[y.lo*src.Stride:], src.Pix[y.hi*src.Stride:]
		row := dst.Pix[dst.PixOffset(rect.Min.X, rect.Min.Y+i):]
		for j, x := range xs {
			if x.lo < 0 {
				continue
			}
			a, b := top[4*x.lo:4*x.lo+3], top[4*x.hi:4*x.hi+3]
			c, d := bottom[4*x.lo:4*x.lo+3], bottom[4*x.hi:4*x.hi+3]
			p := row[4*j : 4*j+4]
			for k := range 3 {
				u := float64((1-x.frac)*float64(uint32(a[k])*257)) + float64(x.frac*float64(uint32(b[k])*257))
				v := float64((1-x.frac)*float64(uint32(c[k])*257)) + float64(x.frac*float64(uint32(d[k])*257))
				p[k] = uint8(uint32(float64((1-y.frac)*u)+float64(y.frac*v)) >> 8)
			}
			p[3] = 255
		}
	}
}

type axisSample struct {
	lo, hi int
	frac   float64
}

// 与 Transform 一样平移到非负坐标后再取整，避免裁切和小数平移改变采样相位。
func bilinearAxis(start, end, size int, scale, offset float64) []axisSample {
	// 镜像时，目标区间的右端（或下端）映射到最小源坐标。
	first := start
	if scale < 0 {
		first = end
	}
	bias := int(math.Floor(float64(scale*float64(first))+offset)) - 1
	offset -= float64(bias)
	samples := make([]axisSample, end-start)
	for i := range samples {
		p := float64(scale*(float64(start+i)+0.5)) + offset
		if s := int(p) + bias; s < 0 || s >= size {
			samples[i].lo = -1
			continue
		}
		p -= 0.5
		lo := int(p) + bias
		if lo < 0 || lo+1 >= size {
			edge := max(0, min(lo, size-1))
			samples[i] = axisSample{edge, edge, 0}
		} else {
			samples[i] = axisSample{lo, lo + 1, p - float64(int(p))}
		}
	}
	return samples
}

type linearPixel struct{ r, g, b, a float64 }

// 少量采样只决定选择哪种等价的行插值实现；半透明图片避免逐像素检查极值。
func mostlyBinaryAlpha(src *image.NRGBA) bool {
	const side = 8
	width, height := src.Rect.Dx(), src.Rect.Dy()
	binary := 0
	for y := range side {
		row := src.Pix[(y*height/side)*src.Stride:]
		for x := range side {
			alpha := row[4*(x*width/side)+3]
			if alpha == 0 || alpha == 255 {
				binary++
			}
		}
	}
	return binary >= side*side*3/4
}

func scaleNRGBARow(row []linearPixel, src []byte, xs []axisSample) {
	for i, x := range xs {
		if x.lo < 0 {
			continue
		}
		p, q := src[4*x.lo:4*x.lo+4], src[4*x.hi:4*x.hi+4]
		a, b := uint32(p[3])*257, uint32(q[3])*257
		u, v := 1-x.frac, x.frac
		row[i] = linearPixel{
			float64(u*float64(uint32(p[0])*a/255)) + float64(v*float64(uint32(q[0])*b/255)),
			float64(u*float64(uint32(p[1])*a/255)) + float64(v*float64(uint32(q[1])*b/255)),
			float64(u*float64(uint32(p[2])*a/255)) + float64(v*float64(uint32(q[2])*b/255)),
			float64(u*float64(a)) + float64(v*float64(b)),
		}
	}
}

func scaleBinaryNRGBARow(row []linearPixel, src []byte, xs []axisSample) {
	for i, x := range xs {
		if x.lo < 0 {
			continue
		}
		p, q := src[4*x.lo:4*x.lo+4], src[4*x.hi:4*x.hi+4]
		u, v := 1-x.frac, x.frac
		// 裁剪图片的大部分像素通常完全不透明或完全透明；保留相同的
		// 16 位插值顺序，只省去这些像素的透明度乘除。
		if p[3] == 255 && q[3] == 255 {
			row[i] = linearPixel{
				float64(u*float64(uint32(p[0])*257)) + float64(v*float64(uint32(q[0])*257)),
				float64(u*float64(uint32(p[1])*257)) + float64(v*float64(uint32(q[1])*257)),
				float64(u*float64(uint32(p[2])*257)) + float64(v*float64(uint32(q[2])*257)),
				float64(u*65535) + float64(v*65535),
			}
			continue
		}
		if p[3] == 0 && q[3] == 0 {
			row[i] = linearPixel{}
			continue
		}
		a, b := uint32(p[3])*257, uint32(q[3])*257
		row[i] = linearPixel{
			float64(u*float64(uint32(p[0])*a/255)) + float64(v*float64(uint32(q[0])*b/255)),
			float64(u*float64(uint32(p[1])*a/255)) + float64(v*float64(uint32(q[1])*b/255)),
			float64(u*float64(uint32(p[2])*a/255)) + float64(v*float64(uint32(q[2])*b/255)),
			float64(u*float64(a)) + float64(v*float64(b)),
		}
	}
}

func blendNRGBARows(dst []byte, top, bottom []linearPixel, v float64) {
	u := 1 - v
	for i, p := range top {
		q := bottom[i]
		a := uint32(float64(u*p.a) + float64(v*q.a))
		if a == 0 {
			continue
		}
		d := dst[4*i : 4*i+4]
		// 插值结果完全不透明时，Over 合成不依赖目标像素。
		if a == 65535 {
			d[0] = uint8(uint32(float64(u*p.r)+float64(v*q.r)) >> 8)
			d[1] = uint8(uint32(float64(u*p.g)+float64(v*q.g)) >> 8)
			d[2] = uint8(uint32(float64(u*p.b)+float64(v*q.b)) >> 8)
			d[3] = 255
			continue
		}
		inv := (65535 - a) * 257
		d[0] = uint8((uint32(d[0])*inv/65535 + uint32(float64(u*p.r)+float64(v*q.r))) >> 8)
		d[1] = uint8((uint32(d[1])*inv/65535 + uint32(float64(u*p.g)+float64(v*q.g))) >> 8)
		d[2] = uint8((uint32(d[2])*inv/65535 + uint32(float64(u*p.b)+float64(v*q.b))) >> 8)
		d[3] = uint8((uint32(d[3])*inv/65535 + a) >> 8)
	}
}
