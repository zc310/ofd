// Package report 提供通用报告排版、字体加载与 OFD/PDF 输出。
// 可用于业务报告，也供 analyzer 和 validator 的报告复用。
package report

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

// Width 是默认 A4 报告的版心宽度，单位为毫米。
const Width = 174.0

var (
	errFontNotRegistered  = errors.New("报告字体未注册")
	errNilContext         = errors.New("context 不能为空")
	errHeadingLevel       = errors.New("报告标题级别必须为 1 到 6")
	errTableWidths        = errors.New("报告表格列宽与表头数量不一致")
	errTableTooWide       = errors.New("报告表格总宽超过版心宽度")
	errTableColumnWidth   = errors.New("报告表格列宽必须为大于 3mm 的有限数")
	errTableCells         = errors.New("报告表格单元格布局无效")
	errTableOptions       = errors.New("报告表格选项最多只能指定一组")
	errTableAlign         = errors.New("报告表格列对齐设置无效")
	errNilWriteArgument   = errors.New("报告上下文、输出和文档不能为空")
	errNilPDFWriter       = errors.New("PDF 输出写入器为空")
	errUninitializedFonts = errors.New("报告字体集未初始化，请使用 LoadFonts 或 ParseFonts 创建")
)

// 默认报告配色，供段落、标题和表格单元格复用。
//
//nolint:gochecknoglobals // 公共配色需供调用方在标题、段落和表格间复用。
var (
	Ink    = creator.Color{R: 35, G: 48, B: 62}
	Muted  = creator.Color{R: 91, G: 104, B: 117}
	Green  = creator.Color{R: 38, G: 125, B: 85}
	Red    = creator.Color{R: 184, G: 59, B: 58}
	Orange = creator.Color{R: 186, G: 113, B: 25}
	Blue   = creator.Color{R: 47, G: 104, B: 157}
)

// Builder 累积报告内容，Build 统一返回文字准备或分页错误。
type Builder struct {
	Document   *flow.Document
	ctx        context.Context //nolint:containedctx // Builder 在内容准备和最终分页时共用创建时的上下文。
	fonts      map[string]Font
	err        error
	treePanels map[string]bool
	metrics    textMeasurer
	palette    Palette
}

