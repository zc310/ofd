// Package image 将单页图片、多页 TIFF 和 ZIP 图片包导入为带图片与 OCR 文字层的 OFD。
package image

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"os"
	"strings"

	"github.com/hhrutter/tiff"
	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/ocr"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/creator"
)

var (
	errImageLimit   = errors.New("图片资源超限")
	errInvalidImage = errors.New("图片数据无效")
)

// TextMode 控制 OCR 文字层的视觉呈现。
type TextMode string

const (
	// TextInvisible 让文字层透明，保留搜索和复制能力。
	TextInvisible TextMode = "invisible"
	// TextVisible 显示文字层，适合调试 OCR 坐标。
	TextVisible TextMode = "visible"
	// TextOff 不执行 OCR，也不生成文字层。
	TextOff TextMode = "off"
)

// Options 控制图片导入和 OCR。
type Options struct {
	Engine            ocr.Engine
	OCRLanguage       string
	DPI               float64
	TextMode          TextMode
	MinConfidence     float64
	MaxPages          int
	MaxPagePixels     int64
	MaxTotalPixels    int64
	MaxInputBytes     int64
	MaxArchiveEntries int
	MaxEntryBytes     int64
	MaxTotalBytes     int64
}

// Option 修改导入选项。
type Option func(*Options)

func WithOCREngine(engine ocr.Engine) Option { return func(o *Options) { o.Engine = engine } }
func WithDPI(dpi float64) Option             { return func(o *Options) { o.DPI = dpi } }
func WithTextMode(mode TextMode) Option      { return func(o *Options) { o.TextMode = mode } }
func WithOCR(enabled bool) Option {
	return func(o *Options) {
		if enabled {
			if o.Engine == nil {
				o.Engine = ocr.NewTesseract("", o.OCRLanguage)
			}
			if o.TextMode == TextOff {
				o.TextMode = TextInvisible
			}
			return
		}
		o.Engine = nil
		o.TextMode = TextOff
	}
}
func WithOCRLanguage(language string) Option {
	return func(o *Options) {
		o.OCRLanguage = language
		if engine, ok := o.Engine.(*ocr.Tesseract); ok {
			engine.Language = language
		}
	}
}
func WithMinConfidence(value float64) Option { return func(o *Options) { o.MinConfidence = value } }
func WithMaxPages(value int) Option          { return func(o *Options) { o.MaxPages = value } }
func WithMaxPagePixels(value int64) Option   { return func(o *Options) { o.MaxPagePixels = value } }
func WithMaxTotalPixels(value int64) Option  { return func(o *Options) { o.MaxTotalPixels = value } }
func WithMaxInputBytes(value int64) Option   { return func(o *Options) { o.MaxInputBytes = value } }

// WithMaxArchiveEntries 设置 ZIP 的最大条目数，含被忽略的条目。
func WithMaxArchiveEntries(value int) Option {
	return func(o *Options) { o.MaxArchiveEntries = value }
}

// WithMaxEntryBytes 设置 ZIP 单条目解压字节上限。
func WithMaxEntryBytes(value int64) Option {
	return func(o *Options) { o.MaxEntryBytes = value }
}

// WithMaxTotalBytes 设置 ZIP 累计解压字节上限。
func WithMaxTotalBytes(value int64) Option {
	return func(o *Options) { o.MaxTotalBytes = value }
}

func defaultOptions() Options {
	return Options{
		Engine:            ocr.NewTesseract("", ""),
		OCRLanguage:       "chi_sim+eng",
		DPI:               300,
		TextMode:          TextInvisible,
		MaxPages:          1000,
		MaxPagePixels:     100_000_000,
		MaxTotalPixels:    250_000_000,
		MaxInputBytes:     512 << 20,
		MaxArchiveEntries: container.DefaultMaxEntries,
		MaxEntryBytes:     container.DefaultMaxEntryBytes,
		MaxTotalBytes:     container.DefaultMaxTotalBytes,
	}
}

// Convert 将 PNG/JPEG 或经典 TIFF 写成 OFD；TIFF 按 IFD 顺序展开。
// ZIP 图片包应使用 ConvertZIP，不会作为普通图片自动解包。
// []byte 输入在调用期间只读借用；TextOff 模式直接嵌入 PNG/JPEG 原始字节。
func Convert(ctx context.Context, input any, output io.Writer, options ...Option) error {
	return convert(ctx, input, output, false, options...)
}

