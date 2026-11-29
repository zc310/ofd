package webpcodec

import (
	"errors"
	"image"
	"image/draw"
	"io"
)

// MaxDimension 是有损 WebP（VP8）支持的最大单边像素数。
const MaxDimension = 16383

const webpQuality = 90

var (
	errEmptyWebP = errors.New("WebP 图像为空")
	// ErrDimensions 表示页面不能编码为有损 WebP 的尺寸。
	ErrDimensions = errors.New("WebP 图像宽高必须在 1 到 16383 像素之间")
)

// Encode 以固定质量 90 编码静态有损 WebP，并保留透明通道。
func Encode(w io.Writer, img image.Image) error {
	if img == nil {
		return errEmptyWebP
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width < 1 || height < 1 || width > MaxDimension || height > MaxDimension {
		return ErrDimensions
	}

	// RGBA 的颜色已经预乘 alpha；编码器需要未预乘的 NRGBA。
	pixels := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(pixels, pixels.Bounds(), img, bounds.Min, draw.Src)
	data, err := encodeWebPPixels(pixels)
	if err != nil {
		return err
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
