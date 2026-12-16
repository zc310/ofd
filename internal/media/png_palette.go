package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
)

var errPNGPaletteColorMissing = errors.New("PNG 调色板缺少像素颜色")

type pngPalette struct {
	colors [4][4]byte
	packed [4]uint32
	count  int
}

func isGrayPixel(pixel uint32) bool {
	return (pixel^(pixel>>8))&0xffff == 0
}

func (p *pngPalette) add(pixel uint32) bool {
	if pixel>>24 != 0xff {
		return false
	}
	for i := range p.count {
		if p.packed[i] == pixel {
			return true
		}
	}
	if p.count == len(p.colors) {
		return false
	}
	p.packed[p.count] = pixel
	p.colors[p.count] = [4]byte{
		byte(pixel), byte(pixel >> 8), byte(pixel >> 16), byte(pixel >> 24),
	}
	p.count++
	return true
}

func (p *pngPalette) writeImage(e *pngStream, img *image.RGBA) error {
	depth := byte(1)
	if p.count > 2 {
		depth = 2
	}
	if err := e.header(img.Rect, depth, 3); err != nil {
		return err
	}
	var table [12]byte
	for i := range p.count {
		copy(table[3*i:], p.colors[i][:3])
	}
	if err := e.chunk("PLTE", table[:3*p.count]); err != nil {
		return err
	}
	width := img.Rect.Dx()
	size := 1 + (width*int(depth)+7)/8
	if cap(e.mem) < size {
		e.mem = make([]byte, size)
	}
	row := e.mem[:size]
	row[0] = 0 // 索引行不滤波，相邻相同行直接复用打包结果。
	var previous []byte
	for y := range img.Rect.Dy() {
		src := img.Pix[y*img.Stride:][:width*4]
		if !bytes.Equal(previous, src) {
			if !p.pack(row[1:], src, depth) {
				return errPNGPaletteColorMissing
			}
			previous = src
		}
		if _, err := e.zw.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// 索引从高位开始排列，最后一个字节的未用低位补零。
func (p *pngPalette) pack(dst, src []byte, depth byte) bool {
	clear(dst)
	shift := byte(8)
	for len(src) > 0 {
		pixel := binary.LittleEndian.Uint32(src[:4])
		src = src[4:]
		shift -= depth
		if pixel != p.packed[0] {
			index := 1
			for index < p.count && pixel != p.packed[index] {
				index++
			}
			if index == p.count {
				return false
			}
			dst[0] |= byte(index) << shift
		}
		if shift == 0 {
			dst = dst[1:]
			shift = 8
		}
	}
	return true
}

// compactPNGPalette 为大面积少色页面构建无损调色板；灰度页沿用灰度编码。
// 先抽样排除常见的复杂图片，再逐像素确认颜色和不透明度，不能只依赖抽样。
func compactPNGPalette(img *image.RGBA) *pngPalette {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	if width < 64 || height < 64 {
		return nil
	}
	result := new(pngPalette)

	// 页面中心通常是大面积背景，放在首位可加快逐像素索引。
	center := (height/2)*img.Stride + (width/2)*4
	if !result.add(binary.LittleEndian.Uint32(img.Pix[center : center+4])) {
		return nil
	}
	first := result.packed[0]
	colored := !isGrayPixel(first)
	for y := 0; y < height; y += max(height/16, 1) {
		row := img.Pix[y*img.Stride:][:width*4]
		for x := 0; x < width; x += max(width/16, 1) {
			pixel := binary.LittleEndian.Uint32(row[4*x:])
			if !result.add(pixel) {
				return nil
			}
			colored = colored || !isGrayPixel(pixel)
		}
	}
	var previous []byte
	for y := range height {
		row := img.Pix[y*img.Stride:][:width*4]
		if bytes.Equal(previous, row) {
			continue
		}
		previous = row
		for x := range width {
			pixel := binary.LittleEndian.Uint32(row[4*x:])
			if pixel == first {
				continue
			}
			colored = colored || !isGrayPixel(pixel)
			if !result.add(pixel) {
				return nil
			}
		}
	}
	if !colored {
		return nil
	}
	return result
}
