package compare

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

var (
	errPDFOptions = errors.New("PDF 选项无效")
	errPDFInput   = errors.New("PDF 输入无效")
	errPDFLimit   = errors.New("PDF 资源限制")
	errPDFText    = errors.New("PDF 文字提取无效")
)

// PDFOptions 控制 PDF 比较。零值使用审阅模式，仅比较文字与页面尺寸；
// Visual 为 true 时同时渲染画面。嵌入的 Options 中 XML 选项不适用于 PDF。
type PDFOptions struct {
	Options
	// Structure 检查所选页面的绘图指令及其使用的资源。
	Structure bool
	// PreviewUnchanged 在画面一致的配对页保存一张宽高均不超过 640 像素的基准预览。
	PreviewUnchanged bool

	// Profile 为 review（默认）或 regression，分别默认按内容或页序配对。
	// 显式指定的 PageMatch 和 DPI 优先于模式默认值。
	Profile string
	// Backend 选择文字提取和画面渲染后端：poppler（默认）或 pdfium。
	// 实际后端在文本提取与渲染间保持一致，失败时不自动切换。
	Backend string
	// IgnoreRegions 同时过滤区域内的文字和画面，使用旋转后可见页面的毫米坐标。
	IgnoreRegions []IgnoreRegion
	// MaxInputBytes、MaxTextBytes 分别限制每份 PDF 和每页文字提取输出。
	// 默认分别为 512 MiB 和 8 MiB；MaxPages 默认 10000。
	MaxInputBytes int64
	MaxTextBytes  int64
	MaxPages      int
	// TempDir 是临时快照目录的父目录，空值使用系统临时目录。
	TempDir string
	// OnProgress 在比较协程中同步通知当前阶段；回调应快速返回。
	// 多次并行比较共用回调时，调用方负责同步共享数据。
	OnProgress func(PDFProgress)
}

// PDFProgress 描述即将执行的工作。Stage 为 tools、snapshot、inspect、
// text、structure、compare 或 render；Path 为原始输入路径，工具检查阶段为空。
// Page 使用原始页码，0 表示整个文件；Pages 为文档总页数，未知时为 0。
type PDFProgress struct {
	Stage string
	Path  string
	Page  int
	Pages int
}

// IgnoreRegion 指定忽略区域。Page 为 0 时应用于所有页，否则为原始页码。
type IgnoreRegion struct {
	Page   int     `json:"page"`
	X      float64 `json:"x_mm"`
	Y      float64 `json:"y_mm"`
	Width  float64 `json:"width_mm"`
	Height float64 `json:"height_mm"`
}

// TextRegion 标出变化词的完整边界；Side 为 before 或 after，坐标单位为毫米。
type TextRegion struct {
	Side   string     `json:"side"`
	Bounds [4]float64 `json:"bounds_mm"`
}

// PDFSettings 保存实际生效的规则和环境，随 JSON、HTML 和文本报告输出。
type PDFSettings struct {
	Structure         bool              `json:"structure,omitempty"`
	Profile           string            `json:"profile"`
	Backend           string            `json:"backend"`
	TextNormalization string            `json:"text_normalization"`
	IgnoreRegions     []IgnoreRegion    `json:"ignore_regions,omitempty"`
	MaxInputBytes     int64             `json:"max_input_bytes"`
	MaxTextBytes      int64             `json:"max_text_bytes"`
	MaxPages          int               `json:"max_pages"`
	Tools             map[string]string `json:"tools"`
	Platform          string            `json:"platform"`
	FontCatalogSHA256 string            `json:"font_catalog_sha256,omitempty"`
	FontNote          string            `json:"font_note"`
	Warnings          []string          `json:"warnings,omitempty"`
}

