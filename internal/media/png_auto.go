package media

import (
	"bytes"
	"image"
)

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
