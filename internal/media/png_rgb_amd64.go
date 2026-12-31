//go:build !purego

package media

import (
	"bytes"
	"image"
	"io"

	"golang.org/x/sys/cpu"
)

// 仅处理常用尺寸的不透明页面，限制行缓冲大小及滤波评分的累加范围。
func supportsFastPNG(img *image.RGBA) bool {
	return supportsFastPNGSize(img.Rect.Dx(), img.Rect.Dy())
}

func supportsFastPNGSize(w, h int) bool {
	return cpu.X86.HasAVX2 && cpu.X86.HasSSSE3 && w >= 256 && w <= 16384 && h >= 64 && h <= 1<<20
}

func supportsFastPNGGray(img *image.Gray) bool {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if !supportsFastPNGSize(w, h) || img.Stride < w || len(img.Pix) < w {
		return false
	}
	return h-1 <= (len(img.Pix)-w)/img.Stride
}

func encodeOpaqueGrayPNG(w io.Writer, img *image.Gray, level int) error {
	return encodeRawGrayPNG(w, img, level, standardRows)
}

//go:noescape
func packRGB(dst, src *byte, pixels int)

//go:noescape
func opaqueRows(src *byte, width, stride, height int) bool

//go:noescape
func scorePNG(cur, prev, sub, up, avg, paeth *byte, n, bpp int, scores *[5]uint64)

// 灰度和 RGB 共用压缩器、行缓冲与 IDAT 分块。
func encodeOpaquePNG(w io.Writer, img *image.RGBA, level int, gray, compact bool) error {
	if compact {
		if pngHasDominantColor(img) && hasRepeatedRows(img) {
			return encodeRepeatedPNG(w, img, gray)
		}
		level = compactPNGLevel
		if hasLightPNGTexture(img) {
			level = defaultPNGLevel
		}
		return encodeRawPNG(w, img, gray, level, compactRows)
	}
	return encodeRawPNG(w, img, gray, level, standardRows)
}

func (e *pngStream) opaqueHeader(rect image.Rectangle, gray bool) (int, error) {
	if gray {
		return 1, e.header(rect, 8, 0)
	}
	return 3, e.header(rect, 8, 2)
}

func (e *repeatedPNGEncoder) rows(img *image.RGBA, bpp int, mode pngRowMode) error {
	width := img.Rect.Dx()
	n := width * bpp
	rows := e.prepareRows(n)
	for y := 0; y < img.Rect.Dy(); {
		src := img.Pix[y*img.Stride:][:width*4]
		var row []byte
		if mode == compactNoneRows {
			row = rows[0][:n+1]
			packOpaqueRow(row[1:], src, width, bpp)
		} else {
			row = filterRGBRow(src, width, bpp, &rows)
		}
		e.sum = appendAdlerAVX2(e.sum, row)
		if _, err := e.raw.Write(row); err != nil {
			return err
		}
		y++
		start := y
		for y < img.Rect.Dy() && bytes.Equal(src, img.Pix[y*img.Stride:][:width*4]) {
			y++
		}
		if y == start {
			continue
		}
		// 相同行的 Up 评分为零且平分时优先，保留原始行供下一行滤波。
		if err := e.writeRepeats(y-start, n+1, mode != standardRows); err != nil {
			return err
		}
	}
	return nil
}

//go:noescape
func adlerBlock(p *byte, n int) (s, t uint32)

// 每块最多 5536 字节（Adler-32 的 5552 字节安全上限向下对齐），
// 即使输入全为 255，计入前缀后的部分和也不会溢出 uint32。
func appendAdlerAVX2(sum uint32, row []byte) uint32 {
	a, b := sum&0xffff, sum>>16
	for len(row) >= 32 {
		n := min(len(row)&^31, 5536)
		s, t := adlerBlock(&row[0], n)
		b = (b + uint32(n)*a + t) % adlerMod
		a = (a + s) % adlerMod
		row = row[n:]
	}
	for _, v := range row {
		a += uint32(v)
		b += a
	}
	return (b%adlerMod)<<16 | (a % adlerMod)
}

func (e *pngStream) prepareRows(n int) [6][]byte {
	// 左侧三个零字节代表行首的左邻像素，右侧留出向量读写的尾部空间。
	stride := n + 3 + 32
	if cap(e.mem) < 6*stride {
		e.mem = make([]byte, 6*stride)
	}
	var rows [6][]byte
	for i := range rows {
		rows[i] = e.mem[i*stride : (i+1)*stride]
		clear(rows[i][:3])
	}
	clear(rows[5])
	return rows
}

// packRGB 每次写 16 字节并前进 12 字节，行尾使用 prepareRows 预留的空间。
func packOpaqueRow(cur, src []byte, width, bpp int) {
	if bpp == 1 {
		for x := range width {
			cur[x] = src[4*x]
		}
	} else {
		packRGB(&cur[0], &src[0], width&^3)
		for x := width &^ 3; x < width; x++ {
			copy(cur[3*x:3*x+3], src[4*x:4*x+3])
		}
	}
}

func filterRGBRow(src []byte, width, bpp int, rows *[6][]byte) []byte {
	n := width * bpp
	cur := rows[0][3:]
	packOpaqueRow(cur, src, width, bpp)
	return filterPNGRow(cur, n, bpp, rows)
}

func filterGrayRow(src []byte, rows *[6][]byte) []byte {
	n := len(src)
	cur := rows[0][3:]
	copy(cur[:n], src)
	return filterPNGRow(cur, n, 1, rows)
}

func filterPNGRow(cur []byte, n, bpp int, rows *[6][]byte) []byte {
	var scores [5]uint64
	scorePNG(&cur[0], &rows[5][3], &rows[1][3], &rows[2][3], &rows[3][3], &rows[4][3], n, bpp, &scores)
	// 只在严格更小时替换，保持 wpng 的平分优先级。
	best := 2
	for _, k := range [...]int{4, 0, 1, 3} {
		if scores[k] < scores[best] {
			best = k
		}
	}
	rows[best][2] = byte(best)
	filtered := rows[best][2 : 3+n]
	rows[0], rows[5] = rows[5], rows[0]
	return filtered
}
