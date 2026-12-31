package media

import (
	"image"
	"io"
	"sync"

	wpng "github.com/woozymasta/png"
)

var pngEncoderBuffers sync.Pool

type encoderBufferPool struct {
	pool *sync.Pool
}

func (p encoderBufferPool) Get() *wpng.EncoderBuffer {
	if buffer := p.pool.Get(); buffer != nil {
		return buffer.(*wpng.EncoderBuffer)
	}
	return new(wpng.EncoderBuffer)
}

func (p encoderBufferPool) Put(buffer *wpng.EncoderBuffer) {
	p.pool.Put(buffer)
}

// EncodePNG 使用默认压缩级别和池化的 PNG 编码缓冲区写出图像。
func EncodePNG(w io.Writer, img image.Image) error {
	return encodePNG(w, img, wpng.DefaultCompression, false)
}

// EncodePNGLevel 使用指定压缩级别和池化缓冲区写出图像。
func EncodePNGLevel(w io.Writer, img image.Image, level int) error {
	return encodePNG(w, img, wpng.CompressionLevel(level), false)
}

// EncodePNGCompact 为默认压缩路径选择紧凑无损编码：按需使用索引色和重复行复用，
// 按行内容选择压缩级别。重复行复用仅在 amd64 AVX2/SSSE3 快速路径支持的
// 尺寸范围内启用，其他情况使用通用编码路径。
func EncodePNGCompact(w io.Writer, img image.Image) error {
	return encodePNG(w, img, wpng.DefaultCompression, true)
}

func encodePNG(w io.Writer, img image.Image, level wpng.CompressionLevel, compact bool) error {
	if level >= 0 && level <= 9 {
		switch value := img.(type) {
		case *image.Gray:
			if supportsFastPNGGray(value) {
				return encodeOpaqueGrayPNG(w, value, int(level))
			}
		case *image.RGBA:
			return encodeRGBA(w, value, level, compact)
		}
	}
	encoder := wpng.Encoder{
		CompressionLevel: level,
		BufferPool:       encoderBufferPool{pool: &pngEncoderBuffers},
	}
	return encoder.Encode(w, img)
}

func encodeRGBA(w io.Writer, rgba *image.RGBA, level wpng.CompressionLevel, compact bool) error {
	// 级别 1 优先速度，不额外扫描少色页面。
	if level != 1 {
		if palette := compactPNGPalette(rgba); palette != nil {
			return encodeZlibPNG(w, int(level), func(e *pngStream) error {
				return palette.writeImage(e, rgba)
			})
		}
	}
	fast := supportsFastPNG(rgba)
	gray, opaque := classifyRGBA(rgba, fast)
	if fast && opaque {
		return encodeOpaquePNG(w, rgba, int(level), gray, compact)
	}
	var img image.Image = rgba
	if gray {
		img = extractGray(rgba)
	}
	encoder := wpng.Encoder{
		CompressionLevel: level,
		BufferPool:       encoderBufferPool{pool: &pngEncoderBuffers},
	}
	return encoder.Encode(w, img)
}
