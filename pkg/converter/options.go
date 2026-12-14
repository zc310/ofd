package converter

import (
	"image"
	"image/color"
	"io"
	"strings"
	"time"

	"github.com/zc310/ofd/internal/render/geom"
)

// WithFormat 按注册的格式名（或别名）设置输出格式。
func WithFormat(format string) Option {
	return func(c *Converter) {
		c.format = strings.ToLower(strings.TrimSpace(format))
	}
}

// Thumbnail 设置缩略图大小
func Thumbnail(s int) Option {
	return func(c *Converter) {
		c.thumbnail = s
	}
}

// Writer 设置文件写入器
// 转换器在每页输出结束后关闭返回的写入器；关闭失败会使转换失败。
// 写入与关闭同时失败时返回写入错误。
func Writer(f func(page int) (io.WriteCloser, error)) Option {
	return func(c *Converter) {
		c.fileWriter = f
	}
}

// ImageWriter 设置图像写入器
func ImageWriter(f func(page int, img image.Image) error) Option {
	return func(c *Converter) {
		c.imageWriter = f
	}
}

// DPI 设置DPI
func DPI(dpi float64) Option {
	return func(c *Converter) {
		c.dpi = geom.DPI(dpi)
	}
}

// PNG 设置为PNG格式
func PNG() Option { return WithFormat("png") }

// PNGCompressionLevel 设置 PNG 输出的无损压缩级别：1 优先速度，9 优先压缩率，
// 0 使用 PNG 编码器的默认压缩级别。超出 0–9 时，OFD 转 PNG 在解析输入及写出前返回错误。
// 该选项作用于 PNG 字节输出；ImageWriter 回调接收的原始图像不受影响。
func PNGCompressionLevel(level int) Option {
	return func(c *Converter) {
		c.pngCompressionLevel = level
	}
}

// JPG 设置为JPEG格式
func JPG() Option { return WithFormat("jpeg") }

// WEBP 设置为 WebP 格式；使用质量 90 的有损编码并保留透明通道。
func WEBP() Option { return WithFormat("webp") }

// ImageOCR 设置图片导入时是否启用 OCR。默认关闭。
func ImageOCR(enabled bool) Option {
	return func(c *Converter) { c.imageOCREnabled = enabled }
}

// WithImageOCREngine 设置图片导入的 OCR 引擎；还需使用 ImageOCR 启用识别。
func WithImageOCREngine(engine OCREngine) Option {
	return func(c *Converter) { c.imageOCREngine = engine }
}

// ImageOCRLanguage 设置图片导入使用的 OCR 语言。
func ImageOCRLanguage(language string) Option {
	return func(c *Converter) { c.imageOCRLanguage = strings.TrimSpace(language) }
}

// SVG 设置为 SVG 格式
func SVG() Option { return WithFormat("svg") }

// HTMLPNG 设置 HTML 页面使用内嵌 PNG 图片。
func HTMLPNG() Option {
	return func(c *Converter) {
		c.htmlImageFormat = "png"
	}
}

// HTMLJPG 设置 HTML 页面使用内嵌 JPG 图片。
func HTMLJPG() Option {
	return func(c *Converter) {
		c.htmlImageFormat = "jpg"
	}
}

// HTMLWEBP 设置 HTML 页面使用内嵌 WebP 图片，质量为 90，保留透明通道。
func HTMLWEBP() Option {
	return func(c *Converter) {
		c.htmlImageFormat = "webp"
	}
}

// HTMLSVG 设置 HTML 页面使用内嵌 SVG 内容。
func HTMLSVG() Option {
	return func(c *Converter) {
		c.htmlImageFormat = "svg"
	}
}

// BgColor 设置背景颜色
func BgColor(bg color.Color) Option {
	return func(c *Converter) {
		c.bgColor = bg
	}
}

// PageCache 设置页面缓存的最大页数和估算最大字节数；0 表示使用解析器默认值。
func PageCache(capacity int, maxBytes int64) Option {
	return func(c *Converter) {
		c.pageCacheCapacity = capacity
		c.pageCacheBytes = maxBytes
	}
}

// Page 设置全局页码，从 1 开始；0 表示处理全部页面。
func Page(page int) Option {
	return func(c *Converter) {
		c.page = page
	}
}

