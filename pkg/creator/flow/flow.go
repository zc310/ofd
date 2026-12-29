package flow

import (
	"context"
	"fmt"
	"io"

	"github.com/zc310/ofd/internal/contextio"
	layoutflow "github.com/zc310/ofd/internal/layout/flow"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/highlight"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

// Run 是段落中的文字片段，支持字体、粗体、斜体、删除线及链接。
// Text 中的 CRLF 即使跨越相邻片段或空片段，也只表示一次换行。
type Run struct {
	Text string
	// Font 引用 Options.Fonts 中的资源名；空值继承所在块的字体。
	Font   string
	Bold   bool
	Italic bool
	Strike bool
	// Code 使用 Options.CodeFont、代码文字色及底色，片段内部不自动断行。
	Code bool
	// Link 仅设置链接颜色；Href/Target 非空时无需另设。
	Link bool
	// Href 为外部链接地址；显示文字由 Text 提供，与 Target 互斥。
	Href string
	// Target 指向 Block.ID，与 Href 互斥。
	Target string
	// PageRef 显示目标内容的最终页码（默认物理页码），并可点击跳转。
	// 与 Text、Href、Target、CaptionRef、TitleRef、Footnote 互斥。
	PageRef string
	// CaptionRef 显示编号图表的标签，如 Table 1，与其他引用字段、Text、Href、Target 互斥。
	CaptionRef string
	// TitleRef 显示目标章节标题或完整图表题注，与其他引用字段、Text、Href、Target 互斥。
	TitleRef string
	// Footnote 显示脚注编号上标，使用所在文字 75% 字号并上移 0.3em；页底编号与注释齐平。
	// 与其他引用字段、Text、Href、Target 互斥。
	Footnote string
}

// TextStyle 是文字样式：Size 为磅，行高为倍率，间距与缩进为毫米。
// 非零值覆盖上层样式；零值缺省继承，可用 Set 显式覆盖。
type TextStyle struct {
	// BasedOn 引用 Options.Styles 中的命名样式，在当前字段之前应用。
	BasedOn string
	// Set 是 StyleSize 等常量的位或，用于显式设置数值零；字号和行高不允许为零。
	Set             uint32
	Font            string
	Size            float64
	LineHeight      float64
	SpaceBefore     float64
	SpaceAfter      float64
	FirstLineIndent float64
	// Align 支持 left、center、right 或 justify；justify 仅伸展自动换行的行。
	Align string
	// OverflowWrap 控制超宽片段的断行方式，空值继承上层样式或 Options。
	OverflowWrap string
	Color        *creator.Color
}

const (
	// WrapNormal 只在正常断点换行，无法放入整行的片段会导致排版错误。
	WrapNormal = "normal"
	// WrapAnywhere 在正常断点不足时允许超宽片段按完整字素换行。
	WrapAnywhere = "anywhere"
)

// 以下常量标记 TextStyle 中需要显式覆盖的数值字段。
const (
	StyleSize = uint32(1 << iota)
	StyleLineHeight
	StyleSpaceBefore
	StyleSpaceAfter
	StyleFirstLineIndent
)

// NamedStyle 是可复用的文字样式，Name 在文档内唯一且不含空白。
// Style.BasedOn 可引用其他命名样式，最多继承 64 层。
type NamedStyle struct {
	Name  string
	Style TextStyle
}

// Theme 定义正文、六级标题、图注、表格及边框的样式。
type Theme struct {
	Body TextStyle
	// Headings 按下标 0 至 5 对应一至六级标题，分别覆盖正文样式。
	Headings    [6]TextStyle
	Caption     TextStyle
	Table       TextStyle
	BorderColor *creator.Color
	HeaderFill  *creator.Color
	Callouts    CalloutTheme
}

// Options 定义页面、页边距、主题及嵌入字体。Fonts 按名称注册实际字体数据，
// FallbackFonts 按字符覆盖依次回退。FontFamilies 优先匹配同族样式，
// BoldFont 等是正文字体族的简写，缺少样式时保留可用的实际字体面。
type Options struct {
	// OverflowWrap 设置默认断行策略，空值等同于 WrapNormal。文字样式可以覆盖。
	OverflowWrap string
	// PageSize 是初始纸张尺寸，零值使用 A4；分节可覆盖后续页面。
	PageSize creator.PageSize
	// ShrinkTallImages 在图片与图注总高超过整栏时等比缩小图片，保留图注字号和间距。
	// 默认关闭，超高时返回错误。当前栏剩余空间不足时仍整块换栏或换页。
	ShrinkTallImages bool
	// 四边页边距以毫米为单位，零表示无边距；默认配置由 DefaultOptions 提供。
	MarginTop    float64
	MarginRight  float64
	MarginBottom float64
	MarginLeft   float64
	Theme        Theme
	// Official 是公文专用配置，通常通过 GBT9704Options 初始化。
	Official *Official
	// Columns 配置等宽分栏，缺省单栏；内容按从左到右的栏序流动。
	Columns Columns
	// Styles 注册可用于主题、内容块、目录条目和单元格的命名文字样式。
	Styles []NamedStyle
	// Footnotes 注册可在段落、列表和表格中引用的脚注，按首次引用顺序编号。
	Footnotes []Footnote
	// FootnoteStyle 覆盖默认脚注文字样式（9pt、1.3 倍行高）；可引用命名样式。
	FootnoteStyle *TextStyle
	// Fonts 注册排版可用字体；Build 在合并元数据后清理未引用的字体声明。
	Fonts []creator.Font
	// AllowLogicalFonts 允许没有 Data/Source 的逻辑字体，由阅读端选择字形。
	// 仅用于格式导入等兼容场景；度量使用本机候选字体及缺字估算，不保证跨环境一致。
	// 默认关闭，嵌入字体的解析及缺字检查不受影响。
	AllowLogicalFonts bool
	// CodeFont 指定行内代码和代码块使用的等宽字体资源。
	CodeFont string
	// Highlighter 指定代码高亮器；为空时使用灰色纯文本。
	Highlighter highlight.Highlighter
	// FontFaces 按字体资源名选择 TTC/OTC 中从 0 开始的字体面索引，缺省为 0。
	// 单字体文件只接受 0；排版先提取所选字体面，再测量与嵌入。
	FontFaces map[string]int
	// FontFamilies 显式关联同族字体面，粗体与斜体在各自的字体族内匹配。
	FontFamilies []FontFamily
	// FallbackFonts 按顺序指定缺字时尝试的已注册字体资源。
	FallbackFonts []string
	// 以下三个字段关联正文字体族的样式资源；显式 FontFamilies 优先。
	BoldFont       string
	ItalicFont     string
	BoldItalicFont string
	// PageNumbers 在页脚文字后追加当前显示编号与物理总页数，公文使用专用页码版式。
	PageNumbers bool
	// Header 与 Footer 是单行页眉页脚，支持 {page}、{pages}、{physical_page}、
	// {section_page}、{section_pages}；分别表示显示编号、物理总页数、物理页码、节内页序与节内总页数。
	Header string
	Footer string
	// HeaderAlign 和 FooterAlign 支持 left、center、right，默认分别靠左、居中。
	HeaderAlign, FooterAlign string
	// HeaderLine、FooterLine 在有对应文字的页面绘制版心等宽的分隔线。
	HeaderLine, FooterLine bool
	// GenerateOutlines 按标题层级生成大纲，跳转到标题最终所在页及位置。
	// 自动大纲追加在 Metadata.Outlines 之后，缺省关闭。
	GenerateOutlines bool
	// ReferencePageNumbers 选择目录与 PageRef 的显示编号：physical（默认）或 section。
	ReferencePageNumbers string
}

// FontFamily 关联同族的实际字体资源，Regular 必填，其余可省略。
// 缺少组合字体时优先使用已注册粗体，其次斜体，再保留原字体，不合成字形。
type FontFamily struct{ Regular, Bold, Italic, BoldItalic string }

// Footnote 是页底注释。ID 在脚注定义内唯一，Text 与 Runs 互斥。
// Runs 可使用文字样式及链接，但不能嵌套脚注。每条注释须与引用行、表格行组或拆分片段同栏。
type Footnote struct {
	ID    string
	Text  string
	Runs  []Run
	Style *TextStyle
}

// Block 是顺序内容块，Kind 使用 KindParagraph、KindHeading 等常量，空值等同于 KindParagraph。
// Text 与 Runs 互斥；标题默认跟随后至少两行正文，跨页段落默认前后各留两行。
// 无法在整页内满足孤行约束时允许放宽，保证排版能够完成。
type Block struct {
	// ID 是稳定内容标识，在本文档内唯一，不含空白，不能使用 __flow_ 前缀。
	ID   string
	Kind string
	Text string
	Runs []Run
	// Level 是 heading 块的标题级别，范围为 1 至 6。
	Level int
	// Marker 是 list_item 的列表标记；空值使用默认圆点。
	Marker string
	// Indent 是整块相对当前栏左边缘的缩进（毫米），作用于首行和续行。
	Indent float64
	// LeftBorderColor 为内容块添加左侧色条，额外预留 6mm；跨页和跨栏时重复。
	// quote 块复用自身预留的 6mm，不重复缩进。
	LeftBorderColor *creator.Color
	// LeadingIcon 在段落、标题或引用的第一行文字前绘制矢量图标。
	// 高度为当前字号的 1em，颜色沿用块级文字颜色，不生成额外文字。
	LeadingIcon *Icon
	// CodeLang 是 code 块的语言标签，仅绘制在第一段面板顶部；代码使用 Text。
	// 已知语言按 GitHub 浅色主题高亮；未标注或未知语言为灰色纯文本，不自动检测。
	// 超长代码行按面板宽度折行，保留原有字符和空白。
	CodeLang string
	// Style 在相应内容类型的主题样式之上覆盖；nil 沿用主题。
	Style *TextStyle
	// KeepWithNext 让当前完整块尽量与后续开头同栏，连续设置组成跟随链；显式换页或换栏优先。
	KeepWithNext bool
	// KeepTogether 在整块可放入完整一栏时尽量不拆分；超高文字块仍可续排。
	KeepTogether bool
	// PageBreakBefore 与 PageBreakAfter 强制在块前后换物理页，从新页第一栏开始。
	PageBreakBefore bool
	PageBreakAfter  bool
	// Orphans 与 Widows 分别为段落拆分后前栏、后栏的最少行数；零均表示 2。
	// 单栏时作用于相邻页面，整栏也无法满足时允许放宽；负数无效。
	Orphans int
	Widows  int
	Image   *Image
	Table   *Table
	// Fixed 是作为整体参与分页的固定图元区域。
	Fixed *Fixed
	// TOC 配置 Kind="toc" 的自动目录。
	TOC *TOC
	// Section 配置 Kind="section" 的分节块，新节从下一张实际页面开始。
	Section *Section
	// Callout 是提示容器，仅用于 Kind="callout"。
	Callout *Callout
}

// Icon 描述从左上角开始的矢量图标，Width/Height 定义原始视口比例。
// Data 使用 OFD 紧缩路径（不是 SVG path）；Rule 可为 NonZero（默认）或 Even-Odd。
type Icon struct {
	Width, Height float64
	Data          string
	Rule          string
}

// Margins 是毫米单位的页边距。
type Margins struct{ Top, Right, Bottom, Left float64 }

// Columns 定义等宽栏。Count 为 0 或 1 时单栏，支持 2 至 8 栏；Gap 为毫米单位的栏间距。
// 脚注在引用所在栏底部排版；Balance 可启用节末页栏高平衡。
type Columns struct {
	Count int
	Gap   float64
	// Balance 在节末页按合法断点重排各栏；含显式换栏的末页保持原布局。
	Balance bool
}

// Section 覆盖后续页面设置。指针为 nil 时继承前节，可显式设置空文字、false 和零边距。
// StartPageNumber 为空时接续前节，正数重新编号；PageNumberStyle 支持 decimal、roman、ROMAN。
// 首页特殊设置仅用于本节，不继承到下一节；隐藏首页页码仍占一个编号。
type Section struct {
	PageSize *creator.PageSize
	Margins  *Margins
	// Columns 为空时继承前节；Count 为 1 时恢复单栏。
	Columns             *Columns
	Header              *string
	Footer              *string
	PageNumbers         *bool
	StartPageNumber     *int
	PageNumberStyle     string
	PageNumberPrefix    *string
	FirstPageHeader     *string
	FirstPageFooter     *string
	HideFirstPageNumber bool
}

// TOC 在当前位置生成标题、图或表目录；标题目录的 MaxLevel 缺省为 3。
// Title 为空时省略目录标题；AddTOC() 无参数时使用 Contents。
type TOC struct {
	Title    string
	MaxLevel int
	// Source 选择 headings（默认）、figures 或 tables；MaxLevel 仅用于 headings。
	Source string
}

// Image 是块级图片与图注；Width/Height 为毫米，单边缺省时保持图片比例。
type Image struct {
	Data   []byte
	Width  float64
	Height float64
	// Align 为 left、center（默认）或 right，图注对齐由 Theme.Caption 控制。
	Align string
	// Fit 为 contain 或 stretch；留空时双边指定按给定尺寸拉伸，单边指定保持比例。
	// contain 把双边尺寸作为容纳框；显式 stretch 需要同时给出 Width 与 Height。
	Fit     string
	Caption string
	// Numbered 为图注添加独立连续编号，CaptionPrefix 缺省为 Figure。
	Numbered      bool
	CaptionPrefix string
}

// Fixed 将 creator 图元放入流式文档。Width/Height 及内部图元的长度和字号均为毫米。
// Width 缺省为版心宽度，Height 必须为正数；区域及下方题注整块分页，不自动缩放。
// Items 使用相对区域左上角的坐标，支持 Text、Path、Image、Composite 和 PageBlock（最多嵌套 64 层）。
// 每个图元须给出位于区域内的正数边界；文字空 Font 继承块级字体，资源通过 Options/Metadata 注册。
// 水平文字的 Value 简写按字体度量在声明高度内垂直居中，显式 TextCodes 保留原始定位。
type Fixed struct {
	Width, Height float64
	// Align 是 left（默认）、center 或 right。
	Align string
	Items []creator.Item
	// Caption 在区域下方显示图注；Numbered 与图片共用图序号，前缀缺省为 Figure。
	Caption       string
	Numbered      bool
	CaptionPrefix string
}

// Table 支持纯文本简写与合并网格。ColumnWidths 与 Columns 均为空时均分当前栏的可用宽度。
// 默认按整行或跨行关联行组分页；SplitRows 可启用普通单元格的跨页续排。
type Table struct {
	// SplitRows 按完整文字行跨页或跨栏拆分普通及 ColSpan 单元格；正文 RowSpan 不支持。
	// 各片段独立绘制四边边框、内边距和上下段间距，垂直对齐作用于片段内。
	SplitRows bool
	// KeepLastRows 在完整一栏可容纳时让最后两个正文行组同栏，适用于末行合计。
	KeepLastRows bool
	// PreferWholeRows 与 SplitRows 一起使用，优先把能在新栏放下的行整体移到新栏。
	PreferWholeRows bool
	// Header 是纯文本表头，在续页或续栏重复；Rows 是纯文本正文，均不解析 Markdown。
	Header []string
	Rows   [][]string
	// ColumnWidths 按列给出毫米单位的固定宽度，包含单元格左右内边距。
	ColumnWidths []float64
	// Grid 与 Header/Rows 互斥。按从左到右的空闲位置放置单元格，
	// 被跨行或跨列占据的位置不需要占位单元格。
	Grid [][]TableCell
	// HeaderRows 是 Grid 开头需要在续页重复的行数；合并不能跨越表头与正文边界。
	HeaderRows int
	// Columns 与 ColumnWidths 互斥；启用按内容测量的列宽分配。
	Columns []TableColumn
	// CellStyle 设置全表单元格默认外观；StripeFill 设置正文隔行底色。
	CellStyle  *CellStyle
	StripeFill *creator.Color
	// Caption 显示在表格上方，Numbered 为其添加独立连续编号。
	Caption  string
	Numbered bool
	// CaptionPrefix 缺省为 Table。RepeatCaption 在续页重复题注，后缀缺省为 (continued)。
	CaptionPrefix      string
	RepeatCaption      bool
	ContinuationSuffix string
}

// TableColumn 定义固定宽或自动列宽。宽度单位为毫米，零表示自动或不限制。
// 自动列先满足不可断内容与 MinWidth，再向内容理想宽度增长，剩余宽度按 Weight（默认 1）分配。
// Width 非零时固定宽；MaxWidth 是上限。NoWrap 保留显式换行，仅禁止自动换行。
type TableColumn struct {
	Width, MinWidth, MaxWidth, Weight float64
	NoWrap                            bool
	// Align 是 left、center、right 或 justify，单元格 Style 可覆盖。
	Align string
}

// CellStyle 定义单元格外观。空字段继承默认值，Padding 显式给出时允许零内边距。
// 默认内边距为四边 1.5mm，VerticalAlign 支持 top（默认）、middle、bottom。
type CellStyle struct {
	Fill          *creator.Color
	Padding       *Margins
	VerticalAlign string
	Borders       *CellBorders
}

// CellBorders 按侧覆盖默认边框。nil 继承，非空且 Width=0 隐藏该侧边框。
// 相邻单元格的边框各自绘制在内部，隐藏共享边时须同时隐藏两侧。
type CellBorders struct{ Top, Right, Bottom, Left *TableBorder }

// TableBorder 定义毫米单位的实色边框，Color 为空时继承主题边框颜色。
type TableBorder struct {
	Width float64
	Color *creator.Color
}

// TableCell 是带文字样式的合并单元格。Text 与 Runs 互斥。
// ColSpan/RowSpan 为零时表示 1；Style 的段间距作用于单元格文字上下方。
type TableCell struct {
	// Format 为 text（默认）或 markdown；markdown 支持行内样式、列表及分隔线，
	// 源码换行保持为强制换行。Format 与 Runs 互斥。
	Format  string
	Text    string
	Runs    []Run
	ColSpan int
	RowSpan int
	Style   *TextStyle
	// Appearance 覆盖表格默认外观。
	Appearance *CellStyle
}

// Document 保存可继续编辑的创作内容。Metadata 提供文档元数据和附加结构，
// Pages、Fonts 和 PageSize 由 Build 的排版结果生成，调用方应通过 Options 配置。
// 添加方法仅追加内容，校验和排版在 Build 或 Write 时执行。
type Document struct {
	Metadata creator.Document
	Options  Options
	Blocks   []Block
}

// MaterialTheme 返回适合 A4 报告的 Material 风格印刷主题。
// 这是独立的字号层级与间距预设；按官方角色映射的主题见 Material2Theme 与 Material3Theme。
func MaterialTheme() Theme {
	return themeFromLayout(layoutflow.MaterialTheme())
}

// Material2Theme 返回按 Material 2 Web 字体角色映射的印刷主题。
// 正文为 12pt、1.5 倍行高，六级标题为 72/45/36/25.5/18/15pt，字距沿用实际字体推进量。
// 内置 Go Regular/Bold 分别近似 Light/Medium；准确字重可通过主题的 Font 字段指定字体资源。
func Material2Theme() Theme {
	return themeFromLayout(layoutflow.Material2Theme())
}

// Material3Theme 返回按 Material 3 Web 字体角色映射的印刷主题。
// 正文为 12pt、1.5 倍行高，前四级标题使用常规字体；字距沿用实际字体推进量。
func Material3Theme() Theme {
	return themeFromLayout(layoutflow.Material3Theme())
}

// Fluent2Theme 返回借鉴 Fluent 2 Web 字体角色的紧凑印刷主题。
// 正文为 10.5pt、20/14 倍行高；默认使用内嵌 Go 字体，可通过主题字段替换。
func Fluent2Theme() Theme {
	return themeFromLayout(layoutflow.Fluent2Theme())
}

// CarbonTheme 返回按 IBM Carbon 静态字体角色映射的印刷主题。
// 正文 12pt、1.5 倍行高，表格采用紧凑的 10.5pt／13.5pt 行高；前四级标题使用常规字体。
// 内置 Go Regular/Bold 近似 Light/Semibold，可注册准确字重并覆盖主题的 Font。
func CarbonTheme() Theme {
	return themeFromLayout(layoutflow.CarbonTheme())
}

// Bootstrap5Theme 返回按 Bootstrap 5.3 默认根字号与 H1–H6 比例映射的印刷主题。
// 正文 12pt、1.5 倍行高、段后 12pt；六级标题为 30/24/21/18/15/12pt。
// 标题的 Medium 字重用 Go Bold 近似；字距沿用实际字体推进量，不按页面宽度动态缩放字号。
func Bootstrap5Theme() Theme {
	return themeFromLayout(layoutflow.Bootstrap5Theme())
}

func themeFromLayout(t layoutflow.Theme) Theme {
	result := Theme{Body: TextStyle(t.Body), Caption: TextStyle(t.Caption), Table: TextStyle(t.Table), BorderColor: t.BorderColor, HeaderFill: t.HeaderFill}
	result.Callouts = CalloutTheme{Neutral: CalloutPalette(t.Callouts.Neutral), Info: CalloutPalette(t.Callouts.Info), Warning: CalloutPalette(t.Callouts.Warning), Danger: CalloutPalette(t.Callouts.Danger), Success: CalloutPalette(t.Callouts.Success)}
	for i := range t.Headings {
		result.Headings[i] = TextStyle(t.Headings[i])
	}
	return result
}

// DefaultOptions 返回 A4、20mm 页边距与 Material 主题，并注册四种 Go 正文字体面及 Go Mono。
// 这些内置字体用于拉丁文字；中文文档请注册自己的中文字体并配置主题字体。
func DefaultOptions() Options {
	return Options{PageSize: creator.A4, MarginTop: 20, MarginRight: 20, MarginBottom: 20, MarginLeft: 20,
		Theme: MaterialTheme(), BoldFont: "Flow-Bold", ItalicFont: "Flow-Italic", BoldItalicFont: "Flow-BoldItalic", CodeFont: "Flow-Mono",
		Fonts: []creator.Font{
			{Name: "Flow-Regular", FamilyName: "Go", Data: goregular.TTF},
			{Name: "Flow-Bold", FamilyName: "Go", Bold: true, Data: gobold.TTF},
			{Name: "Flow-Italic", FamilyName: "Go", Italic: true, Data: goitalic.TTF},
			{Name: "Flow-BoldItalic", FamilyName: "Go", Bold: true, Italic: true, Data: gobolditalic.TTF},
			{Name: "Flow-Mono", FamilyName: "Go Mono", FixedWidth: true, Data: gomono.TTF},
		}}
}

// New 创建流式文档。无参数时使用 DefaultOptions；传入选项时仅采用第一个，
// 不与默认选项逐字段合并。定制配置通常先修改 DefaultOptions 的返回值。
func New(options ...Options) *Document {
	opts := DefaultOptions()
	if len(options) > 0 {
		opts = options[0]
	}
	return &Document{Metadata: creator.Document{ID: "flow"}, Options: opts}
}

// AddParagraph 添加正文段落，可传入一个块级样式覆盖。
func (d *Document) AddParagraph(text string, style ...TextStyle) {
	b := Block{Kind: KindParagraph, Text: text}
	if len(style) > 0 {
		s := style[0]
		b.Style = &s
	}
	d.Blocks = append(d.Blocks, b)
}

// AddHeading 添加 1 至 6 级标题，默认与后续正文开头保持同页。
func (d *Document) AddHeading(level int, text string) {
	d.Blocks = append(d.Blocks, Block{Kind: KindHeading, Level: level, Text: text})
}

// AddList 添加有序或无序列表，每项支持悬挂缩进与跨页。
func (d *Document) AddList(ordered bool, items []string) {
	for i, text := range items {
		marker := "•"
		if ordered {
			marker = fmt.Sprintf("%d.", i+1)
		}
		d.Blocks = append(d.Blocks, Block{Kind: KindListItem, Marker: marker, Text: text})
	}
}

// AddImage 添加图片及图注。
func (d *Document) AddImage(image Image) {
	d.Blocks = append(d.Blocks, Block{Kind: KindImage, Image: &image})
}

// AddFixed 添加固定内容块，自动为图元区域与图注预留高度。
func (d *Document) AddFixed(fixed Fixed) {
	d.Blocks = append(d.Blocks, Block{Kind: KindFixed, Fixed: &fixed})
}

// AddTable 添加可跨页并重复表头的表格。
func (d *Document) AddTable(table Table) {
	d.Blocks = append(d.Blocks, Block{Kind: KindTable, Table: &table})
}

// AddPageBreak 在后续内容之前显式换页，不创建尾部空白页。
func (d *Document) AddPageBreak() { d.Blocks = append(d.Blocks, Block{Kind: KindPageBreak}) }

// AddColumnBreak 在后续内容前换栏，最后一栏后换页；单栏时等同换页，不生成空白尾页。
func (d *Document) AddColumnBreak() { d.Blocks = append(d.Blocks, Block{Kind: KindColumnBreak}) }

// AddTOC 添加自动目录，缺省为标题目录，条目及页码都可点击。目录可以跨页或跨栏。
func (d *Document) AddTOC(options ...TOC) {
	config := TOC{Title: "Contents", MaxLevel: 3}
	if len(options) > 0 {
		config = options[0]
	}
	d.Blocks = append(d.Blocks, Block{Kind: KindTOC, TOC: &config})
}

// AddFigureList 添加带编号图片与固定图元的目录，缺省标题为 Figures，显式空标题可省略标题。
func (d *Document) AddFigureList(title ...string) {
	name := "Figures"
	if len(title) > 0 {
		name = title[0]
	}
	d.AddTOC(TOC{Title: name, Source: "figures"})
}

// AddTableList 添加带编号表格的目录，缺省标题为 Tables，显式空标题可省略标题。
func (d *Document) AddTableList(title ...string) {
	name := "Tables"
	if len(title) > 0 {
		name = title[0]
	}
	d.AddTOC(TOC{Title: name, Source: "tables"})
}

// AddSection 添加分节块，不额外生成空白尾页；节内设置持续作用到下一个分节。
func (d *Document) AddSection(section Section) {
	d.Blocks = append(d.Blocks, Block{Kind: KindSection, Section: &section})
}

// Build 完成字体解析、断行与分页，返回供预览和标准 OFD 写出共用的固定版式模型。
// 排版不修改输入。传入的 context 不得为空，取消错误可用 errors.Is 识别。
// 目录与页码引用可能触发多轮排版，每次 Build 内复用同一份字体数据快照。
// 返回模型包含整份文档页面；后续修改 Blocks 或 Options 需要重新 Build 才会生效。
func (d *Document) Build(ctx context.Context) (*creator.Document, error) {
	if ctx == nil {
		return nil, fmt.Errorf("context 不能为空")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, fmt.Errorf("文档为空")
	}
	if len(d.Metadata.Pages) > 0 || len(d.Metadata.Fonts) > 0 || d.Metadata.PageSize != (creator.PageSize{}) {
		return nil, fmt.Errorf("Metadata 中的 Pages、Fonts、PageSize 应通过流式内容和 Options 配置")
	}
	for _, text := range []string{d.Options.Header, d.Options.Footer} {
		if err := layoutflow.ValidateText(text); err != nil {
			return nil, err
		}
	}
	for i, b := range d.Blocks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		texts := []string{b.Text, b.Marker, b.CodeLang}
		for _, r := range b.Runs {
			texts = append(texts, r.Text)
		}
		if b.Image != nil {
			texts = append(texts, b.Image.Caption)
		}
		if b.Fixed != nil {
			texts = append(texts, b.Fixed.Caption)
		}
		if b.Table != nil {
			texts = append(texts, b.Table.Caption)
			texts = append(texts, b.Table.Header...)
			for _, row := range b.Table.Rows {
				texts = append(texts, row...)
			}
			for _, row := range b.Table.Grid {
				for _, cell := range row {
					texts = append(texts, cell.Text)
					for _, run := range cell.Runs {
						texts = append(texts, run.Text)
					}
				}
			}
		}
		for _, text := range texts {
			if err := layoutflow.ValidateText(text); err != nil {
				return nil, fmt.Errorf("blocks[%d]: %w", i, err)
			}
		}
	}
	// 公开创作模型转换为内部排版输入，避免内部重排状态进入公开 API。
	blocks := make([]layoutflow.Block, len(d.Blocks))
	for i, b := range d.Blocks {
		block := layoutflow.Block{ID: b.ID, Kind: b.Kind, Text: b.Text, Level: b.Level, Marker: b.Marker, Indent: b.Indent, LeftBorderColor: b.LeftBorderColor, CodeLang: b.CodeLang, KeepWithNext: b.KeepWithNext, KeepTogether: b.KeepTogether,
			PageBreakBefore: b.PageBreakBefore, PageBreakAfter: b.PageBreakAfter, Orphans: b.Orphans, Widows: b.Widows}
		if b.Callout != nil {
			c := b.Callout
			block.Callout = &layoutflow.Callout{Variant: c.Variant, Title: c.Title, Text: c.Text, ShowIcon: c.ShowIcon, Fill: c.Fill, AccentColor: c.AccentColor, BorderColor: c.BorderColor, Appearance: c.Appearance, Pagination: c.Pagination, RepeatTitle: c.RepeatTitle, ContinuationSuffix: c.ContinuationSuffix}
			for _, r := range c.Runs {
				block.Callout.Runs = append(block.Callout.Runs, layoutRun(r))
			}
			for j, child := range c.Blocks {
				if err := validateCalloutChild(child); err != nil {
					return nil, fmt.Errorf("blocks[%d].callout.blocks[%d]: %w", i, j, err)
				}
				v := layoutflow.Block{Kind: child.Kind, Text: child.Text, Marker: child.Marker, Indent: child.Indent, CodeLang: child.CodeLang}
				if child.Style != nil {
					s := layoutflow.TextStyle(*child.Style)
					v.Style = &s
				}
				for _, r := range child.Runs {
					v.Runs = append(v.Runs, layoutRun(r))
				}
				block.Callout.Blocks = append(block.Callout.Blocks, v)
			}
		}
		if b.LeadingIcon != nil {
			icon := layoutflow.Icon(*b.LeadingIcon)
			block.LeadingIcon = &icon
		}
		for _, r := range b.Runs {
			block.Runs = append(block.Runs, layoutRun(r))
		}
		if b.Style != nil {
			s := layoutflow.TextStyle(*b.Style)
			block.Style = &s
		}
		if b.Image != nil {
			image := layoutflow.Image(*b.Image)
			block.Image = &image
		}
		if b.Fixed != nil {
			fixed := layoutflow.Fixed(*b.Fixed)
			block.Fixed = &fixed
		}
		if b.TOC != nil {
			toc := layoutflow.TOC(*b.TOC)
			block.TOC = &toc
		}
		if b.Section != nil {
			s := b.Section
			block.Section = &layoutflow.Section{PageSize: s.PageSize, Header: s.Header, Footer: s.Footer, PageNumbers: s.PageNumbers, StartPageNumber: s.StartPageNumber,
				PageNumberStyle: s.PageNumberStyle, PageNumberPrefix: s.PageNumberPrefix, FirstPageHeader: s.FirstPageHeader, FirstPageFooter: s.FirstPageFooter, HideFirstPageNumber: s.HideFirstPageNumber}
			if s.Columns != nil {
				c := layoutflow.Columns(*s.Columns)
				block.Section.Columns = &c
			}
			if s.Margins != nil {
				m := layoutflow.Margins(*s.Margins)
				block.Section.Margins = &m
			}
		}
		if b.Table != nil {
			table := layoutflow.Table{SplitRows: b.Table.SplitRows, KeepLastRows: b.Table.KeepLastRows, PreferWholeRows: b.Table.PreferWholeRows,
				Header: b.Table.Header, Rows: b.Table.Rows, ColumnWidths: b.Table.ColumnWidths, HeaderRows: b.Table.HeaderRows,
				CellStyle: layoutCellStyle(b.Table.CellStyle), StripeFill: b.Table.StripeFill, Caption: b.Table.Caption, Numbered: b.Table.Numbered,
				CaptionPrefix: b.Table.CaptionPrefix, RepeatCaption: b.Table.RepeatCaption, ContinuationSuffix: b.Table.ContinuationSuffix}
			for _, column := range b.Table.Columns {
				table.Columns = append(table.Columns, layoutflow.TableColumn(column))
			}
			if b.Table.Grid != nil {
				table.Grid = make([][]layoutflow.TableCell, len(b.Table.Grid))
			}
			for r, row := range b.Table.Grid {
				for _, cell := range row {
					value := layoutflow.TableCell{Text: cell.Text, Format: cell.Format, ColSpan: cell.ColSpan, RowSpan: cell.RowSpan, Appearance: layoutCellStyle(cell.Appearance)}
					for _, run := range cell.Runs {
						value.Runs = append(value.Runs, layoutRun(run))
					}
					if cell.Style != nil {
						style := layoutflow.TextStyle(*cell.Style)
						value.Style = &style
					}
					table.Grid[r] = append(table.Grid[r], value)
				}
			}
			block.Table = &table
		}
		blocks[i] = block
	}
	opts := d.Options
	theme := layoutflow.Theme{Body: layoutflow.TextStyle(opts.Theme.Body), Caption: layoutflow.TextStyle(opts.Theme.Caption), Table: layoutflow.TextStyle(opts.Theme.Table), BorderColor: opts.Theme.BorderColor, HeaderFill: opts.Theme.HeaderFill}
	theme.Callouts = layoutflow.CalloutTheme{Neutral: layoutflow.CalloutPalette(opts.Theme.Callouts.Neutral), Info: layoutflow.CalloutPalette(opts.Theme.Callouts.Info), Warning: layoutflow.CalloutPalette(opts.Theme.Callouts.Warning), Danger: layoutflow.CalloutPalette(opts.Theme.Callouts.Danger), Success: layoutflow.CalloutPalette(opts.Theme.Callouts.Success)}
	for i := range theme.Headings {
		theme.Headings[i] = layoutflow.TextStyle(opts.Theme.Headings[i])
	}
	settings := layoutflow.Options{PageSize: opts.PageSize, MarginTop: opts.MarginTop, MarginRight: opts.MarginRight, MarginBottom: opts.MarginBottom, MarginLeft: opts.MarginLeft,
		Theme: theme, Fonts: opts.Fonts, FontFaces: opts.FontFaces, FallbackFonts: opts.FallbackFonts, BoldFont: opts.BoldFont, ItalicFont: opts.ItalicFont, BoldItalicFont: opts.BoldItalicFont,
		PageNumbers: opts.PageNumbers, Header: opts.Header, Footer: opts.Footer, GenerateOutlines: opts.GenerateOutlines, ReferencePageNumbers: opts.ReferencePageNumbers}
	settings.Columns = layoutflow.Columns(opts.Columns)
	settings.AllowLogicalFonts, settings.CodeFont = opts.AllowLogicalFonts, opts.CodeFont
	settings.OverflowWrap = opts.OverflowWrap
	settings.HeaderAlign, settings.FooterAlign = opts.HeaderAlign, opts.FooterAlign
	settings.HeaderLine, settings.FooterLine = opts.HeaderLine, opts.FooterLine
	settings.ShrinkTallImages = opts.ShrinkTallImages
	settings.Highlighter = opts.Highlighter
	settings.Official = officialToLayout(opts.Official)
	for _, style := range opts.Styles {
		settings.Styles = append(settings.Styles, layoutflow.NamedStyle{Name: style.Name, Style: layoutflow.TextStyle(style.Style)})
	}
	if opts.FootnoteStyle != nil {
		s := layoutflow.TextStyle(*opts.FootnoteStyle)
		settings.FootnoteStyle = &s
	}
	for _, note := range opts.Footnotes {
		n := layoutflow.Footnote{ID: note.ID, Text: note.Text}
		if note.Style != nil {
			s := layoutflow.TextStyle(*note.Style)
			n.Style = &s
		}
		for _, r := range note.Runs {
			n.Runs = append(n.Runs, layoutRun(r))
		}
		settings.Footnotes = append(settings.Footnotes, n)
	}
	for _, family := range opts.FontFamilies {
		settings.FontFamilies = append(settings.FontFamilies, layoutflow.FontFamily(family))
	}
	result, err := layoutflow.Compose(ctx, blocks, settings)
	if err != nil {
		return nil, err
	}
	// 排版结果接回调用方元数据；复制导航切片后追加，避免改写输入的底层数组。
	meta := d.Metadata
	if meta.ID == "" {
		meta.ID = "flow"
	}
	meta.Pages, meta.Fonts, meta.PageSize = result.Pages, result.Fonts, result.PageSize
	meta.Outlines = append(append([]creator.Outline(nil), meta.Outlines...), result.Outlines...)
	bookmarkNames := make(map[string]bool)
	for _, bookmark := range meta.Bookmarks {
		bookmarkNames[bookmark.Name] = true
	}
	for _, bookmark := range result.Bookmarks {
		if bookmarkNames[bookmark.Name] {
			return nil, fmt.Errorf("内容 ID %q 与 Metadata.Bookmarks 重复", bookmark.Name)
		}
	}
	meta.Bookmarks = append(append([]creator.Bookmark(nil), meta.Bookmarks...), result.Bookmarks...)
	meta.PruneUnusedFonts()
	return &meta, nil
}

