package compare

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

var errDocumentFormat = errors.New("仅支持 OFD、PDF、PNG、JPEG 和 WebP 文件")
var errImageDocumentOptions = errors.New("文档页码须为 1–10000，渲染 DPI 须为 10–300")

// DocumentPairOptions 设置桌面式文档或图片比较的 PDF 后端及进度通知。
type DocumentPairOptions struct {
	// PDFBackend 为 poppler（默认）或 pdfium，同一次比较的文字和画面共用此后端。
	// 原始图片之间的比较不使用此选项。
	PDFBackend string
	OnProgress func(PDFProgress)
	// DocumentPage、DPI 仅用于图片与文档的画面对比，零值分别为第 1 页和 144 DPI。
	// 页码是文档从 1 开始的全局页码；图片始终使用原始像素，不缩放。
	DocumentPage int
	DPI          float64
}

// NormalizeDocumentPairOptions 补全文档选页和渲染 DPI 的默认值并校验数值，不读取输入。
// PDF 后端是否适用及其校验由实际输入组合决定。
func NormalizeDocumentPairOptions(options DocumentPairOptions) (DocumentPairOptions, error) {
	if options.DocumentPage == 0 {
		options.DocumentPage = 1
	}
	if options.DPI == 0 {
		options.DPI = 144
	}
	if options.DocumentPage < 1 || options.DocumentPage > 10000 ||
		math.IsNaN(options.DPI) || math.IsInf(options.DPI, 0) || options.DPI < 10 || options.DPI > 300 {
		return options, errImageDocumentOptions
	}
	return options, nil
}

// DocumentPair 比较 OFD/PDF 文档、PNG/JPEG/WebP 图片，或图片与文档指定页，并生成可离线审阅的预览。
// 文档按页序以 144 DPI 比较；图片按原始像素比较，不应用 DPI 或缩放。
// 文档同格式检查对应的内部结构，跨格式只比较可见页面和提取文字；图片只比较尺寸和像素。
// 每份输入先复制为独立快照，后续源文件更新不影响已复制的输入。
// settings 为 nil 时，涉及 PDF 的比较使用 Poppler，且不发送进度通知。
func DocumentPair(ctx context.Context, baseline, target string, settings *DocumentPairOptions) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paths := []string{baseline, target}
	ofd := [2]bool{}
	pictures := [2]bool{}
	for i, path := range paths {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".ofd":
			ofd[i] = true
		case ".pdf":
		case ".png", ".jpg", ".jpeg", ".webp":
			pictures[i] = true
		default:
			return nil, fmt.Errorf("%w: %q", errDocumentFormat, path)
		}
	}
	var selected DocumentPairOptions
	if settings != nil {
		selected = *settings
	}
	options := Options{Visual: true, PageMatch: "number", DPI: 144, previewUnchanged: true, progress: selected.OnProgress}
	if pictures[0] || pictures[1] {
		if pictures[0] && pictures[1] {
			return imagePair(ctx, paths, options)
		}
		return imageDocumentPair(ctx, paths, pictures, selected)
	}
	pdf, err := NormalizePDFOptions(PDFOptions{
		Options: options, Profile: "regression", Backend: selected.PDFBackend,
		Structure: !ofd[0] && !ofd[1], OnProgress: selected.OnProgress,
	})
	if err != nil {
		return nil, err
	}
	if ofd[0] && ofd[1] {
		return Files(ctx, paths, options)
	}
	if pdf.Structure {
		return PDFFiles(ctx, paths, pdf)
	}
	pdf.pagesOnly = true
	pdfSettings := newPDFSettings(pdf)
	pdf.progress("tools", "", 0, 0)
	tools, err := discoverPDFTools(ctx, true, true, pdf.Backend, pdfSettings)
	if err != nil {
		return nil, err
	}
	defer tools.close()
	env, err := collectEnvironment(ctx, true, true, pdfSettings.Tools)
	if err != nil {
		return nil, err
	}
	if err := reserveData(pdf.Options, env); err != nil {
		return nil, err
	}
	applyPDFEnvironment(pdfSettings, env)
	var inputs [2]*snapshot
	for i, path := range paths {
		if ofd[i] {
			inputs[i], err = openSnapshot(ctx, path, pdf.Options)
		} else {
			inputs[i], err = openPDFSnapshot(ctx, path, pdf, tools, pdfSettings)
		}
		if err != nil {
			return nil, fmt.Errorf("读取 %q: %w", path, err)
		}
		defer inputs[i].close()
	}
	remaining := pdf.MaxTotalPixels
	c, err := compareSnapshots(ctx, inputs[0], inputs[1], pdf.Options, &remaining)
	if err != nil {
		return nil, err
	}
	c.Target = 2
	report := newReport(paths, pdf.Options)
	report.Environment = env
	report.CrossFormat = true
	report.PDF = pdfSettings
	report.Inputs[0], report.Inputs[1] = inputs[0].input, inputs[1].input
	report.Comparisons = []Comparison{c}
	return report, ctx.Err()
}
