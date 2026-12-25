package thumbnail

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/zc310/ofd/internal/media/thumb"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"

	// 空白导入注册默认 canvas 栅格后端，供 converter.Image 使用。
	_ "github.com/zc310/ofd/internal/render/backends/canvas"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/crypt"
)

const maxRasterPixels = int64(MaxLongEdge) * MaxLongEdge

// errNotOFD 表示输入无法按 OFD 解析；字节和读取器输入会继续尝试 ZIP 图片。
var errNotOFD = errors.New("输入不是 OFD")

func renderSource(ctx context.Context, src source, options Options) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	longEdge, err := normalizeLongEdge(options.LongEdge)
	if err != nil {
		return nil, err
	}
	maxSourcePixels, err := normalizeMaxSourcePixels(options.MaxSourcePixels)
	if err != nil {
		return nil, err
	}

	if src.isPath {
		if isOFDPath(src.path) {
			return renderOFD(ctx, src.value, longEdge)
		}
		if isImagePath(src.path) {
			return renderImage(ctx, src.value, longEdge, maxSourcePixels)
		}
		img, zipErr := renderZIP(ctx, src.value, longEdge, maxSourcePixels)
		if zipErr == nil {
			return img, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// 无扩展名或未知扩展名：ZIP 失败后按内容尝试单张图片。
		img, imageErr := renderImage(ctx, src.value, longEdge, maxSourcePixels)
		if imageErr == nil {
			return img, nil
		}
		return nil, zipErr
	}

	img, ofdErr := renderOFD(ctx, src.value, longEdge)
	if ofdErr == nil {
		return img, nil
	}
	if errors.Is(ofdErr, ErrEncrypted) {
		return nil, ofdErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if src.data == nil || !errors.Is(ofdErr, errNotOFD) {
		return nil, ofdErr
	}
	img, zipErr := renderZIP(ctx, src.data, longEdge, maxSourcePixels)
	if zipErr == nil {
		return img, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	img, imageErr := renderImage(ctx, src.data, longEdge, maxSourcePixels)
	if imageErr == nil {
		return img, nil
	}
	return nil, fmt.Errorf("%w; OFD: %w", zipErr, ofdErr)
}

func normalizeLongEdge(value int) (int, error) {
	if value == 0 {
		return DefaultLongEdge, nil
	}
	if value < MinLongEdge || value > MaxLongEdge {
		return 0, ErrInvalidLongEdge
	}
	return value, nil
}

func normalizeMaxSourcePixels(value int64) (int64, error) {
	if value < 0 {
		return 0, ErrInvalidMaxSourcePixels
	}
	if value == 0 {
		return DefaultMaxSourcePixels, nil
	}
	return value, nil
}

func isOFDPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".ofd")
}

func isImagePath(path string) bool {
	return thumb.IsImageExtension(filepath.Ext(path))
}

func renderOFD(ctx context.Context, input any, longEdge int) (image.Image, error) {
	//nolint:contextcheck // parser.NewOFD 为同步解析接口；渲染阶段继续传递取消信号。
	ofd, err := parser.NewOFD(input)
	if ofd != nil {
		defer func() { _ = ofd.Close() }()
	}
	if errors.Is(err, crypt.ErrLocked) {
		return nil, fmt.Errorf("%w: %w", ErrEncrypted, crypt.ErrLocked)
	}
	if err != nil {
		if _, isPath := input.(string); isPath && errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("打开输入: %w", err)
		}
		return nil, fmt.Errorf("%w: %w", errNotOFD, err)
	}
	for _, document := range ofd.Documents {
		if document == nil || len(document.Pages) == 0 {
			continue
		}
		return renderOFDDocument(ctx, document, longEdge)
	}
	return nil, ErrNoPages
}

func renderOFDDocument(ctx context.Context, document *parser.Document, longEdge int) (image.Image, error) {
	box, err := document.Pages[0].PhysicalBox()
	if err != nil {
		return nil, fmt.Errorf("读取 OFD 首页尺寸: %w", err)
	}
	resolution, err := resolution(box.Width, box.Height, longEdge)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	view := render.NewDocument(color.Transparent, document, resolution)
	defer view.Close()
	var result image.Image
	err = converter.Image(ctx, view,
		converter.Thumbnail(longEdge),
		converter.ImageWriter(func(_ int, img image.Image) error {
			result = img
			return nil
		}),
		converter.Page(1),
		converter.DPI(resolution.DPI()))
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrRenderFailed
	}
	return result, nil
}

func renderImage(ctx context.Context, input any, longEdge int, maxSourcePixels int64) (image.Image, error) {
	img, err := thumb.DecodeImage(ctx, input, thumb.DecodeOptions{MaxPixels: maxSourcePixels})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if _, isPath := input.(string); isPath && errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("打开输入: %w", err)
		}
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return thumb.ResizeLongEdge(img, longEdge), nil
}

func renderZIP(ctx context.Context, input any, longEdge int, maxSourcePixels int64) (image.Image, error) {
	img, err := thumb.ExtractFirstImage(ctx, input, thumb.ExtractOptions{MaxPixels: maxSourcePixels})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if _, isPath := input.(string); isPath && errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("打开输入: %w", err)
		}
		return nil, fmt.Errorf("%w: %w", ErrNoSupportedImage, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return thumb.ResizeLongEdge(img, longEdge), nil
}

// resolution 在栅格化之前限定长边和总像素，避免先分配整页大图。
func resolution(width, height float64, longEdge int) (geom.Resolution, error) {
	if longEdge < MinLongEdge || longEdge > MaxLongEdge {
		return 0, ErrInvalidLongEdge
	}
	if width <= 0 || height <= 0 || math.IsNaN(width) || math.IsNaN(height) || math.IsInf(width, 0) || math.IsInf(height, 0) {
		return 0, fmt.Errorf("%w: 页面尺寸无效", ErrUnsafePage)
	}
	dpmm := float64(longEdge) / math.Max(width, height)
	if dpmm <= 0 || math.IsInf(dpmm, 0) {
		return 0, fmt.Errorf("%w: 页面尺寸无法转换为分辨率", ErrUnsafePage)
	}
	// 除法和乘法的浮点误差可能让长边比目标多出极小一部分。
	if math.Max(width, height)*dpmm > float64(longEdge) {
		dpmm = math.Nextafter(dpmm, 0)
	}
	pixelWidth := math.Ceil(width * dpmm)
	pixelHeight := math.Ceil(height * dpmm)
	if width*dpmm < 0.5 || height*dpmm < 0.5 || pixelWidth < 1 || pixelHeight < 1 ||
		pixelWidth > float64(longEdge) || pixelHeight > float64(longEdge) ||
		int64(pixelWidth)*int64(pixelHeight) > maxRasterPixels {
		return 0, fmt.Errorf("%w: 栅格尺寸 %.0f×%.0f 超出预算", ErrUnsafePage, pixelWidth, pixelHeight)
	}
	return geom.DPMM(dpmm), nil
}
