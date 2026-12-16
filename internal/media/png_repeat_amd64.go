//go:build !purego

package media

import (
	"bytes"
	"encoding/binary"
	"hash/adler32"
	"image"
	"io"
	"sync"

	"github.com/klauspost/compress/flate"
)

const repeatedBlockRows = 64

type repeatedPNGEncoder struct {
	pngStream

	raw        *flate.Writer
	sum        uint32
	rowBytes   int
	row        []byte
	template   []byte
	compressed []byte
}

var repeatedPNGEncoders sync.Pool //nolint:gochecknoglobals // 每次编码独占一个压缩器和行缓冲。

// encodeRepeatedPNG 对不透明页面使用 None 行滤波，并对相同相邻行直接复用 DEFLATE 块。
func encodeRepeatedPNG(w io.Writer, img *image.RGBA, gray bool) error {
	e, _ := repeatedPNGEncoders.Get().(*repeatedPNGEncoder)
	if e == nil {
		e = new(repeatedPNGEncoder)
	}
	e.reset(w)
	defer func() {
		e.out = nil
		repeatedPNGEncoders.Put(e)
	}()

	bpp, err := e.opaqueHeader(img.Rect, gray)
	if err != nil {
		return err
	}
	// RFC 1950：32 KiB 窗口、DEFLATE 和默认压缩级别标记。
	if _, err := e.buf.Write([]byte{0x78, 0x9c}); err != nil {
		return err
	}
	if e.raw == nil {
		var err error
		e.raw, err = flate.NewWriter(e.buf, defaultPNGLevel)
		if err != nil {
			return err
		}
	} else {
		e.raw.Reset(e.buf)
	}
	e.sum = 1
	if err := e.rowsWithRepeats(img, bpp); err != nil {
		return err
	}
	if err := e.raw.Close(); err != nil {
		return err
	}
	var checksum [4]byte
	binary.BigEndian.PutUint32(checksum[:], e.sum)
	if _, err := e.buf.Write(checksum[:]); err != nil {
		return err
	}
	return e.finish()
}

const adlerMod = 65521

// repeatedAdler 计算连续拼接 count 份相同行后的 Adler-32。
// 设单行字节和 S、按位置加权的部分和 T，连续 count 行时 B 增加
// count*(size*A+T) + size*S*count*(count-1)/2，可按等差数列一次求和。
func repeatedAdler(sum uint32, row []byte, count int) uint32 {
	a, b := uint64(sum&0xffff), uint64(sum>>16)
	size := uint64(len(row)) % adlerMod
	part := adler32.Checksum(row)
	s := (uint64(part&0xffff) + adlerMod - 1) % adlerMod
	t := (uint64(part>>16) + adlerMod - size) % adlerMod
	k := uint64(count) % adlerMod
	tri := k * ((uint64(count) + adlerMod - 1) % adlerMod) % adlerMod * ((adlerMod + 1) / 2) % adlerMod
	b = (b + k*((size*a+t)%adlerMod) + (size*s%adlerMod)*tri) % adlerMod
	a = (a + k*s) % adlerMod
	return uint32(b)<<16 | uint32(a)
}

// 单行校验和从 A=1 开始，拼接时补上前缀对每个字节的贡献。
func appendAdler(sum uint32, row []byte) uint32 {
	part := adler32.Checksum(row)
	offset := (sum&0xffff + adlerMod - 1) % adlerMod
	a := (offset + part&0xffff) % adlerMod
	b := (uint64(sum>>16) + uint64(part>>16) + uint64(offset)*uint64(len(row))) % adlerMod
	return uint32(b)<<16 | a
}

func (e *repeatedPNGEncoder) prepareRawRow(n int) []byte {
	// packRGB 每次写 16 字节并前进 12 字节，尾部预留 4 字节余量。
	if cap(e.row) < n+5 {
		e.row = make([]byte, n+5)
	} else {
		e.row = e.row[:n+5]
	}
	row := e.row[:n+1]
	row[0] = 0 // None 滤波：保留同色背景的连续字节与长匹配。
	return row
}

func packOpaqueRow(row, src []byte, width, bpp int) {
	if bpp == 1 {
		for x := range width {
			row[1+x] = src[4*x]
		}
		return
	}
	packRGB(&row[1], &src[0], width&^3)
	for x := width &^ 3; x < width; x++ {
		copy(row[1+3*x:1+3*x+3], src[4*x:4*x+3])
	}
}

func (e *repeatedPNGEncoder) prepareRepeatedRow(row []byte) {
	if e.rowBytes == len(row) && bytes.Equal(e.template, row) {
		return
	}
	if cap(e.template) < len(row) {
		e.template = make([]byte, len(row))
	} else {
		e.template = e.template[:len(row)]
	}
	copy(e.template, row)
	e.compressed = e.compressed[:0]
	e.rowBytes = len(row)
}

func (e *repeatedPNGEncoder) writeRepeats(count int, row []byte) error {
	if count == 0 {
		return nil
	}
	e.prepareRepeatedRow(row)
	e.sum = repeatedAdler(e.sum, row, count)
	blocks := count / repeatedBlockRows
	if blocks > 0 {
		if err := e.raw.Flush(); err != nil {
			return err
		}
		if len(e.compressed) == 0 {
			var buffer bytes.Buffer
			e.raw.Reset(&buffer)
			for range repeatedBlockRows {
				if _, err := e.raw.Write(e.template); err != nil {
					return err
				}
			}
			// Flush 写出非终止块并对齐字节；不能 Close，否则会结束整个流。
			if err := e.raw.Flush(); err != nil {
				return err
			}
			e.compressed = append(e.compressed[:0], buffer.Bytes()...)
		}
		for range blocks {
			if _, err := e.buf.Write(e.compressed); err != nil {
				return err
			}
		}
		// 模板是独立压缩的；后续数据也必须清空字典，避免引用不一致。
		e.raw.Reset(e.buf)
	}
	for range count % repeatedBlockRows {
		if _, err := e.raw.Write(e.template); err != nil {
			return err
		}
	}
	return nil
}

func (e *repeatedPNGEncoder) rowsWithRepeats(img *image.RGBA, bpp int) error {
	width := img.Rect.Dx()
	row := e.prepareRawRow(width * bpp)
	var previous []byte
	repeats := 0
	for y := range img.Rect.Dy() {
		src := img.Pix[y*img.Stride:][:width*4]
		if previous != nil && bytes.Equal(previous, src) {
			repeats++
			continue
		}
		if err := e.writeRepeats(repeats, row); err != nil {
			return err
		}
		repeats = 0
		previous = src
		packOpaqueRow(row, src, width, bpp)
		e.sum = appendAdler(e.sum, row)
		if _, err := e.raw.Write(row); err != nil {
			return err
		}
	}
	return e.writeRepeats(repeats, row)
}
