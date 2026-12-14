//go:build !purego

package media

import (
	"bufio"
	"encoding/binary"
	"hash/crc32"
	"image"
	"io"
	"sync"

	"github.com/klauspost/compress/zlib"
	"golang.org/x/sys/cpu"
)

// 仅处理常用尺寸的不透明页面，限制行缓冲大小及滤波评分的累加范围。
func tryOpaqueRGB(out io.Writer, img *image.RGBA, level int) (bool, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 || w < 256 || w > 16384 || h < 64 || h > 1<<20 || !img.Opaque() {
		return false, nil
	}
	if level == 0 {
		level = 6 // wpng 默认压缩级别，zlib 的 0 则表示不压缩。
	}
	return true, encodeOpaqueRGB(out, img, level)
}

//go:noescape
func packRGB(dst, src *byte, pixels int)

//go:noescape
func scoreRGB(cur, prev, sub, up, avg, paeth *byte, n int, scores *[5]uint64)

type rgbEncoder struct {
	out   io.Writer
	buf   *bufio.Writer
	zw    *zlib.Writer
	level int
	mem   []byte
	tmp   [8]byte
}

var rgbEncoders sync.Pool //nolint:gochecknoglobals // 跨页复用压缩器和行缓冲，每次编码独占一个实例。

// 与 wpng 保持相同的 RGB8、zlib 级别、逐行写入及 IDAT 分块。
func encodeOpaqueRGB(w io.Writer, img *image.RGBA, level int) error {
	e, _ := rgbEncoders.Get().(*rgbEncoder)
	if e == nil {
		e = new(rgbEncoder)
		e.buf = bufio.NewWriterSize(e, 32<<10)
	} else {
		e.buf.Reset(e)
	}
	// Reset 保留原压缩级别，切换级别时只重建压缩器。
	if e.level != level {
		var err error
		e.zw, err = zlib.NewWriterLevel(e.buf, level)
		if err != nil {
			return err
		}
		e.level = level
	} else {
		e.zw.Reset(e.buf)
	}
	e.out = w
	defer func() {
		e.out = nil
		rgbEncoders.Put(e)
	}()
	if _, err := io.WriteString(w, "\x89PNG\r\n\x1a\n"); err != nil {
		return err
	}
	var header [13]byte
	binary.BigEndian.PutUint32(header[:4], uint32(img.Rect.Dx()))
	binary.BigEndian.PutUint32(header[4:8], uint32(img.Rect.Dy()))
	header[8], header[9] = 8, 2
	if err := e.chunk("IHDR", header[:]); err != nil {
		return err
	}
	if err := e.rows(img); err != nil {
		return err
	}
	if err := e.zw.Close(); err != nil {
		return err
	}
	if err := e.buf.Flush(); err != nil {
		return err
	}
	return e.chunk("IEND", nil)
}

func (e *rgbEncoder) Write(p []byte) (int, error) {
	if err := e.chunk("IDAT", p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (e *rgbEncoder) chunk(kind string, data []byte) error {
	binary.BigEndian.PutUint32(e.tmp[:4], uint32(len(data)))
	copy(e.tmp[4:], kind)
	checksum := crc32.Update(crc32.ChecksumIEEE(e.tmp[4:]), crc32.IEEETable, data)
	if _, err := e.out.Write(e.tmp[:]); err != nil {
		return err
	}
	if len(data) > 0 {
		if _, err := e.out.Write(data); err != nil {
			return err
		}
	}
	binary.BigEndian.PutUint32(e.tmp[:4], checksum)
	_, err := e.out.Write(e.tmp[:4])
	return err
}

func (e *rgbEncoder) rows(img *image.RGBA) error {
	width := img.Rect.Dx()
	n := width * 3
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
	for y := range img.Rect.Dy() {
		src := img.Pix[y*img.Stride:][:width*4]
		cur := rows[0][3:]
		packRGB(&cur[0], &src[0], width&^3)
		for x := width &^ 3; x < width; x++ {
			copy(cur[3*x:3*x+3], src[4*x:4*x+3])
		}
		var scores [5]uint64
		scoreRGB(&cur[0], &rows[5][3], &rows[1][3], &rows[2][3], &rows[3][3], &rows[4][3], n, &scores)
		// 只在严格更小时替换，保持 wpng 的平分优先级。
		best := 2
		for _, k := range [...]int{4, 0, 1, 3} {
			if scores[k] < scores[best] {
				best = k
			}
		}
		rows[best][2] = byte(best)
		if _, err := e.zw.Write(rows[best][2 : 3+n]); err != nil {
			return err
		}
		rows[0], rows[5] = rows[5], rows[0]
	}
	return nil
}