// New 创建带章节大纲的报告，默认使用 Fluent 2、A4、18mm 页边距和中文页码。
// options 可省略或指定一组排版选项。
func New(ctx context.Context, metadata creator.Document, fontPath string, options ...Options) (*Builder, error) {
	if ctx == nil {
		return nil, errNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts, err := configuredOptions(options)
	if err != nil {
		return nil, err
	}
	fonts, err := LoadFonts(fontPath)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return newWithFonts(ctx, metadata, fonts, opts, reportPalette(options))
}

// NewWithFonts 使用已加载的字体创建与 New 相同版式的报告，不再读取或解析字体。
// fonts 可由多个报告复用，每次调用返回独立的 Builder；ctx 和已初始化的 fonts 不得为空。
func NewWithFonts(ctx context.Context, metadata creator.Document, fonts *Fonts, options ...Options) (*Builder, error) {
	if ctx == nil {
		return nil, errNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts, err := configuredOptions(options)
	if err != nil {
		return nil, err
	}
	return newWithFonts(ctx, metadata, fonts, opts, reportPalette(options))
}

func newWithFonts(ctx context.Context, metadata creator.Document, fonts *Fonts, opts flow.Options, palette Palette) (*Builder, error) {
	if fonts == nil || fonts.regular.Face == nil {
		return nil, errUninitializedFonts
	}
	f := fonts.regular
	opts.Fonts = []creator.Font{{Name: "Flow-Regular", Data: f.Data}}
	opts.BoldFont, opts.ItalicFont, opts.BoldItalicFont = "", "", ""
	registered := map[string]Font{"Flow-Regular": f}
	if bold := fonts.bold; bold.Face != nil {
		opts.Fonts = append(opts.Fonts, creator.Font{Name: "Flow-Bold", Data: bold.Data, Bold: true})
		opts.BoldFont = "Flow-Bold"
		registered["Flow-Bold"] = bold
	} else {
		// 没有同族粗体时，沿用实际常规字体；主题的字号、间距和配色保持默认。
		for i := range opts.Theme.Headings {
			opts.Theme.Headings[i].Font = "Flow-Regular"
		}
	}
	opts.GenerateOutlines = true
	doc := flow.New(opts)
	doc.Metadata = metadata
	return &Builder{Document: doc, ctx: ctx, fonts: registered, palette: palette}, nil
}

// ContentWidth 返回初始纸张扣除左右页边距后的版心宽度，单位为毫米。
func (b *Builder) ContentWidth() float64 {
	o := &b.Document.Options
	return o.PageSize.Width - o.MarginLeft - o.MarginRight
}

// Paragraph 添加可跨页的正文段落，color 为空时使用正文颜色。
func (b *Builder) Paragraph(text string, color *creator.Color) {
	style := b.Document.Options.Theme.Body
	if color != nil {
		style.Color = color
	}
	b.Block(flow.KindParagraph, 0, text, style)
}

// Callout 添加带语义图标的提示框，标题不加入章节大纲。
func (b *Builder) Callout(variant, title, text string) {
	if b.err != nil {
		return
	}
	style := b.Document.Options.Theme.Body
	prepare := func(text, name string) string {
		if b.err != nil {
			return ""
		}
		font, ok := b.fonts[name]
		if !ok {
			b.err = fmt.Errorf("%w: %q", errFontNotRegistered, name)
			return ""
		}
		var prepared string
		prepared, b.err = b.measurer(font).clean(b.ctx, text)
		return prepared
	}
	titleFont := style.Font
	if b.Document.Options.BoldFont != "" {
		titleFont = b.Document.Options.BoldFont
	}
	preparedTitle := prepare(title, titleFont)
	preparedText := prepare(text, style.Font)
	if b.err != nil {
		return
	}
	accent, _ := b.palette.variantColor(variant)
	b.Document.AddCallout(flow.Callout{Variant: variant, Title: preparedTitle, Text: preparedText,
		ShowIcon: true, AccentColor: accent})
}

// Heading 添加标题及其大纲，color 为空时使用标题颜色。
func (b *Builder) Heading(level int, text string, color *creator.Color) {
	if b.err != nil {
		return
	}
	if level < 1 || level > 6 {
		b.err = errHeadingLevel
		return
	}
	style := b.Document.Options.Theme.Headings[level-1]
	if color != nil {
		style.Color = color
	}
	b.Block(flow.KindHeading, level, text, style)
}

// Block 按块级样式添加内容，提前处理不可显示字符。
// kind 使用 flow.KindParagraph、flow.KindHeading 等文字块类型常量。
func (b *Builder) Block(kind string, level int, text string, style flow.TextStyle) {
	if b.err != nil {
		return
	}
	font, ok := b.fonts[style.Font]
	if !ok {
		b.err = fmt.Errorf("%w: %q", errFontNotRegistered, style.Font)
		return
	}
	prepared, err := b.measurer(font).clean(b.ctx, text)
	if err != nil {
		b.err = err
		return
	}
	b.Document.Blocks = append(b.Document.Blocks, flow.Block{Kind: kind, Level: level, Text: prepared, Style: &style})
}

// TableOptions 配置报告表格的题注、跨页、外观和列宽分配方式。
type TableOptions struct {
	// Caption 显示在表格上方。Numbered 按表格出现顺序独立编号。
	Caption  string
	Numbered bool
	// CaptionPrefix 是编号前缀，默认“表”，仅在启用 Numbered 时有效。
	CaptionPrefix string
	// RepeatCaption 在续页表头前重复表题。ContinuationSuffix 默认为“（续）”。
	RepeatCaption      bool
	ContinuationSuffix string
	// SplitRows 优先整行换页，超高单元格按完整文字行跨页续排，续页仍重复表头。
	SplitRows bool
	// ColumnAlign 按列设置表头和正文的水平对齐，空字符串沿用主题。
	ColumnAlign []string
	// AutoWidth 由 flow 按内容分配版心宽度，不能同时指定固定列宽或 ColumnWeights。
	AutoWidth bool
	// ColumnWeights 按比例分配整个版心，每列一个有限正数，不能同时指定固定列宽。
	ColumnWeights []float64
	// Striped 启用报告配色中的隔行底色，默认关闭。
	Striped bool
	// StripeFill 直接指定偶数正文行的底色，无需开启 Striped，单元格自身的填充色优先。
	StripeFill *creator.Color
	// TotalRow 是附加在正文后的合计行，尽量与末组明细同页。数值由调用方提供。允许跨列，不能跨行。
	TotalRow []flow.TableCell
}

func cloneValue[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// 渐变和图案可引用文档对象，作为共享资源保留。
func cloneCellColor(src *creator.Color) *creator.Color {
	c := cloneValue(src)
	if c != nil {
		c.Components = slices.Clone(c.Components)
		c.Index = cloneValue(c.Index)
		c.Alpha = cloneValue(c.Alpha)
	}
	return c
}

func cloneBorder(src *flow.TableBorder) *flow.TableBorder {
	border := cloneValue(src)
	if border != nil {
		border.Color = cloneCellColor(border.Color)
	}
	return border
}

func cloneTableCell(cell flow.TableCell) flow.TableCell {
	cell.Runs = slices.Clone(cell.Runs)
	if cell.Style = cloneValue(cell.Style); cell.Style != nil {
		cell.Style.Color = cloneCellColor(cell.Style.Color)
	}
	a := cloneValue(cell.Appearance)
	cell.Appearance = a
	if a != nil {
		a.Fill = cloneCellColor(a.Fill)
		a.Padding = cloneValue(a.Padding)
		if b := a.Borders; b != nil {
			a.Borders = &flow.CellBorders{
				Top: cloneBorder(b.Top), Right: cloneBorder(b.Right),
				Bottom: cloneBorder(b.Bottom), Left: cloneBorder(b.Left),
			}
		}
	}
	return cell
}

// Table 添加带重复表头的网格表格；固定及比例列宽包含默认两侧各 1.5mm 的内边距，须大于 3mm。
// 使用 AutoWidth 或 ColumnWeights 时 widths 传 nil。
// 正文可用 ColSpan 和 RowSpan 合并单元格，已占用的位置不填占位单元格。
// 正文跨行不能与 SplitRows 同时使用，也不能延伸到合计行。
// 最多传入一组选项。列宽、单元格文字片段、样式和外观在添加时复制。
// 颜色引用的渐变和图案仍由调用方共享，添加后请勿修改。
func (b *Builder) Table(headers []string, rows [][]flow.TableCell, widths []float64, options ...TableOptions) {
	if b.err != nil {
		return
	}
	if len(options) > 1 {
		b.err = errTableOptions
		return
	}
	var opts TableOptions
	if len(options) == 1 {
		opts = options[0]
	}
	if len(opts.ColumnAlign) > len(headers) {
		b.err = errTableAlign
		return
	}
	for i, align := range opts.ColumnAlign {
		switch align {
		case "", "left", "center", "right", "justify":
		default:
			b.err = fmt.Errorf("%w: 第 %d 列为 %q", errTableAlign, i+1, align)
			return
		}
	}
	widths, err := tableWidths(len(headers), b.ContentWidth(), widths, opts)
	if err != nil {
		b.err = err
		return
	}
	header := make([]flow.TableCell, len(headers))
	for i, text := range headers {
		header[i].Text = text
	}
	table := flow.Table{HeaderRows: 1, SplitRows: opts.SplitRows, StripeFill: cloneCellColor(opts.StripeFill)}
	table.KeepLastRows = len(opts.TotalRow) > 0 && len(rows) > 0
	table.PreferWholeRows = opts.SplitRows
	if b.err = b.prepareTableCaption(&table, opts); b.err != nil {
		return
	}
	if opts.Striped && table.StripeFill == nil {
		table.StripeFill = paletteColor(b.palette.StripeFill, creator.Color{R: 245, G: 247, B: 250})
	}
	if opts.AutoWidth {
		table.Columns = make([]flow.TableColumn, len(headers))
	} else {
		table.ColumnWidths = widths
	}
	if b.err = b.prepareGrid(&table, header, rows, opts); b.err != nil {
		return
	}
	b.Document.AddTable(table)
}

func (b *Builder) prepareCell(cell *flow.TableCell, header bool) error {
	name := b.Document.Options.Theme.Table.Font
	if cell.Style != nil && cell.Style.Font != "" {
		name = cell.Style.Font
	}
	if header && name == "Flow-Regular" && b.Document.Options.BoldFont != "" {
		name = b.Document.Options.BoldFont
	}
	return b.prepareInline(&cell.Text, cell.Runs, name)
}

// Build 返回完成分页的标准 creator 模型。
func (b *Builder) Build() (*creator.Document, error) {
	if b.err != nil {
		return nil, b.err
	}
	doc, err := b.Document.Build(b.ctx)
	if err != nil {
		return nil, err
	}
	if err := b.finishTreePanels(doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// WriteOFD 将已分页模型写出，按实际使用字形子集化嵌入字体。
func WriteOFD(ctx context.Context, w io.Writer, document *creator.Document) error {
	if ctx == nil || w == nil || document == nil {
		return errNilWriteArgument
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	err := creator.CreateWithOptions(*document, contextio.Writer(ctx, w), creator.CreateOptions{Deterministic: true})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// WritePDF 先在内存中生成 OFD，再转换为可搜索的矢量 PDF。
func WritePDF(ctx context.Context, w io.Writer, document *creator.Document) error {
	if w == nil {
		return errNilPDFWriter
	}
	var ofd bytes.Buffer
	if err := WriteOFD(ctx, &ofd, document); err != nil {
		return err
	}
	return converter.PDF(ctx, ofd.Bytes(), w)
}
