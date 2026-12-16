package media

import (
	"bufio"
	"encoding/binary"
	"hash/crc32"
	"image"
	"io"
	"sync"

	"github.com/klauspost/compress/zlib"
)

const defaultPNGLevel = 6 // 与 wpng.DefaultCompression 一致，zlib 的 0 表示不压缩。

type pngStream struct {
	out   io.Writer
	buf   *bufio.Writer
	zw    *zlib.Writer
	level int
	mem   []byte
	tmp   [8]byte
}

var pngStreams sync.Pool //nolint:gochecknoglobals // 跨页复用压缩器和行缓冲，每次编码独占一个实例。

func (e *pngStream) reset(w io.Writer) {
	e.out = w
	if e.buf == nil {
		e.buf = bufio.NewWriterSize(e, 32<<10)
	} else {
		e.buf.Reset(e)
	}
}

func encodeZlibPNG(w io.Writer, level int, writeImage func(*pngStream) error) error {
	if level == 0 {
		level = defaultPNGLevel
	}
	e, _ := pngStreams.Get().(*pngStream)
	if e == nil {
		e = new(pngStream)
	}
	e.reset(w)
	defer func() {
		// 出错时保留压缩器；下次同级别调用会通过 Reset 清理流状态，切换级别则重建。
		e.out = nil
		pngStreams.Put(e)
	}()
	// Reset 保留原压缩级别，切换级别时只重建压缩器。
	if e.level != level {
		zw, err := zlib.NewWriterLevel(e.buf, level)
		if err != nil {
			return err
		}
		e.zw = zw
		e.level = level
	} else {
		e.zw.Reset(e.buf)
	}
	if err := writeImage(e); err != nil {
		return err
	}
	if err := e.zw.Close(); err != nil {
		return err
	}
	return e.finish()
}

func (e *pngStream) header(rect image.Rectangle, depth, typ byte) error {
	if _, err := io.WriteString(e.out, "\x89PNG\r\n\x1a\n"); err != nil {
		return err
	}
	var header [13]byte
	binary.BigEndian.PutUint32(header[:4], uint32(rect.Dx()))
	binary.BigEndian.PutUint32(header[4:8], uint32(rect.Dy()))
	header[8], header[9] = depth, typ
	return e.chunk("IHDR", header[:])
}

func (e *pngStream) finish() error {
	if err := e.buf.Flush(); err != nil {
		return err
	}
	return e.chunk("IEND", nil)
}

func (e *pngStream) Write(p []byte) (int, error) {
	if err := e.chunk("IDAT", p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (e *pngStream) chunk(kind string, data []byte) error {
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
