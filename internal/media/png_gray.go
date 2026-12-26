package media

import (
	"bytes"
	"encoding/binary"
	"image"
)

// 仅快速 RGB 路径需要确认彩色图是否不透明，且只需检查剩余像素。
func classifyRGBA(img *image.RGBA, checkAlpha bool) (bool, bool) {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	if img.Rect.Empty() {
		return false, false
	}
	var previous []byte
	for y := range height {
		row := img.Pix[y*img.Stride:][:width*4]
		if bytes.Equal(previous, row) {
			continue
		}
		previous = row
		// 每次检查两个 RGBA 像素。右移一字节后比较 R/G、G/B，
		// 遇到非灰度或透明像素时，从该组起逐个确认。
		x := 0
		for ; x+2 <= width; x += 2 {
			pair := binary.LittleEndian.Uint64(row[4*x:])
			if pair&alphaMask != alphaMask || (pair^(pair>>8))&0x0000ffff0000ffff != 0 {
				break
			}
		}
		for ; x < width; x++ {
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

const alphaMask = 0xff000000ff000000

func opaqueFrom(img *image.RGBA, x, y int) bool {
	width := img.Rect.Dx()
	if supportsFastPNG(img) && img.Stride >= width*4 && len(img.Pix) >= width*4 &&
		img.Rect.Dy()-1 <= (len(img.Pix)-width*4)/img.Stride {
		// 首行已检查的前缀同样不透明，整行扫描可统一处理行尾与子图步长。
		return opaqueRows(&img.Pix[y*img.Stride], width*4, img.Stride, img.Rect.Dy()-y)
	}
	var previous []byte
	for ; y < img.Rect.Dy(); y++ {
		row := img.Pix[y*img.Stride:][:width*4]
		if bytes.Equal(previous, row) {
			continue
		}
		previous = row
		pixels := row[4*x:]
		for len(pixels) >= 16 {
			a := binary.LittleEndian.Uint64(pixels)
			b := binary.LittleEndian.Uint64(pixels[8:])
			if a&b&alphaMask != alphaMask {
				return false
			}
			pixels = pixels[16:]
		}
		for i := 3; i < len(pixels); i += 4 {
			if pixels[i] != 255 {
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
