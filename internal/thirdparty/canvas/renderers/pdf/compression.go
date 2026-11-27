package pdf

import (
	"io"
	"sync"

	"github.com/klauspost/compress/zlib"
	"github.com/valyala/bytebufferpool"
)

// 按压缩级别复用编码器，避免批量转换反复分配压缩窗口；空闲实例可随 GC 回收。
// 正在使用的编码器由单个 PDF 独占；归还时解除对输出缓冲区的引用。
var (
	defaultFlateWriters sync.Pool           //nolint:gochecknoglobals // 进程级压缩器池供不同 PDF 复用。
	fastFlateWriters    sync.Pool           //nolint:gochecknoglobals // 低压缩级别单独复用，避免状态混用。
	flateBuffers        bytebufferpool.Pool //nolint:gochecknoglobals // PDF 压缩流独立统计容量分布。
)

// 单个缓冲区最多保留 1 MiB；容量校准尚未触发时也不保留超大流。
const flateBufferLimit = 1 << 20

func releaseFlateBuffer(buffer *bytebufferpool.ByteBuffer) {
	if cap(buffer.B) <= flateBufferLimit {
		flateBuffers.Put(buffer)
	}
}

func flateWriterPool(level int) *sync.Pool {
	switch level {
	case zlib.DefaultCompression:
		return &defaultFlateWriters
	case zlib.BestSpeed:
		return &fastFlateWriters
	default:
		return nil
	}
}

func acquireFlateWriter(output io.Writer, level int) *zlib.Writer {
	if pool := flateWriterPool(level); pool != nil {
		if writer, ok := pool.Get().(*zlib.Writer); ok {
			writer.Reset(output)
			return writer
		}
	}
	writer, _ := zlib.NewWriterLevel(output, level)
	return writer
}

func releaseFlateWriter(writer *zlib.Writer, level int) {
	if writer == nil {
		return
	}
	writer.Reset(io.Discard)
	if pool := flateWriterPool(level); pool != nil {
		pool.Put(writer)
	}
}
