package media

import "image"

// 仅快速 RGB 路径需要确认彩色图是否不透明，且只需检查剩余像素。
func classifyRGBA(img *image.RGBA, checkAlpha bool) (bool, bool) {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	if img.Rect.Empty() {
		return false, false
	}
	for y := range height {
		row := img.Pix[y*img.Stride:][:width*4]
		for x := range width {
			pixel := row[4*x:]
			if pixel[3] != 0xff {
				return false, false
			}
			if pixel[0] != pixel[1] || pixel[1] != pixel[2] {
				if !checkAlpha {
					return false, false
				}
				return false, opaqueFrom(img, x+1, y)
			}
		}
	}
	return true, true
}

func opaqueFrom(img *image.RGBA, x, y int) bool {
	width := img.Rect.Dx()
	for ; y < img.Rect.Dy(); y++ {
		row := img.Pix[y*img.Stride:][:width*4]
		for i := 4*x + 3; i < len(row); i += 4 {
			if row[i] != 255 {
				return false
			}
		}
		x = 0
	}
	return true
}

func extractGray(img *image.RGBA) *image.Gray {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	gray := image.NewGray(img.Rect)
	for y := range height {
		source := img.Pix[y*img.Stride:][:width*4]
		target := gray.Pix[y*gray.Stride:][:width]
		for x := range width {
			target[x] = source[4*x]
		}
	}
	return gray
}
