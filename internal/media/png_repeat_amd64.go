//go:build !purego

package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"sync"

	"github.com/klauspost/compress/flate"
)

const (
	repeatedBlockRows = 32
	compactPNGLevel   = 4
)

type pngRowMode uint8

const (
	standardRows pngRowMode = iota
	compactRows
	compactNoneRows
)

type repeatedPNGEncoder struct {
	pngStream

	raw           *flate.Writer
	sum           uint32
	up            []byte
	blockRowBytes int
	compressed    []byte
}

var repeatedPNGEncoders sync.Pool //nolint:gochecknoglobals // 每次编码独占一个压缩器和行缓冲。

// encodeRepeatedPNG 对大面积同色页面使用 None 滤波，重复行使用 Up。
func encodeRepeatedPNG(w io.Writer, img *image.RGBA, gray bool) error {
	return encodeRawPNG(w, img, gray, compactPNGLevel, compactNoneRows)
}

func encodeRawPNG(w io.Writer, img *image.RGBA, gray bool, level int, mode pngRowMode) error {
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
	if level == 0 {
		level = defaultPNGLevel
	}
	// RFC 1950：32 KiB 窗口，FLEVEL 和 FCHECK 与 zlib.Writer 一致。
	flags := [...]byte{1: 0x01, 2: 0x5e, 3: 0x5e, 4: 0x5e, 5: 0x5e, 6: 0x9c, 7: 0xda, 8: 0xda, 9: 0xda}
	if _, err := e.buf.Write([]byte{0x78, flags[level]}); err != nil {
		return err
	}
	if e.raw == nil || e.level != level {
		e.raw, err = flate.NewWriter(e.buf, level)
		if err != nil {
			return err
		}
		e.level = level
	} else {
		e.raw.Reset(e.buf)
	}
	e.sum = 1
	if err := e.rows(img, bpp, mode); err != nil {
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

// 重复行使用 Up 滤波，只有首字节 2 非零。第 i 行使 B 增加
// rowBytes*(A+2*i)，对所有重复行一次求和。
func repeatedAdler(sum uint32, rowBytes, count int) uint32 {
	a, b := uint64(sum&0xffff), uint64(sum>>16)
	k := uint64(count) % adlerMod
	b = (b + uint64(rowBytes)*k*(a+k+1)) % adlerMod
	a = (a + 2*k) % adlerMod
	return uint32(b)<<16 | uint32(a)
}

func (e *repeatedPNGEncoder) writeRepeats(count, rowBytes int, compact bool) error {
	if cap(e.up) < rowBytes {
		e.up = make([]byte, rowBytes)
		e.up[0] = 2
	}
	up := e.up[:rowBytes]
	e.sum = repeatedAdler(e.sum, len(up), count)
	if compact && count >= repeatedBlockRows {
		if err := e.raw.Flush(); err != nil {
			return err
		}
		// 每个 Up 块仅依赖行字节数，与颜色和上一行内容无关。
		// 用更高压缩级别生成一次，后续页面只保留一个已压缩的块。
		if e.blockRowBytes != len(up) {
			var buffer bytes.Buffer
			blockWriter, err := flate.NewWriter(&buffer, 7)
			if err != nil {
				return err
			}
			for range repeatedBlockRows {
				if _, err := blockWriter.Write(up); err != nil {
					return err
				}
			}
			// Flush 写出非终止块并对齐字节；不能 Close，否则会结束整个流。
			if err := blockWriter.Flush(); err != nil {
				return err
			}
			e.compressed = append(e.compressed[:0], buffer.Bytes()...)
			e.blockRowBytes = len(up)
		}
		for range count / repeatedBlockRows {
			if _, err := e.buf.Write(e.compressed); err != nil {
				return err
			}
		}
		// 模板是独立压缩的；后续数据也必须清空字典，避免引用不一致。
		e.raw.Reset(e.buf)
		count %= repeatedBlockRows
	}
	for range count {
		if _, err := e.raw.Write(up); err != nil {
			return err
		}
	}
	return nil
}