// NormalizePDFOptions 校验并补全规则，不读取输入或运行外部工具。
// CLI 可在进入业务处理前调用它，区分参数错误与运行失败。
func NormalizePDFOptions(options PDFOptions) (PDFOptions, error) {
	if options.Profile == "" {
		options.Profile = "review"
	}
	if options.Profile != "review" && options.Profile != "regression" {
		return options, fmt.Errorf("%w: 模式必须为 review 或 regression", errPDFOptions)
	}
	if options.Backend == "" {
		options.Backend = "poppler"
	}
	if options.Backend != "poppler" && options.Backend != "pdfium" {
		return options, fmt.Errorf("%w: PDF 后端必须为 poppler 或 pdfium", errPDFOptions)
	}
	if options.PageMatch == "" {
		options.PageMatch = "auto"
		if options.Profile == "regression" {
			options.PageMatch = "number"
		}
	}
	if options.DPI == 0 {
		options.DPI = 96
		if options.Profile == "regression" {
			options.DPI = 144
		}
	}
	var err error
	options.Options, err = normalizeOptions(options.Options)
	if err != nil {
		return options, err
	}
	if options.MaxInputBytes == 0 {
		options.MaxInputBytes = 512 << 20
	}
	if options.MaxTextBytes == 0 {
		options.MaxTextBytes = 8 << 20
	}
	if options.MaxPages == 0 {
		options.MaxPages = 10000
	}
	if options.MaxInputBytes < 0 || options.MaxInputBytes == math.MaxInt64 || options.MaxTextBytes < 0 || options.MaxPages < 1 || options.MaxPages > 10000 {
		return options, fmt.Errorf("%w: 输入、文字或页数限制无效，最多支持 10000 页", errPDFOptions)
	}
	for _, region := range options.IgnoreRegions {
		if region.Page < 0 || !finitePDFNumber(region.X) || !finitePDFNumber(region.Y) || !finitePDFNumber(region.Width) || !finitePDFNumber(region.Height) || region.X < 0 || region.Y < 0 || region.Width <= 0 || region.Height <= 0 || !finitePDFNumber(region.X+region.Width) || !finitePDFNumber(region.Y+region.Height) {
			return options, fmt.Errorf("%w: 忽略区域须使用非负页码、非负坐标和正数宽高", errPDFOptions)
		}
	}
	return options, nil
}

func finitePDFNumber(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func newPDFSettings(options PDFOptions) *PDFSettings {
	settings := &PDFSettings{
		Structure: options.Structure,
		Profile:   options.Profile, Backend: options.Backend, TextNormalization: "paragraphs_and_lines",
		IgnoreRegions: append([]IgnoreRegion(nil), options.IgnoreRegions...),
		MaxInputBytes: options.MaxInputBytes, MaxTextBytes: options.MaxTextBytes, MaxPages: options.MaxPages,
		Tools: map[string]string{}, Platform: runtime.GOOS + "/" + runtime.GOARCH,
	}
	if options.Profile == "review" {
		settings.TextNormalization = "paragraphs"
	}
	return settings
}

// PDFFiles 比较两份或多份本地 PDF。文档检查使用 pdfcpu；
// 默认使用 Poppler 的 pdftotext 和 pdftoppm；Backend 为 pdfium 时使用内嵌 WebAssembly。
// 输入先复制到独立临时快照，保证报告摘要与实际读取内容一致。
// 相同判定覆盖所选页面的文字、尺寸、页序和已启用的画面，不比较 PDF 内部字节或元数据。
func PDFFiles(ctx context.Context, paths []string, options PDFOptions) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(paths) < 2 {
		return nil, fmt.Errorf("%w: 至少需要两份 PDF 文件", errPDFOptions)
	}
	if options.Baseline < 0 || options.Baseline >= len(paths) {
		return nil, fmt.Errorf("%w: 基准文件序号超出范围", errPDFOptions)
	}
	options, err := NormalizePDFOptions(options)
	if err != nil {
		return nil, err
	}
	settings := newPDFSettings(options)
	options.progress("tools", "", 0, 0)
	tools, err := discoverPDFTools(ctx, true, options.Visual, options.Backend, settings)
	if err != nil {
		return nil, err
	}
	defer tools.close()
	env, err := collectEnvironment(ctx, options.Visual, false, settings.Tools)
	if err != nil {
		return nil, err
	}
	if err := reserveData(options.Options, env); err != nil {
		return nil, err
	}
	applyPDFEnvironment(settings, env)
	base, err := openPDFSnapshot(ctx, paths[options.Baseline], options, tools, settings)
	if err != nil {
		return nil, fmt.Errorf("基准文件: %w", err)
	}
	defer base.close()
	if options.Visual && len(paths) > 2 && options.BaselineCacheBytes > 0 {
		base.cache = newPageCache(options.BaselineCacheBytes)
	}
	report := newReport(paths, options.Options)
	report.Environment = env
	report.PDF = settings
	report.Inputs[options.Baseline] = base.input
	remaining := options.MaxTotalPixels
	for i, filename := range paths {
		if i == options.Baseline {
			continue
		}
		comparison, input, err := comparePDFTarget(ctx, base, filename, options, tools, settings, &remaining)
		if err != nil {
			return nil, fmt.Errorf("对比 %q: %w", filename, err)
		}
		comparison.Target = i + 1
		comparison.CoverageWarnings = pdfCoverageWarnings(base.input, input, options)
		if err := reserveData(options.Options, comparison.CoverageWarnings); err != nil {
			return nil, err
		}
		report.Inputs[i] = input
		report.Comparisons = append(report.Comparisons, comparison)
	}
	if err := reserveData(options.Options, settings); err != nil {
		return nil, err
	}
	return report, ctx.Err()
}

