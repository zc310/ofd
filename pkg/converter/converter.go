// Package converter 提供 OFD 文档到 PDF、HTML、文本、Markdown 和图像等格式的转换能力。
package converter

import (
	"context"
	"image"
	"image/color"
	"io"
	"time"

	"github.com/zc310/ofd/internal/ocr"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/creator/highlight"
	"github.com/zc310/ofd/pkg/permission"
)

// Converter 配置转换器
type Converter struct {
	permissionPolicy permission.Policy
	permissionScopes []permissionScope
	dpi              geom.Resolution
	format           string // png, jpeg, webp, svg, tiff
	imageOCREnabled  bool
	imageOCRLanguage string
	imageOCREngine   ocr.Engine
	// inputPassword 是加密输入文档（目前只有 PDF）的打开口令，空表示未提供。
	inputPassword         string
	pdfImportOptions      PDFImportOptions
	externalPDFRoute      func(from, filename, to string) ExternalPDFRoute
	csvImportOptions      CSVImportOptions
	rasterBackend         string // 非空时 PNG/JPG/WebP 走指定栅格后端
	pngCompressionLevel   int
	htmlImageFormat       string // png, jpg, webp, svg
	bgColor               color.Color
	page                  int
	thumbnail             int
	pageCacheCapacity     int
	pageCacheBytes        int64
	parallelRendering     bool
	pdfLossyImages        bool
	pdfEmbedExternalFonts bool
	imageWriter           func(page int, img image.Image) error
	fileWriter            func(page int) (io.WriteCloser, error)
	docTitle              string // 文档标题，由 HTML 等编码器使用
	markdownTables        bool   // Markdown 输出是否识别表格
	codeHighlighter       highlight.Highlighter
	htmlTextLayerOff      bool // HTML 输出关闭文字层；取反存储以取得默认开启的语义
	docxTablesOff         bool // DOCX 输出关闭表格识别；取反存储以取得默认开启的语义
	docxImagesOff         bool // DOCX 输出关闭图片内嵌
	docxAnnotations       bool // DOCX 输出保留批注层文字，默认剔除水印与印章
	sofficePath           string
	xpstopdfPath          string
	officeTimeout         time.Duration
	chromePath            string
	paper                 Paper
	printBackground       bool
	allowRemote           bool
	noSandbox             bool
	tempDir               string
	tempInputLimit        int64

	// ctx 是本次转换的取消信号。
	//
	// 放在 Converter 里而不是给 Encoder/Importer/Transformer 的方法签名逐个加
	// 参数：这三个接口的每个实现都已经拿到 conv，多加一个参数要改二十来处却什么
	// 也多不出来。放进已有的配置载体后，任何持有 conv 的代码都能查取消。
	ctx context.Context
}

// Option 配置选项类型
type Option func(*Converter)

// WithCodeHighlighter 为 Markdown 输入配置可选的代码高亮器。
func WithCodeHighlighter(h highlight.Highlighter) Option {
	return func(c *Converter) { c.codeHighlighter = h }
}

// CodeHighlighter 返回 Markdown 输入使用的代码高亮器。
//
//nolint:ireturn // 允许调用方注入任意高亮器。
func (c *Converter) CodeHighlighter() highlight.Highlighter {
	if c == nil {
		return nil
	}
	return c.codeHighlighter
}

// OCRTextBlock 是 OCR 识别的一行文字，坐标以图片左上角为原点。
type OCRTextBlock = ocr.TextBlock

// OCREngine 是图片导入使用的 OCR 引擎。
type OCREngine = ocr.Engine

// 默认配置
var defaultConverter = &Converter{
	dpi:             geom.DPI(96),
	format:          "png",
	htmlImageFormat: "png",
	bgColor:         color.Transparent,
	page:            0,
	thumbnail:       0,
}

// newConverter 创建转换器。ctx 为 nil 时按 context.Background() 处理。
func newConverter(ctx context.Context, options ...Option) *Converter {
	if ctx == nil {
		ctx = context.Background()
	}
	conv := &Converter{
		ctx:               ctx,
		dpi:               defaultConverter.dpi,
		format:            defaultConverter.format,
		imageOCRLanguage:  "chi_sim+eng",
		htmlImageFormat:   defaultConverter.htmlImageFormat,
		bgColor:           defaultConverter.bgColor,
		page:              defaultConverter.page,
		thumbnail:         defaultConverter.thumbnail,
		pageCacheCapacity: defaultConverter.pageCacheCapacity,
		pageCacheBytes:    defaultConverter.pageCacheBytes,
		parallelRendering: false,
		paper:             DefaultPaper(),
		printBackground:   true,
	}

	for _, opt := range options {
		opt(conv)
	}
	return conv
}

// InputPassword 返回加密输入文档的打开口令，空表示未提供。
//
// 目前只有 PDF 输入会用它（见 pdfimport）。放在 Converter 上而不是
// Importer 接口的额外参数上，是为了不给 Importer/Encoder/Transformer
// 三个接口都加参数——那二十来处实现并不因此多出任何能力。
func (c *Converter) InputPassword() string {
	if c == nil {
		return ""
	}
	return c.inputPassword
}