// ParallelRendering 控制 PDF 和多页 PNG 的并行渲染，默认关闭。
// PNG 仅在默认渲染后端且只使用 Writer 时并行，仍按页序写出和关闭。
func ParallelRendering(enabled bool) Option {
	return func(c *Converter) {
		c.parallelRendering = enabled
	}
}

// PDFEmbedExternalFonts 控制 OFD 转 PDF 时是否嵌入系统或注册的回退字体。
// 默认关闭：外部字体由 PDF 阅读器查找或替换；OFD 内嵌字体仍会嵌入。
func PDFEmbedExternalFonts(enabled bool) Option {
	return func(c *Converter) {
		c.pdfEmbedExternalFonts = enabled
	}
}

// PDFLossyImages 允许 OFD 转 PDF 时将图片颜色数据编码为 JPEG，默认关闭。
// 已有 JPEG 尽量保留原始编码；透明蒙版仍无损保存，不影响文字和矢量图形。
// 新编码 JPEG 使用 Go 标准库默认质量 75；本选项不控制 PDF 导入或 PNG/JPG 输出。
func PDFLossyImages(enabled bool) Option {
	return func(c *Converter) {
		c.pdfLossyImages = enabled
	}
}

// WithSoffice 设置 LibreOffice 可执行文件路径，供 Office 文档导入使用；
// 为空时按 OFD_SOFFICE、PATH 和常见安装路径自动查找。
func WithSoffice(path string) Option {
	return func(c *Converter) {
		c.sofficePath = strings.TrimSpace(path)
	}
}

// WithXpstopdf 设置 xpstopdf 可执行文件路径，供 XPS 输入使用；为空时按
// OFD_XPSTOPDF 和 PATH 自动查找。
func WithXpstopdf(path string) Option {
	return func(c *Converter) {
		c.xpstopdfPath = strings.TrimSpace(path)
	}
}

// WithOfficeTimeout 设置外部工具（Office/HTML/EML/SVG/XPS）转换超时；0 使用默认值。
func WithOfficeTimeout(timeout time.Duration) Option {
	return func(c *Converter) {
		c.officeTimeout = timeout
	}
}

// WithPaperSize 按名称设置输出纸张尺寸，支持 A4、A3、A5、Letter、Legal、B5、16开。
func WithPaperSize(name string) Option {
	return func(c *Converter) {
		paper, err := PaperByName(name)
		if err != nil {
			return
		}
		c.paper.Width = paper.Width
		c.paper.Height = paper.Height
	}
}

// WithPaperDimensions 以毫米设置自定义纸张尺寸。
func WithPaperDimensions(width, height float64) Option {
	return func(c *Converter) {
		if width > 0 && height > 0 {
			c.paper.Width = width
			c.paper.Height = height
		}
	}
}

// WithLandscape 设置横向打印。
func WithLandscape(landscape bool) Option {
	return func(c *Converter) {
		c.paper.Landscape = landscape
	}
}

// WithPrintBackground 设置是否打印背景颜色和图片（默认开启）。
func WithPrintBackground(enabled bool) Option {
	return func(c *Converter) {
		c.printBackground = enabled
	}
}

// WithAllowRemoteResources 设置是否允许加载外部资源（默认禁止，仅允许本地与
// data: 资源）。HTML/MHTML、EML 与 Markdown 转换使用；EML 正文仅允许 data 图片及可选 HTTP(S) 图片。
// Markdown 导入默认跳过远程图片，开启后下载公网 HTTP(S) 图片，受连接 10s、整体 30s 超时
// 及既有单图/累计字节预算约束。
func WithAllowRemoteResources(enabled bool) Option {
	return func(c *Converter) {
		c.allowRemote = enabled
	}
}

// WithChrome 设置 Chrome/Chromium 可执行文件路径，供 HTML/MHTML/EML/SVG 导入使用；
// 为空时按 OFD_CHROME、PATH 和常见安装路径自动查找。
func WithChrome(path string) Option {
	return func(c *Converter) {
		c.chromePath = strings.TrimSpace(path)
	}
}

