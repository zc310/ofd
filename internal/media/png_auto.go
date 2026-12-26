package media

import (
	"bytes"
	"image"
)

// 浅色扫描底纹常使相邻行产生大量相近的非零残差，较深的匹配搜索
// 有助于压缩这类页面。忽略完全相同的像素，避免白底文字页误用高压缩级别。
func hasLightPNGTexture(img *image.RGBA) bool {
	const side = 16
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w < side || h < 2*side {
		return false
	}
	matches := 0
	for y := range side {
		offset := ((2*y + 1) * h / (2 * side)) * img.Stride
		for x := range side {
			i := offset + 4*((2*x+1)*w/(2*side))
			p, q := img.Pix[i:i+3], img.Pix[i+img.Stride:i+img.Stride+3]
			if min(p[0], p[1], p[2]) < 192 {
				continue
			}
			d := byte(0)
			for k := range 3 {
				d = max(d, max(p[k], q[k])-min(p[k], q[k]))
			}
			if d > 0 && d <= 4 {
				matches++
			}
		}
	}
	return matches >= side*side/4
}

// 大面积同色的页面也可能每行都有变化。均匀抽取 16 对相邻行，
// 至少一半完全相同时才尝试复用，编码时仍逐行核对。
func hasRepeatedRows(img *image.RGBA) bool {
	const samples = 16
	width, height := img.Rect.Dx()*4, img.Rect.Dy()
	if width <= 0 || height < 2 {
		return false
	}
	matches := 0
	for i := range samples {
		y := (2*i + 1) * (height - 1) / (2 * samples)
		row := img.Pix[y*img.Stride:]
		if bytes.Equal(row[:width], row[img.Stride:][:width]) {
			matches++
		}
	}
	return matches >= samples/2
}

// pngHasDominantColor 判断同一颜色是否占网格采样点的 90% 以上。
func pngHasDominantColor(rgba *image.RGBA) bool {
	width, height := rgba.Rect.Dx(), rgba.Rect.Dy()
	const side = 16
	if width < side || height < side {
		return false
	}
	stepX, stepY := width/side, height/side
	var samples [side * side][4]byte
	var candidate [4]byte
	votes, n := 0, 0
	for y := range side {
		row := rgba.Pix[(y*stepY+stepY/2)*rgba.Stride:]
		for x := range side {
			i := 4 * (x*stepX + stepX/2)
			pixel := [4]byte(row[i : i+4])
			samples[n] = pixel
			n++
			switch {
			case votes == 0:
				candidate, votes = pixel, 1
			case candidate == pixel:
				votes++
			default:
				votes--
			}
		}
	}
	count := 0
	for _, pixel := range samples {
		if pixel == candidate {
			count++
		}
	}
	return count*10 >= len(samples)*9
}
