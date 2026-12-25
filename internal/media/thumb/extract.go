package thumb

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"path/filepath"
	"strings"

	"github.com/zc310/ofd/internal/container"
)

const (
	// DefaultMaxImagePixels 是 ZIP 源图片的默认像素上限（8192×8192）。
	DefaultMaxImagePixels int64 = 8192 * 8192
	// DefaultMaxImageEntryBytes 是 ZIP 图片条目的默认解压上限。
	DefaultMaxImageEntryBytes = container.DefaultMaxEntryBytes
)

var (
	// ErrTooManyExtractOptions 表示传入了多组 ExtractOptions。
	ErrTooManyExtractOptions = errors.New("最多传入一组 ExtractOptions")
	// ErrNegativeExtractLimit 表示图片提取限制为负数。
	ErrNegativeExtractLimit = errors.New("图片提取限制不能为负数")
	// ErrNoImage 表示 ZIP 中没有可解码的图片。
	ErrNoImage = errors.New("未找到图片")
	// ErrEmptyZIPInput 表示 ZIP 输入为空。
	ErrEmptyZIPInput = errors.New("ZIP 输入为空")
	// ErrEmptyZIPPath 表示 ZIP 文件路径为空。
	ErrEmptyZIPPath = errors.New("ZIP 文件路径为空")
	// ErrEmptyZIPData 表示 ZIP 数据为空。
	ErrEmptyZIPData = errors.New("ZIP 数据为空")
	// ErrEmptyZIPReader 表示 ZIP 读取器为空。
	ErrEmptyZIPReader = errors.New("ZIP 读取器为空")
	// ErrUnsupportedZIPInput 表示 ZIP 输入类型不受支持。
	ErrUnsupportedZIPInput = errors.New("不支持的 ZIP 输入类型")
	// ErrInvalidImageDimensions 表示图片尺寸无效。
	ErrInvalidImageDimensions = errors.New("图片尺寸无效")
	// ErrImageTooLarge 表示图片像素数超过上限。
	ErrImageTooLarge = errors.New("图片尺寸超过像素上限")
)

// ExtractOptions 配置 ZIP 图片提取。
type ExtractOptions struct {
	// MaxPixels 是允许解码的最大像素数，0 表示使用 DefaultMaxImagePixels。
	MaxPixels int64
	// MaxEntryBytes 是单个图片条目允许的最大解压字节数，0 表示使用 DefaultMaxImageEntryBytes。
	MaxEntryBytes int64
}

// ExtractFirstImage 从 ZIP 文件、字节或读取器中提取第一张可以解码的图片。
// 按条目顺序检查；损坏、超限或无法解码的条目会跳过。取消时返回 ctx.Err()。
func ExtractFirstImage(ctx context.Context, input any, options ...ExtractOptions) (image.Image, error) {
	if len(options) > 1 {
		return nil, ErrTooManyExtractOptions
	}
	var config ExtractOptions
	if len(options) == 1 {
		config = options[0]
	}
	if config.MaxPixels < 0 || config.MaxEntryBytes < 0 {
		return nil, ErrNegativeExtractLimit
	}
	if config.MaxPixels == 0 {
		config.MaxPixels = DefaultMaxImagePixels
	}
	if config.MaxEntryBytes == 0 {
		config.MaxEntryBytes = DefaultMaxImageEntryBytes
	}
	archive, err := openImageArchive(input)
	if err != nil {
		return nil, err
	}
	var first image.Image
	found := false
	var ctxErr error
	err = archive.WalkEntries(func(entry container.Entry) bool {
		if err := ctx.Err(); err != nil {
			ctxErr = err
			return false
		}
		if !IsImageExtension(filepath.Ext(entry.Name)) {
			return true
		}
		img, extractErr := extractEntryImage(ctx, archive, entry, config)
		if extractErr != nil {
			if err := ctx.Err(); err != nil {
				ctxErr = err
				return false
			}
			return true
		}
		first = img
		found = true
		return false
	})
	closeErr := archive.Close()
	if ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, fmt.Errorf("关闭图像包失败: %w", closeErr)
	}
	if !found {
		return nil, ErrNoImage
	}
	return first, nil
}

func openImageArchive(input any) (*container.Package, error) {
	switch value := input.(type) {
	case nil:
		return nil, ErrEmptyZIPInput
	case string:
		if value == "" {
			return nil, ErrEmptyZIPPath
		}
		return container.OpenFile(value)
	case []byte:
		if len(value) == 0 {
			return nil, ErrEmptyZIPData
		}
		return container.OpenBytes(value)
	case io.Reader:
		if value == nil {
			return nil, ErrEmptyZIPReader
		}
		return container.OpenReader(value)
	default:
		return nil, fmt.Errorf("%w: %T", ErrUnsupportedZIPInput, input)
	}
}

func extractEntryImage(ctx context.Context, archive *container.Package, entry container.Entry, config ExtractOptions) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader, err := archive.OpenEntry(entry)
	if err != nil {
		return nil, err
	}
	limit := config.MaxEntryBytes
	if limit < math.MaxInt64 {
		limit++
	}
	data, readErr := io.ReadAll(io.LimitReader(reader, limit))
	closeErr := reader.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if int64(len(data)) > config.MaxEntryBytes {
		return nil, container.ErrReadLimitExceeded
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	imageConfig, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取图片尺寸失败: %w", err)
	}
	if err := checkImageConfig(imageConfig, config.MaxPixels); err != nil {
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

// IsImageExtension 判断扩展名是否为支持的栅格图片格式。
func IsImageExtension(ext string) bool {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp",
		".tiff", ".tif", ".jb2", ".jbig2", ".jxl":
		return true
	default:
		return false
	}
}
