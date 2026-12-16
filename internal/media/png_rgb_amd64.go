//go:build !purego

package media

import (
	"image"
	"io"

	"golang.org/x/sys/cpu"
)

// 仅处理常用尺寸的不透明页面，限制行缓冲大小及滤波评分的累加范围。
func supportsFastPNG(img *image.RGBA) bool {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	return cpu.X86.HasAVX2 && cpu.X86.HasSSSE3 && w >= 256 && w <= 16384 && h >= 64 && h <= 1<<20
}

//go:noescape
func packRGB(dst, src *byte, pixels int)

//go:noescape
func scorePNG(cur, prev, sub, up, avg, paeth *byte, n, bpp int, scores *[5]uint64)

// 灰度和 RGB 共用压缩器、行缓冲与 IDAT 分块。
func encodeOpaquePNG(w io.Writer, img *image.RGBA, level int, gray, repeatedRows bool) error {
	if repeatedRows && pngHasDominantColor(img) && hasRepeatedRows(img) {
		return encodeRepeatedPNG(w, img, gray)
	}
	return encodeZlibPNG(w, level, func(e *pngStream) error {
		bpp, err := e.opaqueHeader(img.Rect, gray)
		if err != nil {
			return err
		}
		return e.rows(img, bpp)
	})
}

func (e *pngStream) opaqueHeader(rect image.Rectangle, gray bool) (int, error) {
	if gray {
		return 1, e.header(rect, 8, 0)
	}
	return 3, e.header(rect, 8, 2)
}

func (e *pngStream) rows(img *image.RGBA, bpp int) error {
	width := img.Rect.Dx()
	n := width * bpp
	rows := e.prepareRows(n)
	for y := range img.Rect.Dy() {
		src := img.Pix[y*img.Stride:][:width*4]
		if _, err := e.zw.Write(filterRGBRow(src, width, bpp, &rows)); err != nil {
			return err
		}
	}
	return nil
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

func filterRGBRow(src []byte, width, bpp int, rows *[6][]byte) []byte {
	n := width * bpp
	cur := rows[0][3:]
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
