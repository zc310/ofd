// Package thumbnail 从 OFD 首页或 ZIP 包中的第一张图片生成 PNG 缩略图。
package thumbnail

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/media/thumb"
)

const (
	// MinLongEdge 是缩略图长边的最小像素数。
	MinLongEdge = 1
	// MaxLongEdge 是缩略图长边的最大像素数。
	MaxLongEdge = 4096
	// DefaultLongEdge 是未设置 LongEdge 时使用的长边像素数。
	DefaultLongEdge = 256
	// DefaultMaxSourcePixels 是 ZIP 和独立图片源图片的默认像素上限。
	DefaultMaxSourcePixels int64 = thumb.DefaultMaxImagePixels
	// maxInputBytes 是字节或读取器输入允许的最大原始大小，与解析器默认值一致。
	maxInputBytes = thumb.DefaultMaxImageBytes
)

var (
	// ErrInvalidLongEdge 表示长边超出允许范围。
	ErrInvalidLongEdge = errors.New("缩略图长边必须在 1 到 4096 之间")
	// ErrInvalidMaxSourcePixels 表示源图片像素上限为负数。
	ErrInvalidMaxSourcePixels = errors.New("源图片像素上限不能为负数")
	// ErrEmptyInput 表示输入为空。
	ErrEmptyInput = errors.New("缩略图输入为空")
	// ErrInputTooLarge 表示字节或读取器输入超过大小限制。
	ErrInputTooLarge = errors.New("缩略图输入超过大小限制")
	// ErrUnsupportedInput 表示输入类型不受支持。
	ErrUnsupportedInput = errors.New("不支持的缩略图输入类型")
	// ErrNoSupportedImage 表示 ZIP 中没有可解码的图片。
	ErrNoSupportedImage = errors.New("没有找到支持的图片")
	// ErrInvalidImage 表示独立图片无法解码。
	ErrInvalidImage = errors.New("图片无法解码")
	// ErrEncrypted 表示 OFD 已加密，包不渲染加密内容。
	ErrEncrypted = errors.New("OFD 文档已加密")
	// ErrNoPages 表示 OFD 没有页面。
	ErrNoPages = errors.New("OFD 文档没有页面")
	// ErrUnsafePage 表示页面尺寸无法在缩略图预算内安全渲染。
	ErrUnsafePage = errors.New("页面尺寸无法在缩略图预算内安全渲染")
	// ErrOutputAlias 表示输出文件与输入文件相同。
	ErrOutputAlias = errors.New("输出文件不能与输入文件相同")
	// ErrRenderFailed 表示 OFD 首页渲染没有产生图像。
	ErrRenderFailed = errors.New("渲染 OFD 首页失败")
	// ErrNilWriter 表示输出写入器为空。
	ErrNilWriter = errors.New("缩略图输出写入器为空")
	// ErrNilImage 表示待编码图像为空。
	ErrNilImage = errors.New("缩略图为空")
	// ErrEmptyOutput 表示输出路径为空。
	ErrEmptyOutput = errors.New("缩略图输出路径为空")
)

// Options 配置缩略图生成。
type Options struct {
	// LongEdge 是输出长边像素数；0 表示 DefaultLongEdge，范围 1..MaxLongEdge。
	LongEdge int
	// MaxSourcePixels 是 ZIP 和独立图片源图片允许的最大像素数；0 表示 DefaultMaxSourcePixels。
	// OFD 页面使用独立的栅格预算。
	MaxSourcePixels int64
}

// Render 渲染输入文档首页的缩略图，不写文件。
// input 可以是文件路径、[]byte、io.Reader 或已解锁的 crypt.View。
func Render(ctx context.Context, input any, options Options) (image.Image, error) {
	src, err := normalizeSource(input)
	if err != nil {
		return nil, err
	}
	return renderSource(ctx, src, options)
}

// Encode 渲染输入并以 PNG 写入 w；写入期间检查取消。
// 调用方负责关闭 w。
func Encode(ctx context.Context, w io.Writer, input any, options Options) error {
	img, err := Render(ctx, input, options)
	if err != nil {
		return err
	}
	return EncodeImage(ctx, w, img)
}

// EncodeImage 将 img 以 PNG 写入 w；写入期间检查取消。
// 调用方负责关闭 w。
func EncodeImage(ctx context.Context, w io.Writer, img image.Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w == nil {
		return ErrNilWriter
	}
	if img == nil {
		return ErrNilImage
	}
	if err := media.EncodePNG(contextio.Writer(ctx, w), img); err != nil {
		return fmt.Errorf("编码缩略图 PNG: %w", err)
	}
	return ctx.Err()
}

// Generate 渲染输入并以 PNG 原子写入 output；失败时保留已有 output。
// input 是文件路径时，output 不能与 input 指向同一文件。
func Generate(ctx context.Context, input any, output string, options Options) error {
	src, err := normalizeSource(input)
	if err != nil {
		return err
	}
	if output == "" {
		return ErrEmptyOutput
	}
	if src.isPath && fileutil.SamePath(src.path, output) {
		return fmt.Errorf("%w: 输出文件不能与输入文件相同", ErrOutputAlias)
	}
	img, err := renderSource(ctx, src, options)
	if err != nil {
		return err
	}
	return writeFile(ctx, src, output, img)
}

func writeFile(ctx context.Context, src source, output string, img image.Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(output), ".ofd-thumbnail-*.png")
	if err != nil {
		return fmt.Errorf("创建缩略图临时文件: %w", err)
	}
	tempName := file.Name()
	defer func() { _ = os.Remove(tempName) }()
	encodeErr := EncodeImage(ctx, file, img)
	closeErr := file.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return fmt.Errorf("关闭缩略图临时文件: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if src.isPath && fileutil.SamePath(src.path, output) {
		return ErrOutputAlias
	}
	if err := os.Rename(tempName, output); err != nil {
		return fmt.Errorf("发布缩略图: %w", err)
	}
	return nil
}

type source struct {
	path   string
	data   []byte
	value  any
	isPath bool
}

func normalizeSource(input any) (source, error) {
	switch value := input.(type) {
	case nil:
		return source{}, ErrEmptyInput
	case string:
		if value == "" {
			return source{}, ErrEmptyInput
		}
		return source{path: value, value: value, isPath: true}, nil
	case []byte:
		if len(value) == 0 {
			return source{}, ErrEmptyInput
		}
		if int64(len(value)) > maxInputBytes {
			return source{}, ErrInputTooLarge
		}
		return source{data: value, value: value}, nil
	case io.Reader:
		if value == nil {
			return source{}, ErrEmptyInput
		}
		data, err := io.ReadAll(io.LimitReader(value, maxInputBytes+1))
		if err != nil {
			return source{}, fmt.Errorf("读取缩略图输入: %w", err)
		}
		if int64(len(data)) > maxInputBytes {
			return source{}, ErrInputTooLarge
		}
		if len(data) == 0 {
			return source{}, ErrEmptyInput
		}
		return source{data: data, value: data}, nil
	case container.PackageSource:
		return source{value: value}, nil
	default:
		return source{}, fmt.Errorf("%w: %T", ErrUnsupportedInput, input)
	}
}
