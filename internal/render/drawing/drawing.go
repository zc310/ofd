// Package drawing 定义绘制后端契约、注册表，以及 render
// 核心与各实现包共享的公共契约类型（字体、矢量输出、SVG 场景等）。
//
// render 的页面绘制代码面向 DrawContext；后端插件实现该接口并通过 RegisterBackend 注册后，
// 由 render.NewBackend 按名创建。把契约放在本包，使插件包只需依赖 geom 与
// 本包，不必依赖 render。geom 几何类型复用 canvas，各后端自行实现绘制。
//
// 字体、PDF、矢量表面、离屏表面及 SVG 的工厂统一在本包注册。取得工厂快照后
// 在锁外调用，主渲染包负责页面租约和文档资源生命周期，后端无需导入主渲染包。
package drawing

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
)

// BackendCanvas 使用 tdewolff/canvas 光栅器，是供 render.NewBackend /
// Document.RasterizePage 使用的默认后端标识。
const (
	BackendCanvas = "canvas"
)

// DrawContext 是 OFD 页面绘制所依赖的最小操作面，使用 geom 的共享几何类型
// 和 OFD 画笔。canvas 后端直接消费路径，其余后端扫描路径段并采样渐变。
// 页面坐标遵循 GB/T 33190—2016 §8.1.3—8.1.5：左上原点、X 向右、Y 向下，
// 单位为毫米。后端负责映射到设备空间，不要求核心按页面高度翻转图元。
type DrawContext interface { //nolint:interfacebloat // 后端必须实现完整绘制状态及图元操作，保持单一契约。
	// Push/Pop 保存并恢复当前样式与变换。
	Push()
	Pop()

	// Translate/Scale 修改当前变换（文档坐标 → 设备坐标）。
	Translate(x, y float64)
	Scale(sx, sy float64)

	// Transform 用给定矩阵右乘当前变换。Translate/Scale 无法表达倾斜
	// （shear）等含非等比缩放的变换，文字图元的 CTM 必须用它才能完整生效。
	Transform(m geom.Matrix)

	// CurrentMatrix 返回从当前用户空间到后端 Y 向上逻辑空间的完整矩阵，
	// 包括后端的页面轴向转换；用于拼装 RenderImage 等绝对矩阵。
	CurrentMatrix() geom.Matrix

	// SetFillColor 设置纯色填充。SetFillGradient 设置渐变填充。
	SetFillColor(c color.Color)
	SetFillGradient(g geom.Gradient)

	// SetFillPaint 设置填充画笔（颜色或渐变）。
	SetFillPaint(fillPaint geom.Paint)

	// ClearFill 清除填充。
	ClearFill()

	// SetStrokeColor 设置纯色描边。SetStrokeGradient 设置描边渐变。
	SetStrokeColor(c color.Color)
	SetStrokeGradient(g geom.Gradient)

	// ClearStroke 清除描边。
	ClearStroke()

	// CopyStrokeToFill 把当前描边样式复制为填充样式。
	CopyStrokeToFill()

	// SetStrokeWidth 设置描边宽度。SetDashes 设置虚线数组。
	SetStrokeWidth(w float64)
	SetDashes(offset float64, dashes ...float64)
	SetStrokeCapper(capper geom.Capper)
	SetStrokeJoiner(join geom.Joiner)

	// StrokeWidth/StrokeCapper/StrokeJoiner 读回当前描边样式。
	StrokeWidth() float64
	StrokeCapper() geom.Capper
	StrokeJoiner() geom.Joiner

	// SetFillRule 设置填充规则（geom.NonZero / geom.EvenOdd）。
	SetFillRule(rule geom.FillRule)

	// DrawPath 按当前样式绘制路径（x,y 为路径的平移到画布的偏移）。
	DrawPath(x, y float64, p *geom.Path)

	// DrawImage 在左上角 (x,y) 绘制正向图片；dpmm 是每毫米源图像素数。
	DrawImage(img image.Image, x, y float64, dpmm float64)

	// RenderImage 按绝对后端矩阵绘制预渲染图片，不再叠加当前变换。
	// 图片局部空间为左下原点、Y 向上的像素坐标；通常用
	// CurrentMatrix().Mul(图片局部空间到 OFD 页面空间的矩阵) 构造 m。
	RenderImage(img image.Image, m geom.Matrix)
}