// WithChromeNoSandbox 设置是否禁用 Chrome 沙箱。容器或 root 环境下可能需要，
// 但会降低安全性，默认关闭。
func WithChromeNoSandbox(enabled bool) Option {
	return func(c *Converter) {
		c.noSandbox = enabled
	}
}

// WithTempDir 设置外部工具（LibreOffice/Chrome）转换使用的临时文件根目录；
// 为空表示使用系统临时目录。目录不存在时会按需创建子目录。
func WithTempDir(dir string) Option {
	return func(c *Converter) {
		c.tempDir = strings.TrimSpace(dir)
	}
}

// WithTempInputLimit 限制 Office、HTML/MHTML、XPS 的 []byte/io.Reader 临时输入字节数。
// 默认不限制；maxBytes 为 0 或负值时不限制。路径输入不受此选项影响。
func WithTempInputLimit(maxBytes int64) Option {
	return func(c *Converter) {
		c.tempInputLimit = max(0, maxBytes)
	}
}

// WithMarkdownTables 设置 OFD 转 Markdown 时是否识别并输出表格，默认关闭。
// 表格识别基于文字位置（X 对齐与空白间隔），对无边框表格有效，但双栏正文、
// 公式排版等也可能被误判，因此默认关闭，按需开启。
func WithMarkdownTables(enabled bool) Option {
	return func(c *Converter) {
		c.markdownTables = enabled
	}
}

// WithHTMLTextLayer 设置 HTML 输出是否附带透明文字层，默认开启。
//
// 文字层让页面里的文字可选中、可被浏览器内查找、可被屏幕阅读器朗读，而视觉
// 仍由页面图像承担。它不内嵌字体，字号用容器查询单位随页面缩放，因此对
// 产物体积几乎没有影响。文字度量由浏览器用系统字体完成，与 OFD 版面可能有
// 细微偏差；关闭后回到纯图像输出。
func WithHTMLTextLayer(enabled bool) Option {
	return func(c *Converter) {
		c.htmlTextLayerOff = !enabled
	}
}

// WithDOCXTables 设置 OFD 转 DOCX 时是否识别并输出表格，默认开启。
// 识别复用 Markdown 的几何推断（X 对齐与空白间隔），而 DOCX 里表格带框线与
// 单元格边界，一旦误判比纯文字输出更难接受，因此默认开启、允许关闭。
func WithDOCXTables(enabled bool) Option {
	return func(c *Converter) {
		c.docxTablesOff = !enabled
	}
}

// WithDOCXImages 设置 OFD 转 DOCX 时是否内嵌图片，默认开启。
// 只内嵌 WordprocessingML 能直接承载的栅格格式；SVG 等矢量图片会被跳过，
// 因为转成位图会损失清晰度。每页最多内嵌 64 张，避免整版图片类的文档产出
// 体量失控的文件。
func WithDOCXImages(enabled bool) Option {
	return func(c *Converter) {
		c.docxImagesOff = !enabled
	}
}

// WithDOCXAnnotations 设置 OFD 转 DOCX 时是否保留批注层的文字，默认剔除。
// 批注承载的是叠加在正文上的标记——整页水印、电子印章、签章位置、阅读批注。
// 实测保密宣传册首页的「保密资料」水印由 81 个批注文字对象组成，同页真实正文
// 只有 5 个，不剔除时每个段落都会被水印文字淹没。需要保留叠加层时打开它。
func WithDOCXAnnotations(enabled bool) Option {
	return func(c *Converter) {
		c.docxAnnotations = enabled
	}
}

// WithPassword 设置加密输入文档的打开口令。
//
// 目前只作用于 PDF 输入：口令交给 pdfcpu 用于解密，OFD 的包级加密尚不支持。
// 空口令表示未提供，此时遇到加密文档会报"该文档已加密"，而不是给出一个
// 难以理解的解析失败。
func WithPassword(password string) Option {
	return func(c *Converter) {
		c.inputPassword = password
	}
}

// RasterBackend 指定 PNG/JPG/WebP 输出使用的栅格后端名（如 "canvas"）。
// 仅对 PNG/JPEG/WebP 生效；空字符串表示使用 canvas 矢量
// 表面光栅化（默认）。使用其他后端需要先注册相应工厂。
func RasterBackend(name string) Option {
	return func(c *Converter) { c.rasterBackend = name }
}