func layoutRun(r Run) layoutflow.Run {
	return layoutflow.Run{Text: r.Text, Font: r.Font, Bold: r.Bold, Italic: r.Italic, Strike: r.Strike, Code: r.Code, Link: r.Link || r.Href != "", Href: r.Href, Target: r.Target, PageRef: r.PageRef, CaptionRef: r.CaptionRef, TitleRef: r.TitleRef, Footnote: r.Footnote}
}

func layoutCellStyle(s *CellStyle) *layoutflow.CellStyle {
	if s == nil {
		return nil
	}
	v := &layoutflow.CellStyle{Fill: s.Fill, VerticalAlign: s.VerticalAlign}
	if s.Padding != nil {
		p := layoutflow.Margins(*s.Padding)
		v.Padding = &p
	}
	if s.Borders != nil {
		v.Borders = &layoutflow.CellBorders{Top: (*layoutflow.TableBorder)(s.Borders.Top), Right: (*layoutflow.TableBorder)(s.Borders.Right), Bottom: (*layoutflow.TableBorder)(s.Borders.Bottom), Left: (*layoutflow.TableBorder)(s.Borders.Left)}
	}
	return v
}

// Write 排版后写出标准 OFD，创建选项由调用方指定；传入 Deterministic 可固定 ZIP 元数据。
// 每次调用都会重新 Build；预览后保存同一版式时，应复用 Build 结果并调用 creator.CreateWithOptions。
// w 不能为空，由调用方负责关闭；写出错误或取消时可能已有部分数据写入。
func (d *Document) Write(ctx context.Context, w io.Writer, options creator.CreateOptions) error {
	if w == nil {
		return fmt.Errorf("OFD 输出不能为空")
	}
	document, err := d.Build(ctx)
	if err != nil {
		return err
	}
	err = creator.CreateWithOptions(*document, contextio.Writer(ctx, w), options)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
