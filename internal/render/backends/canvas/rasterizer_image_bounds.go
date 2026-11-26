package canvas

import (
	"image"
	"math"

	"golang.org/x/image/math/f64"
)

// sparseImageTarget 只缩小目标扫描区，不裁剪源图片，避免边缘钳制和采样相位变化。
// RGBA 全零才视为透明，保留 Alpha=0 但 RGB 非零的非规范预乘输入。
func sparseImageTarget(dst *image.RGBA, img image.Image, matrix f64.Aff3) *image.RGBA {
	src, ok := img.(*image.RGBA)
	if !ok || src.Rect.Min != (image.Point{}) || src.Rect.Dx() < 64 || src.Rect.Dy() < 64 ||
		math.Abs(matrix[0]*matrix[4]-matrix[1]*matrix[3]) < 1 {
		return dst
	}
	bounds := rgbaInkBounds(src)
	if bounds.Empty() {
		return &image.RGBA{}
	}
	if int64(bounds.Dx())*int64(bounds.Dy()) > int64(src.Rect.Dx())*int64(src.Rect.Dy())*3/4 {
		return dst
	}
	// 双线性采样最多访问相邻像素；目标额外保留两像素，覆盖端点舍入。
	bounds = bounds.Inset(-1).Intersect(src.Rect)
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, point := range [4]image.Point{bounds.Min, bounds.Max, {X: bounds.Min.X, Y: bounds.Max.Y}, {X: bounds.Max.X, Y: bounds.Min.Y}} {
		x := matrix[0]*float64(point.X) + matrix[1]*float64(point.Y) + matrix[2]
		y := matrix[3]*float64(point.X) + matrix[4]*float64(point.Y) + matrix[5]
		x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
	}
	// 转整数前夹到目标边界，避免异常矩阵导致溢出。
	target := dst.Rect
	rect := image.Rect(
		int(math.Floor(max(float64(target.Min.X), min(float64(target.Max.X), x0-2)))),
		int(math.Floor(max(float64(target.Min.Y), min(float64(target.Max.Y), y0-2)))),
		int(math.Ceil(max(float64(target.Min.X), min(float64(target.Max.X), x1+2)))),
		int(math.Ceil(max(float64(target.Min.Y), min(float64(target.Max.Y), y1+2)))),
	)
	result, _ := dst.SubImage(rect).(*image.RGBA)
	return result
}

func rgbaInkBounds(src *image.RGBA) image.Rectangle {
	bounds := src.Rect
	x0, y0, x1, y1 := bounds.Max.X, bounds.Max.Y, bounds.Min.X, bounds.Min.Y
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		offset := src.PixOffset(bounds.Min.X, y)
		row := src.Pix[offset : offset+4*bounds.Dx()]
		left, right := 0, len(row)-4
		for left <= right && row[left]|row[left+1]|row[left+2]|row[left+3] == 0 {
			left += 4
		}
		if left > right {
			continue
		}
		for row[right]|row[right+1]|row[right+2]|row[right+3] == 0 {
			right -= 4
		}
		x0, x1 = min(x0, bounds.Min.X+left/4), max(x1, bounds.Min.X+right/4+1)
		y0, y1 = min(y0, y), y+1
	}
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}
	}
	return image.Rect(x0, y0, x1, y1)
}