// ConvertZIP 将 ZIP 内的 PNG/JPEG/TIFF 按完整相对路径自然排序写成 OFD。
// 多页 TIFF 在对应文件位置连续展开；选项与 Convert 相同。
func ConvertZIP(ctx context.Context, input any, output io.Writer, options ...Option) error {
	return convert(ctx, input, output, true, options...)
}

func convert(ctx context.Context, input any, output io.Writer, archive bool, options ...Option) (err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if output == nil {
		return fmt.Errorf("OFD 输出写入器为空")
	}
	opts := defaultOptions()
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	if err := opts.validate(); err != nil {
		return err
	}
	data, err := readInput(ctx, input, opts.MaxInputBytes)
	if err != nil {
		return err
	}
	doc := imageDocument{opts: opts}
	if archive {
		err = doc.addZIP(ctx, data)
	} else {
		err = doc.addImage(ctx, data)
	}
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return creator.Create(creator.Document{
		ID: "image-import", Title: "图片 OCR 文档", Creator: "ofd imageimport", CreatorVersion: "1",
		PageSize: doc.pageSize, Pages: doc.pages,
	}, contextio.Writer(ctx, output))
}

type imageDocument struct {
	opts        Options
	pages       []creator.Page
	pageSize    creator.PageSize
	totalPixels int64
}

func (d *imageDocument) addImage(ctx context.Context, data []byte) error {
	opts := d.opts
	opts.MaxPages -= len(d.pages)
	if opts.MaxPages <= 0 {
		return fmt.Errorf("%w: 图片总页数超过上限 %d", errImageLimit, d.opts.MaxPages)
	}
	pages, err := pageSources(data, opts)
	if err != nil {
		return err
	}
	for index, source := range pages {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := checkConfigPixels(source.config, opts, &d.totalPixels); err != nil {
			return fmt.Errorf("第 %d 页: %w", index+1, err)
		}
		var model creator.Page
		var size creator.PageSize
		if !source.tiff && opts.TextMode == TextOff {
			// PNG/JPEG 已通过 DecodeConfig 和像素预算检查，无 OCR 时保留原始压缩数据。
			// GB/T 33190—2016 表 19（正文第 24 页）允许多媒体资源使用 PNG/JPEG。
			model, size = makeImagePage(data, source.format, source.config.Width, source.config.Height, opts.DPI, len(d.pages))
		} else {
			page, err := source.decode(data)
			if err != nil {
				return fmt.Errorf("解码第 %d 页失败: %w", index+1, err)
			}
			model, size, err = makePage(ctx, page, opts, len(d.pages))
			if err != nil {
				return fmt.Errorf("处理第 %d 页失败: %w", index+1, err)
			}
		}
		if len(d.pages) == 0 {
			d.pageSize = size
		}
		d.pages = append(d.pages, model)
	}
	return nil
}

// Importer 是 converter 注册表使用的图片导入器。
type Importer struct {
	NameValue       string
	ExtensionsValue []string
}

func (i *Importer) Name() string         { return i.NameValue }
func (i *Importer) Extensions() []string { return i.ExtensionsValue }
func (i *Importer) MIME() string {
	switch i.NameValue {
	case "jpeg":
		return "image/jpeg"
	case "tiff":
		return "image/tiff"
	case "zip":
		return "application/zip"
	default:
		return "image/png"
	}
}

// Sniff 仅识别 PNG、JPEG 和经典 TIFF；ZIP 图片包仍需扩展名或显式指定格式。
func (i *Importer) Sniff(header []byte) bool {
	switch i.NameValue {
	case "png":
		return bytes.HasPrefix(header, []byte("\x89PNG\r\n\x1a\n"))
	case "jpeg":
		return bytes.HasPrefix(header, []byte("\xff\xd8\xff"))
	case "tiff":
		return isTIFF(header)
	default:
		return false
	}
}

func (i *Importer) Import(input any, output io.Writer, conv *converter.Converter) error {
	options := []Option{
		WithOCR(conv.ImageOCREnabled()),
		WithOCRLanguage(conv.ImageOCRLanguage()),
	}
	if conv.ImageOCREnabled() && conv.ImageOCREngine() != nil {
		options = append(options, WithOCREngine(conv.ImageOCREngine()))
	}
	if i.NameValue == "zip" {
		return ConvertZIP(conv.Context(), input, output, options...)
	}
	return Convert(conv.Context(), input, output, options...)
}