// ImageOCREnabled 返回图片导入时是否启用 OCR。
func (c *Converter) ImageOCREnabled() bool {
	return c != nil && c.imageOCREnabled
}

// ImageOCRLanguage 返回图片导入使用的 OCR 语言。
func (c *Converter) ImageOCRLanguage() string {
	if c == nil || c.imageOCRLanguage == "" {
		return "chi_sim+eng"
	}
	return c.imageOCRLanguage
}

// ImageOCREngine 返回图片导入配置的 OCR 引擎；nil 表示使用默认引擎。
//
//nolint:ireturn // 导入器需要取得调用方注入的引擎接口。
func (c *Converter) ImageOCREngine() OCREngine {
	if c == nil {
		return nil
	}
	return c.imageOCREngine
}

// Context 返回本次转换的取消信号，永不为 nil。
func (c *Converter) Context() context.Context {
	if c == nil || c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// checkCancelled 是处理检查点：优先原样返回取消错误，再复查本次选页的导出权限与有效期。
//
// 约定：取消类错误原样返回 ctx.Err()，不包装。调用方要区分 context.Canceled
// （服务关停，任务该重排）与 context.DeadlineExceeded（任务超时，该重试），
// 一旦被包成"转换失败: context canceled" 这个区分就没了。
func (c *Converter) checkCancelled() error {
	if err := c.Context().Err(); err != nil {
		return err
	}
	if c == nil {
		return nil
	}
	return c.checkPermissions()
}

// resultError 覆盖阶段内包装过的取消错误，也检查最后一次输出或关闭期间的取消。
func (c *Converter) resultError(err error) error {
	if canceled := c.Context().Err(); canceled != nil {
		return canceled
	}
	return err
}

// SofficePath 返回配置的 LibreOffice 可执行文件路径；为空表示自动查找。
func (c *Converter) SofficePath() string {
	if c == nil {
		return ""
	}
	return c.sofficePath
}

// XpstopdfPath 返回配置的 xpstopdf 可执行文件路径；为空表示自动查找。
func (c *Converter) XpstopdfPath() string {
	if c == nil {
		return ""
	}
	return c.xpstopdfPath
}

// OfficeTimeout 返回 Office 文档转换超时时间；为 0 表示使用默认值。
func (c *Converter) OfficeTimeout() time.Duration {
	if c == nil {
		return 0
	}
	return c.officeTimeout
}

// ChromePath 返回配置的 Chrome/Chromium 可执行文件路径；为空表示自动查找。
func (c *Converter) ChromePath() string {
	if c == nil {
		return ""
	}
	return c.chromePath
}

// Paper 返回输出纸张设置。
func (c *Converter) Paper() Paper {
	if c == nil {
		return DefaultPaper()
	}
	return c.paper
}

// PrintBackground 返回是否打印背景。
func (c *Converter) PrintBackground() bool {
	if c == nil {
		return true
	}
	return c.printBackground
}

// AllowRemoteResources 返回是否允许加载外部资源。
func (c *Converter) AllowRemoteResources() bool {
	if c == nil {
		return false
	}
	return c.allowRemote
}

// NoSandbox 返回是否禁用 Chrome 沙箱。
func (c *Converter) NoSandbox() bool {
	if c == nil {
		return false
	}
	return c.noSandbox
}

// TempDir 返回外部转换工具使用的临时文件根目录；
// 为空表示使用系统临时目录。
func (c *Converter) TempDir() string {
	if c == nil {
		return ""
	}
	return c.tempDir
}

// TempInputLimit 返回非路径输入的临时文件大小上限；0 表示不限制。
func (c *Converter) TempInputLimit() int64 {
	if c == nil {
		return 0
	}
	return c.tempInputLimit
}

// DOCXTables 返回 OFD 转 DOCX 时是否识别并输出表格，默认开启。
func (c *Converter) DOCXTables() bool {
	if c == nil {
		return true
	}
	return !c.docxTablesOff
}

// DOCXImages 返回 OFD 转 DOCX 时是否内嵌图片，默认开启。
func (c *Converter) DOCXImages() bool {
	if c == nil {
		return true
	}
	return !c.docxImagesOff
}

// DOCXAnnotations 返回 OFD 转 DOCX 时是否保留批注层的文字，默认剔除。
func (c *Converter) DOCXAnnotations() bool {
	if c == nil {
		return false
	}
	return c.docxAnnotations
}

// htmlTextLayer 返回 HTML 输出是否附带透明文字层，默认开启。
func (c *Converter) htmlTextLayer() bool {
	if c == nil {
		return true
	}
	return !c.htmlTextLayerOff
}

// MarkdownTables 返回 OFD 转 Markdown 时是否识别并输出表格，默认关闭。
func (c *Converter) MarkdownTables() bool {
	if c == nil {
		return false
	}
	return c.markdownTables
}
