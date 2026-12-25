// Package thumb 提供缩略图来源图片的解码、ZIP 首图提取和长边缩放。
package thumb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // 缩略图支持 GIF，解码后取第一帧。
	_ "image/jpeg" // 缩略图支持 JPEG。
	_ "image/png"  // 缩略图支持 PNG。
	"io"
	"os"

	_ "github.com/dkrisman/gobig2" // 缩略图支持 JBIG2。
	_ "github.com/kovidgoyal/jxl"  // 缩略图支持 JPEG XL。
	_ "golang.org/x/image/bmp"     // 缩略图支持 BMP。
	_ "golang.org/x/image/tiff"    // 缩略图支持 TIFF，解码后取第一页。
	_ "golang.org/x/image/webp"    // 缩略图支持 WebP。
)

// DefaultMaxImageBytes 是单张图片输入允许的最大字节数。
const DefaultMaxImageBytes int64 = 512 << 20

var (
	// ErrEmptyImageInput 表示图片输入为空。
	ErrEmptyImageInput = errors.New("图片输入为空")
	// ErrEmptyImagePath 表示图片文件路径为空。
	ErrEmptyImagePath = errors.New("图片文件路径为空")
	// ErrEmptyImageData 表示图片数据为空。
	ErrEmptyImageData = errors.New("图片数据为空")
	// ErrEmptyImageReader 表示图片读取器为空。
	ErrEmptyImageReader = errors.New("图片读取器为空")
	// ErrUnsupportedImageInput 表示图片输入类型不受支持。
	ErrUnsupportedImageInput = errors.New("不支持的图片输入类型")
	// ErrImageInputTooLarge 表示图片输入超过大小限制。
	ErrImageInputTooLarge = errors.New("图片输入超过大小限制")
)

// DecodeOptions 配置单张图片解码。
type DecodeOptions struct {
	// MaxPixels 是允许解码的最大像素数，0 表示使用 DefaultMaxImagePixels。
	MaxPixels int64
}

// DecodeImage 解码单张栅格图片，并在完整解码前检查像素预算。
// input 可以是文件路径、[]byte 或 io.Reader；取消时返回 ctx.Err()。
func DecodeImage(ctx context.Context, input any, options ...DecodeOptions) (image.Image, error) {
	if len(options) > 1 {
		return nil, ErrTooManyExtractOptions
	}
	var config DecodeOptions
	if len(options) == 1 {
		config = options[0]
	}
	if config.MaxPixels < 0 {
		return nil, ErrNegativeExtractLimit
	}
	if config.MaxPixels == 0 {
		config.MaxPixels = DefaultMaxImagePixels
	}
	switch value := input.(type) {
	case nil:
		return nil, ErrEmptyImageInput
	case string:
		if value == "" {
			return nil, ErrEmptyImagePath
		}
		return decodeImageFile(ctx, value, config.MaxPixels)
	case []byte:
		if len(value) == 0 {
			return nil, ErrEmptyImageData
		}
		return decodeImageBytes(ctx, value, config.MaxPixels)
	case io.Reader:
		if value == nil {
			return nil, ErrEmptyImageReader
		}
		data, err := io.ReadAll(io.LimitReader(value, DefaultMaxImageBytes+1))
		if err != nil {
			return nil, fmt.Errorf("读取图片失败: %w", err)
		}
		if int64(len(data)) > DefaultMaxImageBytes {
			return nil, ErrImageInputTooLarge
		}
		if len(data) == 0 {
			return nil, ErrEmptyImageData
		}
		return decodeImageBytes(ctx, data, config.MaxPixels)
	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedImageInput, input)
	}
}

func decodeImageBytes(ctx context.Context, data []byte, maxPixels int64) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	imageConfig, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取图片尺寸失败: %w", err)
	}
	if err := checkImageConfig(imageConfig, maxPixels); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return img, nil
}

func decodeImageFile(ctx context.Context, path string, maxPixels int64) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("打开图片失败: %w", err)
	}
	img, err := decodeImageFileContent(ctx, file, maxPixels)
	closeErr := file.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, fmt.Errorf("关闭图片失败: %w", closeErr)
	}
	return img, nil
}

func decodeImageFileContent(ctx context.Context, file *os.File, maxPixels int64) (image.Image, error) {
	imageConfig, _, err := image.DecodeConfig(file)
	if err != nil {
		return nil, fmt.Errorf("读取图片尺寸失败: %w", err)
	}
	if err := checkImageConfig(imageConfig, maxPixels); err != nil {
		return nil, err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("重新读取图片失败: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(file)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return decoded, nil
}

func checkImageConfig(config image.Config, maxPixels int64) error {
	if config.Width <= 0 || config.Height <= 0 {
		return ErrInvalidImageDimensions
	}
	if int64(config.Width) > maxPixels/int64(config.Height) {
		return fmt.Errorf("%w: %d×%d > %d", ErrImageTooLarge, config.Width, config.Height, maxPixels)
	}
	return nil
}
