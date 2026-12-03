// Package report 提供通用报告排版、字体加载与 OFD/PDF 输出。
// 可用于业务报告，也供 analyzer 和 validator 的报告复用。
package report

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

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
	errTableColumnWidth   = errors.New("报告表格列宽必须为大于 3mm 的有限数")
	errTableCells         = errors.New("报告表格行与表头列数不一致")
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
}

// New 创建 A4、18mm 页边距、中文页码和章节大纲的报告，默认使用 Fluent 2。
// options 可省略或指定一组排版选项。
func New(ctx context.Context, metadata creator.Document, fontPath string, options ...Options) (*Builder, error) {
	if ctx == nil {
		return nil, errNilContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	theme, err := configuredTheme(options)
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
	return newWithFonts(ctx, metadata, fonts, theme)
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
	theme, err := configuredTheme(options)
	if err != nil {
		return nil, err
	}
	return newWithFonts(ctx, metadata, fonts, theme)
}

func newWithFonts(ctx context.Context, metadata creator.Document, fonts *Fonts, theme flow.Theme) (*Builder, error) {
	if fonts == nil || fonts.regular.Face == nil {
		return nil, errUninitializedFonts
	}
	f := fonts.regular
	opts := flow.DefaultOptions()
	opts.Theme = theme
	opts.MarginTop, opts.MarginRight, opts.MarginBottom, opts.MarginLeft = 18, 18, 18, 18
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
	opts.Footer = "第 {page} 页 / 共 {pages} 页"
	doc := flow.New(opts)
	doc.Metadata = metadata
	return &Builder{Document: doc, ctx: ctx, fonts: registered}, nil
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
// 文字准备扣除 flow 提示框两侧各 3mm 内边距及首块的图标占位。
func (b *Builder) Callout(variant, title, text string) {
	if b.err != nil {
		return
	}
	style := b.Document.Options.Theme.Body
	prepare := func(text, name string, width float64) string {
		if b.err != nil {
			return ""
		}
		font, ok := b.fonts[name]
		if !ok {
			b.err = fmt.Errorf("%w: %q", errFontNotRegistered, name)
			return ""
		}
		var prepared string
		prepared, b.err = font.PrepareText(b.ctx, text, style.Size, width)
		return prepared
	}
	width := Width - 6
	iconWidth := style.Size * 25.4 / 72 * 1.35
	titleFont := style.Font
	if b.Document.Options.BoldFont != "" {
		titleFont = b.Document.Options.BoldFont
	}
	preparedTitle := prepare(title, titleFont, width-iconWidth)
	bodyWidth := width
	if title == "" {
		bodyWidth -= iconWidth
	}
	preparedText := prepare(text, style.Font, bodyWidth)
	if b.err != nil {
		return
	}
	accent := Muted
	switch variant {
	case "info":
		accent = Blue
	case "warning":
		accent = Orange
	case "danger":
		accent = Red
	case "success":
		accent = Green
	}
	b.Document.AddCallout(flow.Callout{Variant: variant, Title: preparedTitle, Text: preparedText,
		ShowIcon: true, AccentColor: &accent})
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

// Block 按块级样式添加内容，提前处理长路径和不可显示字符。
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
	prepared, err := font.PrepareText(b.ctx, text, style.Size, Width)
	if err != nil {
		b.err = err
		return
	}
	b.Document.Blocks = append(b.Document.Blocks, flow.Block{Kind: kind, Level: level, Text: prepared, Style: &style})
}

// TableOptions 配置报告表格的跨页方式。
type TableOptions struct {
	// SplitRows 允许长单元格按完整文字行跨页续排，续页仍重复表头。
	SplitRows bool
	// ColumnAlign 按列设置表头和正文的水平对齐，空字符串沿用主题。
	ColumnAlign []string
}

// Table 添加带重复表头的网格表格；列宽包含单元格四周 1.5mm 的内边距，须大于 3mm。
// 列宽与单元格文字样式在添加时复制，后续复用这些入参不影响已准备的文字。
func (b *Builder) Table(headers []string, rows [][]flow.TableCell, widths []float64, options ...TableOptions) {
	if b.err != nil {
		return
	}
	if len(headers) == 0 || len(headers) != len(widths) {
		b.err = errTableWidths
		return
	}
	for i, width := range widths {
		if !positiveFinite(width - 3) {
			b.err = fmt.Errorf("%w: 第 %d 列为 %gmm", errTableColumnWidth, i+1, width)
			return
		}
	}
	table := flow.Table{HeaderRows: 1, ColumnWidths: append([]float64(nil), widths...)}
	if len(options) > 0 {
		table.SplitRows = options[0].SplitRows
	}
	header := make([]flow.TableCell, len(headers))
	for i, text := range headers {
		header[i].Text = text
	}
	all := append([][]flow.TableCell{header}, rows...)
	for r, row := range all {
		if len(row) != len(headers) {
			b.err = errTableCells
			return
		}
		cells := append([]flow.TableCell(nil), row...)
		for i := range cells {
			if cells[i].Style != nil {
				style := *cells[i].Style
				cells[i].Style = &style
			}
			if len(options) > 0 && i < len(options[0].ColumnAlign) && options[0].ColumnAlign[i] != "" {
				if cells[i].Style == nil {
					cells[i].Style = &flow.TextStyle{}
				}
				cells[i].Style.Align = options[0].ColumnAlign[i]
			}
			size := b.Document.Options.Theme.Table.Size
			name := b.Document.Options.Theme.Table.Font
			if cells[i].Style != nil && cells[i].Style.Size > 0 {
				size = cells[i].Style.Size
			}
			if cells[i].Style != nil && cells[i].Style.Font != "" {
				name = cells[i].Style.Font
			}
			if r == 0 && name == "Flow-Regular" && b.Document.Options.BoldFont != "" {
				name = b.Document.Options.BoldFont
			}
			font, ok := b.fonts[name]
			if !ok {
				b.err = fmt.Errorf("%w: %q", errFontNotRegistered, name)
				return
			}
			prepared, err := font.PrepareText(b.ctx, cells[i].Text, size, widths[i]-3)
			if err != nil {
				b.err = err
				return
			}
			cells[i].Text = prepared
		}
		table.Grid = append(table.Grid, cells)
	}
	b.Document.AddTable(table)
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