func (options PDFOptions) progress(stage, path string, page, pages int) {
	if options.OnProgress != nil {
		options.OnProgress(PDFProgress{Stage: stage, Path: path, Page: page, Pages: pages})
	}
}

func pdfCoverageWarnings(base, target Input, options PDFOptions) []string {
	if options.Visual {
		return nil
	}
	warnings := []string{"未检查画面；结论仅覆盖可比较文字、页序、尺寸和旋转，扫描内容、图片和图形未比较。"}
	if options.Structure {
		warnings[0] = "未检查画面。页面结果覆盖可比较文字、页序、尺寸和旋转，PDF 结构单独判定。"
	}
	for i, input := range []Input{base, target} {
		var pages []string
		for _, page := range input.Pages {
			if page.Selected && strings.TrimSpace(page.Text) == "" {
				pages = append(pages, strconv.Itoa(page.Number))
			}
		}
		if len(pages) > 0 {
			side := "基准"
			if i == 1 {
				side = "目标"
			}
			warnings = append(warnings, fmt.Sprintf("%s %q 第 %s 页无可比较文字（按当前忽略规则）；页面结果仅检查页序、尺寸和旋转，未执行 OCR。", side, input.Name, strings.Join(pages, ",")))
		}
	}
	return warnings
}

func comparePDFTarget(ctx context.Context, base *snapshot, filename string, options PDFOptions, tools pdfTools, settings *PDFSettings, remaining *int64) (Comparison, Input, error) {
	target, err := openPDFSnapshot(ctx, filename, options, tools, settings)
	if err != nil {
		return Comparison{}, Input{}, err
	}
	defer target.close()
	comparison, err := compareSnapshots(ctx, base, target, options.Options, remaining)
	if err == nil && comparison.PDFStructure != nil && !comparison.PDFStructure.FileBytesEqual {
		comparison.PDFStructure.CreationDateOnly, err = onlyCreationDate(ctx, base, target)
	}
	return comparison, target.input, err
}

func (settings *PDFSettings) warn(message string) {
	message = strings.TrimSpace(message)
	if message == "" || len(settings.Warnings) >= 50 {
		return
	}
	if slices.Contains(settings.Warnings, message) {
		return
	}
	settings.Warnings = append(settings.Warnings, message)
}