// ImageClipper 绘制带原生裁剪的图片。可选的 ImageClipper() 方法返回 nil
// 表示使用软件裁剪，核心据此决定是否将图元透明度与覆盖率合成到同一张图。
type ImageClipper func(image.Image, geom.Matrix, *geom.Path)

// DarkenImageRenderer 以变暗模式绘制图片；矩阵和可选裁剪沿用 RenderImage/ImageClipper。
type DarkenImageRenderer interface {
	RenderImageDarken(img image.Image, matrix geom.Matrix, clip *geom.Path)
}

// DarkenDrawer 在回调中以变暗模式绘制图元，回调结束后恢复普通混合。
type DarkenDrawer interface {
	WithDarken(draw func())
}

// MultiplyImageDrawer 以正片叠底绘制图片，位置与分辨率沿用 DrawImage。
// 后端保留源透明度，不修改共享图片。
type MultiplyImageDrawer interface {
	DrawImageMultiply(img image.Image, x, y, dpmm float64)
}

// MultiplySurfaceDrawer 将矢量表面以正片叠底绘制到当前变换，保留路径及文字。
type MultiplySurfaceDrawer interface {
	DrawSurfaceMultiply(surface VectorSurface) bool
}

// SealSurfaceDrawer 保留印章来源，供 PDF 将其文字与正文的提取布局分开。
// 表面的坐标与正片叠底绘制相同，不支持时由调用方回退。
type SealSurfaceDrawer interface {
	DrawSealSurface(surface VectorSurface) bool
}

// Backend 是可切换的页面栅格化后端：以 DrawContext 接口接收 OFD 页面
// 绘制指令，绘制结束后把结果取回为标准 RGBA 图像。
type Backend interface {
	DrawContext
	// Raster 返回当前后端绘制的全部内容对应的 RGBA 图像。
	Raster() *image.RGBA
}

// BackendFactory 创建后端实例，由各后端插件包通过 RegisterBackend 注册。
// width/height 为页面物理尺寸（mm），resolution 为输出分辨率。
type BackendFactory func(width, height float64, resolution geom.Resolution) (Backend, error)

var (
	backendMu            sync.RWMutex
	backendByName        = map[string]BackendFactory{}
	errEmptyBackendName  = errors.New("渲染后端名称不能为空")
	errNilBackendFactory = errors.New("的工厂函数为空")
	errBackendRegistered = errors.New("已注册")
)

// RegisterBackend 注册一个可按名字创建的渲染后端，供 render.NewBackend 使用。
// 插件包在自己的 init() 里调用本函数。重复注册同名后端返回错误。
func RegisterBackend(name string, factory BackendFactory) error {
	if name == "" {
		return errEmptyBackendName
	}
	if factory == nil {
		return fmt.Errorf("渲染后端 %q %w", name, errNilBackendFactory)
	}
	backendMu.Lock()
	defer backendMu.Unlock()
	if _, dup := backendByName[name]; dup {
		return fmt.Errorf("渲染后端 %q %w", name, errBackendRegistered)
	}
	backendByName[name] = factory
	return nil
}

// RegisterOrReplaceBackend 注册后端；若同名已注册则替换。供“用另一实现提供
// 同名后端”的插件使用。
func RegisterOrReplaceBackend(name string, factory BackendFactory) error {
	if name == "" {
		return errEmptyBackendName
	}
	if factory == nil {
		return fmt.Errorf("渲染后端 %q %w", name, errNilBackendFactory)
	}
	backendMu.Lock()
	defer backendMu.Unlock()
	backendByName[name] = factory
	return nil
}

// LookupBackend 返回已注册的后端工厂与是否存在的标志。
func LookupBackend(name string) (BackendFactory, bool) {
	backendMu.RLock()
	defer backendMu.RUnlock()
	factory, ok := backendByName[name]
	return factory, ok
}