func init() {
	converter.RegisterImporter(&Importer{NameValue: "png", ExtensionsValue: []string{".png"}})
	converter.RegisterImporter(&Importer{NameValue: "jpeg", ExtensionsValue: []string{".jpg", ".jpeg"}})
	converter.RegisterImporter(&Importer{NameValue: "tiff", ExtensionsValue: []string{".tif", ".tiff"}})
}

type pageSource struct {
	offset int64
	tiff   bool
	config image.Config
	format string
}

func (p pageSource) decode(data []byte) (image.Image, error) {
	if p.tiff {
		return tiff.DecodeAt(bytes.NewReader(data), p.offset)
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	return decoded, err
}

func (o Options) validate() error {
	if o.DPI <= 0 {
		return fmt.Errorf("DPI 必须大于 0")
	}
	if o.TextMode != TextInvisible && o.TextMode != TextVisible && o.TextMode != TextOff {
		return fmt.Errorf("不支持的文字层模式 %q", o.TextMode)
	}
	if o.MinConfidence < 0 || o.MinConfidence > 100 {
		return fmt.Errorf("OCR 最低置信度必须在 0 到 100 之间")
	}
	if o.MaxPages <= 0 || o.MaxPagePixels <= 0 || o.MaxTotalPixels <= 0 || o.MaxInputBytes <= 0 ||
		o.MaxArchiveEntries <= 0 || o.MaxEntryBytes <= 0 || o.MaxTotalBytes <= 0 {
		return fmt.Errorf("图片资源上限必须大于 0")
	}
	return nil
}

func readInput(ctx context.Context, input any, limit int64) ([]byte, error) {
	switch value := input.(type) {
	case string:
		file, err := os.Open(value)
		if err != nil {
			return nil, fmt.Errorf("读取图片失败: %w", err)
		}
		defer func() { _ = file.Close() }()
		return readLimited(contextio.Reader(ctx, file), limit)
	case []byte:
		if int64(len(value)) > limit {
			return nil, fmt.Errorf("图片输入超过大小上限 %d 字节", limit)
		}
		return value, nil
	case io.Reader:
		return readLimited(contextio.Reader(ctx, value), limit)
	default:
		return nil, fmt.Errorf("不支持的图片输入类型 %T", input)
	}
}

func readLimited(input io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, fmt.Errorf("读取图片输入失败: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("图片输入超过大小上限 %d 字节", limit)
	}
	return data, nil
}

func pageSources(data []byte, opts Options) ([]pageSource, error) {
	if isTIFF(data) {
		offsets, err := tiffOffsets(data, opts.MaxPages)
		if err != nil {
			return nil, err
		}
		pages := make([]pageSource, 0, len(offsets))
		for index, offset := range offsets {
			config, err := tiff.DecodeConfigAt(bytes.NewReader(data), offset)
			if err != nil {
				return nil, fmt.Errorf("读取 TIFF 第 %d 页信息失败: %w", index+1, err)
			}
			pages = append(pages, pageSource{offset: offset, tiff: true, config: config})
		}
		return pages, nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("读取图片信息失败: %w", err)
	}
	if format != "png" && format != "jpeg" {
		return nil, fmt.Errorf("%w: 不支持实际图片格式 %q，仅支持 PNG、JPEG 和经典 TIFF", errInvalidImage, format)
	}
	return []pageSource{{config: config, format: format}}, nil
}

func checkConfigPixels(config image.Config, opts Options, total *int64) error {
	if config.Width <= 0 || config.Height <= 0 {
		return fmt.Errorf("%w: 图片尺寸必须为正数", errInvalidImage)
	}
	if int64(config.Width) > opts.MaxPagePixels/int64(config.Height) {
		return fmt.Errorf("%w: 图片像素数超过上限 %d", errImageLimit, opts.MaxPagePixels)
	}
	pixels := int64(config.Width) * int64(config.Height)
	if total != nil {
		if pixels > opts.MaxTotalPixels-*total {
			return fmt.Errorf("%w: 图片总像素数超过上限 %d", errImageLimit, opts.MaxTotalPixels)
		}
		*total += pixels
	}
	return nil
}

func isTIFF(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	return (data[0] == 'I' && data[1] == 'I' && data[2] == 42 && data[3] == 0) ||
		(data[0] == 'M' && data[1] == 'M' && data[2] == 0 && data[3] == 42)
}

// tiffOffsets 读取经典 TIFF 的 IFD 链。DecodeAt 仍负责校验和解压每一页。
func tiffOffsets(data []byte, maxPages int) ([]int64, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("TIFF 文件头不完整")
	}
	little := data[0] == 'I'
	read16 := func(pos int) (uint16, error) {
		if pos < 0 || pos+2 > len(data) {
			return 0, fmt.Errorf("TIFF 偏移越界")
		}
		if little {
			return uint16(data[pos]) | uint16(data[pos+1])<<8, nil
		}
		return uint16(data[pos])<<8 | uint16(data[pos+1]), nil
	}
	read32 := func(pos int) (uint32, error) {
		if pos < 0 || pos+4 > len(data) {
			return 0, fmt.Errorf("TIFF 偏移越界")
		}
		if little {
			return uint32(data[pos]) | uint32(data[pos+1])<<8 | uint32(data[pos+2])<<16 | uint32(data[pos+3])<<24, nil
		}
		return uint32(data[pos])<<24 | uint32(data[pos+1])<<16 | uint32(data[pos+2])<<8 | uint32(data[pos+3]), nil
	}
	magic, err := read16(2)
	if err != nil || magic != 42 {
		return nil, fmt.Errorf("不支持的 TIFF 版本")
	}
	next, err := read32(4)
	if err != nil {
		return nil, err
	}
	seen := map[uint32]bool{}
	result := []int64{}
	for next != 0 {
		if len(result) >= maxPages {
			return nil, fmt.Errorf("TIFF 页数超过上限 %d", maxPages)
		}
		if seen[next] {
			return nil, fmt.Errorf("TIFF IFD 链存在循环")
		}
		seen[next] = true
		pos := int(next)
		n, err := read16(pos)
		if err != nil {
			return nil, err
		}
		end := pos + 2 + int(n)*12
		if end < pos || end+4 > len(data) {
			return nil, fmt.Errorf("TIFF IFD 越界")
		}
		result = append(result, int64(next))
		next, err = read32(end)
		if err != nil {
			return nil, err
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("TIFF 不包含页面")
	}
	return result, nil
}

func makePage(ctx context.Context, page image.Image, opts Options, index int) (creator.Page, creator.PageSize, error) {
	if err := ctx.Err(); err != nil {
		return creator.Page{}, creator.PageSize{}, err
	}
	bounds := page.Bounds()
	var encoded bytes.Buffer
	if err := media.EncodePNG(&encoded, page); err != nil {
		return creator.Page{}, creator.PageSize{}, fmt.Errorf("编码页面图片失败: %w", err)
	}
	model, size := makeImagePage(encoded.Bytes(), "png", bounds.Dx(), bounds.Dy(), opts.DPI, index)
	if opts.Engine != nil && opts.TextMode != TextOff {
		blocks, err := opts.Engine.Recognize(ctx, page)
		if err != nil {
			return creator.Page{}, creator.PageSize{}, err
		}
		blocks = ocr.Normalize(blocks, bounds)
		for _, block := range blocks {
			if block.Confidence < opts.MinConfidence {
				continue
			}
			box := block.Bounds
			x := float64(box.Min.X) / opts.DPI * 25.4
			w := float64(box.Dx()) / opts.DPI * 25.4
			h := float64(box.Dy()) / opts.DPI * 25.4
			y := size.Height - float64(box.Max.Y)/opts.DPI*25.4
			fill := true
			alpha := uint8(0)
			if opts.TextMode == TextVisible {
				alpha = 255
			}
			model.Items = append(model.Items, creator.Text{
				X: x, Y: y, Width: w, Height: h, Value: block.Text,
				Font: "SimSun", Size: h, Fill: &fill,
				FillColor: &creator.Color{R: 0, G: 0, B: 0, Alpha: &alpha},
			})
		}
	}
	return model, size, nil
}

func makeImagePage(data []byte, format string, pixelsWidth, pixelsHeight int, dpi float64, index int) (creator.Page, creator.PageSize) {
	width := float64(pixelsWidth) / dpi * 25.4
	height := float64(pixelsHeight) / dpi * 25.4
	resourceID := uint64(index + 1)
	extension := ".png"
	format = strings.ToUpper(format)
	if format == "JPEG" {
		extension = ".jpg"
	}
	return creator.Page{
		Area:      &creator.PageArea{PhysicalBox: &creator.Box{Width: width, Height: height}},
		Resources: []creator.PageResource{{Images: []creator.PageImage{{ID: resourceID, Format: format, Name: fmt.Sprintf("page-%04d%s", index+1, extension), Data: data}}}},
		Items:     []creator.Item{creator.Image{X: 0, Y: 0, Width: width, Height: height, ResourceID: resourceID}},
	}, creator.PageSize{Width: width, Height: height}
}