// RegisteredBackends 返回当前已注册的后端名称（包括已注册的 canvas），
// 按名称排序，主要用于错误提示。
func RegisteredBackends() []string {
	backendMu.RLock()
	defer backendMu.RUnlock()
	names := make([]string, 0, len(backendByName))
	for name := range backendByName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// BackendNames 返回全部已注册后端名称，用于错误提示。
func BackendNames() []string { return RegisteredBackends() }

// BackendPluginPath 返回后端名对应的插件包路径片段。
func BackendPluginPath(name string) string {
	return "github.com/zc310/ofd/internal/render/backends/" + name
}

// JoinNames 用「、」连接后端名列表。
func JoinNames(names []string) string { return strings.Join(names, "、") }

// 共享的公共契约类型：字体、矢量输出、SVG 场景等，与后端契约同处本包。

// CTColor 是解析后的绘制颜色：固定值颜色（HasValue）或渐变。Value 用值类型
// 内联，避免每次 updateCtColor 都堆分配 *color.RGBA 与 *CTColor。
type CTColor struct {
	Value    color.RGBA
	HasValue bool
	Gradient geom.Gradient
}

// FontFamily 是已解析的字体族句柄。具体字体引擎实现它；核心绘制代码只通过
// 该句柄取字体面，不依赖具体引擎类型。
type FontFamily interface {
	Name() string
}

// FontFace 是一次字号与样式确定的字体面，供文字度量与字形轮廓绘制使用。
type FontFace interface {
	// ToPath 返回按字体整形后的单行文本轮廓路径（y 向上字号坐标系）。
	// 返回值可能来自字体缓存，调用方须先 Copy 再修改。
	ToPath(value string) *geom.Path
	// DirectPath 返回按字形 ID 直接映射的轮廓路径；无法映射时返回 nil。
	// 返回值与 ToPath 一样视为只读。
	DirectPath(value string) *geom.Path
	// TextWidth 返回文本的排版宽度（毫米）。
	TextWidth(value string) float64
	// GlyphIndex 返回 Unicode 码位对应的字形 ID；缺失返回 0。
	GlyphIndex(r rune) uint16
	// IsCFF 判断底层字体是否为 CFF 轮廓。
	IsCFF() bool
	// Fill 返回字体面携带的画笔（颜色或渐变）。
	Fill() geom.Paint
	// Size 返回字号（点）。
	Size() float64
	// VerticalMetrics 返回该字体面的上伸与下延（非负毫米），用于文字覆盖层的
	// 排版行框，不表示单个字形的轮廓边界；不支持时返回 0, 0，调用方按 EM 框处理。
	VerticalMetrics() (ascent float64, descent float64)
	// ShapedRun 返回引擎整形的单行文本；不支持时返回 nil。
	ShapedRun(value string) TextRun
}

// TextRun 是字体引擎整形的单行文本，对核心不透明。
type TextRun any

// FontEngine 是文档字体解析与字体面创建的引擎接口。
type FontEngine interface {
	// LoadFont 解析指定字体资源并返回字体族句柄。
	LoadFont(id spec.StRefID) (FontFamily, error)
	// FaceObject 创建字体面并返回缺字回退后实际使用的字体族。
	// 创建本身不做整形；访问字体面前须持有返回族的 RenderLock。
	FaceObject(family FontFamily, object spec.TextObject, fill *CTColor) (FontFace, FontFamily)
	// RenderLock 返回串行化该字体族渲染的互斥锁。
	RenderLock(family FontFamily) *sync.Mutex
	// Close 释放该实例持有的字体资源。渲染文档关闭时调用，使无主的字体族
	// 能被回收——字体很重，一个 CJK 字体约 50 MB。实现必须幂等。
	Close()
	// RegisterPageGlyphs 扫描页面文字并登记 Unicode→字形映射。
	RegisterPageGlyphs(doc *parser.Document, page *parser.Page, content *models.PageContent)
	// UseFallbackFont 使引擎在缺失字体时使用已全局注册的回退字体族。
	UseFallbackFont(family string) error
	// RemoveFallbackFont 取消先前登记的回退字体族，使缺失字体恢复内嵌/默认字体。
	RemoveFallbackFont(family string)
	// FallbackFontFamily 返回为文档字体选择的外部字体族。
	FallbackFontFamily(id spec.StRefID) string
	// HasLoadedEmbeddedFont 判断文档字体是否解析为可用且已加载的内嵌字体。
	HasLoadedEmbeddedFont(id spec.StRefID) bool
}

// VectorSurface 是页面绘制得到的矢量表面：既可按分辨率栅格化为位图，也可
// 序列化为 SVG 等矢量格式。
type VectorSurface interface {
	// Width/Height 返回页面物理尺寸（mm）。
	Width() float64
	Height() float64
	// Write 以 format 指定的矢量格式写出单页内容，支持 "svg"。
	Write(w io.Writer, format string) error
	// Rasterize 按分辨率栅格化为标准 RGBA。dst 非空时原地调整尺寸、清空
	// 像素并按需扩容，返回 dst；为空时返回新图像。调用方负责独占 dst，
	// 上一页图像使用完毕后才能将它用于下一页。
	Rasterize(resolution geom.Resolution, dst *image.RGBA) *image.RGBA
}

// PDFOptions 控制 PDF 文档输出。
type PDFOptions struct {
	Compress           bool   // 压缩内容流
	SubsetFonts        bool   // 子集化 TrueType 字体
	EmbedExternalFonts bool   // 将文档外部的回退字体嵌入 PDF
	LossyImages        bool   // 图片使用有损编码
	Producer           string // PDF 元数据中的 Producer；为空时使用写入器默认值
	CreationDate       string // PDF 创建日期字符串
	ModDate            string // PDF 修改日期字符串；空值表示省略
	OmitCreationDate   bool   // 未指定创建日期时不写当前时间
}

// DestType 是内部跳转目标的位置类型，与 OFD 的 Dest@Type 一一对应。
type DestType int

const (
	// DestFit 让目标页整页适配窗口，不指定位置。
	DestFit DestType = iota
	// DestFitH 让目标页高度适配窗口，并滚动到 Top。
	DestFitH
	// DestFitV 让目标页宽度适配窗口，并滚动到 Left。
	DestFitV
	// DestXYZ 定位到目标页的 (Left, Top)，缩放沿用当前值。
	DestXYZ
	// DestFitR 把目标页的 Left/Top/Right/Bottom 矩形适配窗口。
	DestFitR
)

// LinkTarget 描述内部跳转的目标位置。
type LinkTarget struct {
	// Name 是锚点名，全文档唯一；PDF 通过文档名称树解析它。同一目标位置的不同
	// 链接应共用同名锚点，名称树会自然去重。
	Name string
	// Page 是目标页在输出中的页序号（从 0 起）。实现方应校验它落在实际写出的
	// 页数范围内。
	Page int
	// Type 决定下面哪些分量有意义。
	Type DestType
	// Left/Top/Right/Bottom 是目标位置，单位 mm，原点在目标页左上角。
	Left, Top, Right, Bottom float64
	// Zoom 是 DestXYZ 的缩放倍率；0 表示保持阅读器当前缩放。
	Zoom float64
	// PageHeight 是目标页高度（mm），用于把 OFD 的左上角原点换算成 PDF 的
	// 左下角原点。
	PageHeight float64
}

// PageLink 是页面上一个可点击热区，坐标为距页顶的毫米值。
//
// URI 与 Target 二选一：URI 非空表示外部链接，否则由 Target 表达内部跳转。
type PageLink struct {
	// ObjectID 与 InComposite 供交互层保留复合单元内热区的来源。
	ObjectID    uint64
	InComposite bool
	// URI 是外部链接地址。
	URI string
	// Target 是内部跳转目标，为 nil 时本条是外部链接。
	Target *LinkTarget
	// X、Y 为热区左上角距页顶的距离，Width、Height 为热区尺寸。
	X, Y, Width, Height float64
	// Region 是相对热区归一化的 SVG 路径；PDF 后端当前使用外接矩形。
	Region string
}

// Rect 把热区换算成以页面左下角为原点、y 向上的矩形，宽高为正。
//
// PDF 坐标系原点在左下角且 y 向上，而 OFD 坐标距页顶向下；真实文档的 Boundary
// 存在负宽高（internal/models 的 Boundary 注释对此有说明），换算时用 min/max
// 归一化，不能直接交换两端。
func (l PageLink) Rect(pageHeight float64) (float64, float64, float64, float64) {
	return math.Min(l.X, l.X+l.Width),
		pageHeight - math.Max(l.Y, l.Y+l.Height),
		math.Max(l.X, l.X+l.Width),
		pageHeight - math.Min(l.Y, l.Y+l.Height)
}

// PageOutline 是文档大纲中的一个条目，按文档顺序排列。
type PageOutline struct {
	// Title 是条目标题。
	Title string
	// Level 是嵌套层级，0 为顶层。条目之间的层级差决定树的形状，因此被丢弃的
	// 条目不应在层级里留下空洞。
	Level int
	// Target 是条目指向的位置，为 nil 表示该条目没有可用的页面目标。
	Target *LinkTarget
	// URI 非空表示外部链接，与 Target 二选一。
	URI string
}

// PDFDocument 是中性的 PDF 多页文档写入器：按页序逐页加入矢量表面。
type PDFDocument interface {
	// AddPage 写入一页矢量内容，并把这页的外部链接热区一并挂到该页注解上。
	// links 可以为空。链接与页面内容在同一次调用里交给实现，避免实现方依赖
	// 「必须在开始下一页之前调用 AddLink」这类隐式时序约定。
	AddPage(page VectorSurface, links []PageLink) error
	// AddOutlines 写入文档大纲。大纲是文档级的而非页面级的，实现方需要等信息
	// 齐备后再写，因此与 AddPage 分开调用；必须在至少一页写入之后、Close 之前
	// 调用，因为此时才存在可绑定的目标页。
	AddOutlines(outlines []PageOutline) error
	// Close 幂等并保留首次关闭错误；关闭后不再接受页面或大纲。
	Close() error
}

// SVGScene 是与绘制库无关的已解析 SVG 场景。
type SVGScene interface {
	Width() float64
	Height() float64
	Rasterize(resolution geom.Resolution) image.Image
	RenderVector(ctx any, matrix geom.Matrix) bool
}

// SVGParser 将 SVG 数据解析为共享场景，串行化保护由资源层负责。
type SVGParser func([]byte) (SVGScene, error)

// FontStyle 是与具体字体引擎无关的字重/斜体样式，取值与 canvas.FontStyle
// 保持一致，便于无损转换。各引擎实现把它映射到自己的样式表示。
type FontStyle int

// FontRegular 是常规字重；同组常量表示与 canvas 一致的字重和斜体位。
const (
	FontRegular FontStyle = iota
	FontThin
	FontExtraLight
	FontLight
	FontMedium
	FontSemiBold
	FontBold
	FontExtraBold
	FontBlack
)

// FontItalic 是可与任意字重组合的斜体标记。
const FontItalic FontStyle = 1 << 8

// Italic 判断是否斜体。
func (s FontStyle) Italic() bool { return s&FontItalic != 0 }

// Weight 返回字重部分。
func (s FontStyle) Weight() FontStyle { return s & 0xFF }

// CSS 返回对应的 CSS 字重值。
func (s FontStyle) CSS() int {
	switch s.Weight() {
	case FontRegular, FontItalic:
		return 400
	case FontThin:
		return 100
	case FontExtraLight:
		return 200
	case FontLight:
		return 300
	case FontMedium:
		return 500
	case FontSemiBold:
		return 600
	case FontBold:
		return 700
	case FontExtraBold:
		return 800
	case FontBlack:
		return 900
	default:
		return 400
	}
}
