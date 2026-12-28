package manifest

import (
	"context"
	"fmt"
	"math"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"github.com/zc310/ofd/pkg/creator/highlight"
)

// build 把 flow 清单转换为流式文档并完成分页。
func (f *Flow) build(meta creator.Document, store assetStore, highlighter highlight.Highlighter) (creator.Document, error) {
	opts, err := f.options(meta)
	if err != nil {
		return creator.Document{}, err
	}
	opts.Highlighter = highlighter
	blocks, err := buildFlowBlocks(f.Blocks, store)
	if err != nil {
		return creator.Document{}, err
	}
	meta.Fonts, meta.PageSize = nil, creator.PageSize{}
	d := flow.New(opts)
	d.Metadata = meta
	d.Blocks = blocks
	result, err := d.Build(context.Background())
	if err != nil {
		return creator.Document{}, err
	}
	return *result, nil
}

// options 汇总 profile、主题、样式、字体和页面设置。
func (f *Flow) options(meta creator.Document) (flow.Options, error) {
	opts := flow.DefaultOptions()
	if err := f.applyProfile(&opts); err != nil {
		return flow.Options{}, err
	}
	if err := f.applyTheme(&opts); err != nil {
		return flow.Options{}, err
	}
	if err := f.applyStyles(&opts); err != nil {
		return flow.Options{}, err
	}
	f.applyTypography(&opts, meta)
	return opts, nil
}

// applyProfile 应用 gbt9704 公文版式并校验专用字段。
func (f *Flow) applyProfile(opts *flow.Options) error {
	if f.Profile == "" {
		if f.Official != nil {
			return fmt.Errorf("official 需要 profile: gbt9704")
		}
		return nil
	}
	if f.Profile != "gbt9704" {
		return fmt.Errorf("未知 profile %q", f.Profile)
	}
	if f.Theme != "" {
		return fmt.Errorf("profile 与 theme 互斥")
	}
	if f.Official == nil {
		return fmt.Errorf("gbt9704 需要 official.fonts 配置")
	}
	fonts := f.Official.Fonts
	*opts = flow.GBT9704Options(flow.OfficialFonts{Body: fonts.Body, Title: fonts.Title, Hei: fonts.Hei, Kai: fonts.Kai, Song: fonts.Song})
	if h := f.Official.Letterhead; h != nil {
		opts.Official.Letterhead = &flow.OfficialLetterhead{Org: h.Org, DocNo: h.DocNo, Signatory: h.Signatory, SerialNo: h.SerialNo, Security: h.Security, Urgency: h.Urgency, OrgSize: h.OrgSize}
	}
	if s := f.Official.Signature; s != nil {
		opts.Official.Signature = &flow.OfficialSignature{Org: s.Org, Date: s.Date}
	}
	if c := f.Official.Colophon; c != nil {
		opts.Official.Colophon = &flow.OfficialColophon{Cc: c.Cc, IssuedBy: c.IssuedBy, IssuedDate: c.IssuedDate}
	}
	if f.Font != "" || f.HeadingFont != "" {
		return fmt.Errorf("gbt9704 请通过 official.fonts 指定分工字体")
	}
	if f.BodySize != 0 && f.BodySize != 16 || f.LineHeight != 0 && math.Abs(f.LineHeight-opts.Theme.Body.LineHeight) > 0.000001 {
		return fmt.Errorf("gbt9704 基础正文使用三号与 22 行版式；局部特殊调整请使用块 style")
	}
	return nil
}

// applyTheme 按名称替换默认主题。
func (f *Flow) applyTheme(opts *flow.Options) error {
	switch f.Theme {
	case "", "material":
	case "material2":
		opts.Theme = flow.Material2Theme()
	case "material3":
		opts.Theme = flow.Material3Theme()
	case "fluent2":
		opts.Theme = flow.Fluent2Theme()
	case "carbon":
		opts.Theme = flow.CarbonTheme()
	case "bootstrap5":
		opts.Theme = flow.Bootstrap5Theme()
	default:
		return fmt.Errorf("未知主题 %q，可用 material、material2、material3、fluent2、carbon 或 bootstrap5", f.Theme)
	}
	return nil
}

// applyStyles 应用分栏、提示框配色、命名样式和脚注定义。
func (f *Flow) applyStyles(opts *flow.Options) error {
	if f.Columns != nil {
		opts.Columns = flow.Columns(*f.Columns)
	}
	if err := buildFlowCalloutTheme(f.Callouts, &opts.Theme.Callouts); err != nil {
		return err
	}
	for i, named := range f.Styles {
		style, err := buildFlowTextStyle(&named.Style)
		if err != nil {
			return fmt.Errorf("styles[%d].style: %w", i, err)
		}
		opts.Styles = append(opts.Styles, flow.NamedStyle{Name: named.Name, Style: *style})
	}
	if f.FootnoteStyle != nil {
		style, err := buildFlowTextStyle(f.FootnoteStyle)
		if err != nil {
			return fmt.Errorf("footnote_style: %w", err)
		}
		opts.FootnoteStyle = style
	}
	for i, definition := range f.Footnotes {
		note := flow.Footnote{ID: definition.ID, Text: definition.Text, Runs: buildFlowRuns(definition.Runs)}
		if definition.Style != nil {
			style, err := buildFlowTextStyle(definition.Style)
			if err != nil {
				return fmt.Errorf("footnotes[%d].style: %w", i, err)
			}
			note.Style = style
		}
		opts.Footnotes = append(opts.Footnotes, note)
	}
	return nil
}

// applyTypography 应用文档级页面、字体和版式选项。
func (f *Flow) applyTypography(opts *flow.Options, meta creator.Document) {
	if meta.PageSize != (creator.PageSize{}) {
		opts.PageSize = meta.PageSize
	}
	opts.Fonts = append(opts.Fonts, meta.Fonts...)
	opts.FallbackFonts = f.FallbackFonts
	opts.FontFaces = f.FontFaces
	for _, family := range f.FontFamilies {
		opts.FontFamilies = append(opts.FontFamilies, flow.FontFamily(family))
	}
	if f.Margins != nil {
		opts.MarginTop = f.Margins.Top
		opts.MarginRight = f.Margins.Right
		opts.MarginBottom = f.Margins.Bottom
		opts.MarginLeft = f.Margins.Left
	}
	if f.PageNumbers != nil {
		opts.PageNumbers = *f.PageNumbers
	}
	opts.GenerateOutlines = f.GenerateOutlines
	opts.ReferencePageNumbers = f.ReferencePageNumbers
	opts.Header, opts.Footer = f.Header, f.Footer
	f.applyFonts(opts)
}

// applyFonts 应用正文字体、标题字体及字号覆盖。
func (f *Flow) applyFonts(opts *flow.Options) {
	if f.Font != "" {
		opts.Theme.Body.Font = f.Font
		opts.Theme.Caption.Font = f.Font
		opts.Theme.Table.Font = f.Font
		for i := range opts.Theme.Headings {
			opts.Theme.Headings[i].Font = f.Font
		}
		opts.BoldFont, opts.ItalicFont, opts.BoldItalicFont = "", "", ""
	}
	if f.HeadingFont != "" {
		for i := range opts.Theme.Headings {
			opts.Theme.Headings[i].Font = f.HeadingFont
		}
	}
	if f.BoldFont != "" {
		opts.BoldFont = f.BoldFont
	}
	if f.ItalicFont != "" {
		opts.ItalicFont = f.ItalicFont
	}
	if f.BoldItalicFont != "" {
		opts.BoldItalicFont = f.BoldItalicFont
	}
	if f.BodySize != 0 {
		opts.Theme.Body.Size = f.BodySize
	}
	if f.LineHeight != 0 {
		opts.Theme.Body.LineHeight = f.LineHeight
	}
}

// buildFlowBlocks 按顺序转换内容块，错误路径保留块下标。
func buildFlowBlocks(values []FlowBlock, store assetStore) ([]flow.Block, error) {
	blocks := make([]flow.Block, 0, len(values))
	for i := range values {
		block, err := buildFlowBlock(&values[i], store)
		if err != nil {
			return nil, fmt.Errorf("blocks[%d].%w", i, err)
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

func buildFlowBlock(b *FlowBlock, store assetStore) (flow.Block, error) {
	block := flow.Block{ID: b.ID, Kind: b.Type, Text: b.Text, Level: b.Level, Marker: b.Marker, KeepWithNext: b.KeepWithNext, KeepTogether: b.KeepTogether,
		PageBreakBefore: b.PageBreakBefore, PageBreakAfter: b.PageBreakAfter, Orphans: b.Orphans, Widows: b.Widows, CodeLang: b.CodeLang}
	block.Runs = buildFlowRuns(b.Runs)
	if b.Callout != nil {
		callout, err := buildFlowCallout(b.Callout)
		if err != nil {
			return flow.Block{}, fmt.Errorf("callout: %w", err)
		}
		block.Callout = callout
	}
	if b.Style != nil {
		style, err := buildFlowTextStyle(b.Style)
		if err != nil {
			return flow.Block{}, fmt.Errorf("style: %w", err)
		}
		block.Style = style
	}
	if b.Image != nil {
		image, err := buildFlowImage(b.Image, store)
		if err != nil {
			return flow.Block{}, fmt.Errorf("image: %w", err)
		}
		block.Image = image
	}
	if b.Fixed != nil {
		fixed, err := buildFlowFixed(b.Fixed)
		if err != nil {
			return flow.Block{}, fmt.Errorf("fixed: %w", err)
		}
		block.Fixed = fixed
	}
	if b.TOC != nil {
		toc := flow.TOC(*b.TOC)
		block.TOC = &toc
	}
	if b.Section != nil {
		block.Section = buildFlowSection(b.Section)
	}
	if b.Table != nil {
		table, err := buildFlowTable(b.Table)
		if err != nil {
			return flow.Block{}, err
		}
		block.Table = table
	}
	return block, nil
}

// buildFlowRuns 转换文字片段，空输入保持 nil。
func buildFlowRuns(values []FlowRun) []flow.Run {
	if len(values) == 0 {
		return nil
	}
	runs := make([]flow.Run, len(values))
	for i, r := range values {
		runs[i] = flow.Run{Text: r.Text, Font: r.Font, Bold: r.Bold, Italic: r.Italic, Strike: r.Strike, Href: r.Href, Target: r.Target,
			PageRef: r.PageRef, CaptionRef: r.CaptionRef, TitleRef: r.TitleRef, Footnote: r.Footnote}
	}
	return runs
}

func buildFlowImage(img *FlowImage, store assetStore) (*flow.Image, error) {
	data, err := store.loadData(img.File, img.DataBase64)
	if err != nil {
		return nil, err
	}
	return &flow.Image{Data: data, Width: img.Width, Height: img.Height, Align: img.Align, Fit: img.Fit, Caption: img.Caption, Numbered: img.Numbered, CaptionPrefix: img.CaptionPrefix}, nil
}

func buildFlowFixed(fixed *FlowFixed) (*flow.Fixed, error) {
	items, err := buildItems(fixed.Items)
	if err != nil {
		return nil, err
	}
	return &flow.Fixed{Width: fixed.Width, Height: fixed.Height, Align: fixed.Align, Items: items, Caption: fixed.Caption, Numbered: fixed.Numbered, CaptionPrefix: fixed.CaptionPrefix}, nil
}

func buildFlowSection(s *FlowSection) *flow.Section {
	section := &flow.Section{Header: s.Header, Footer: s.Footer, PageNumbers: s.PageNumbers, StartPageNumber: s.StartPageNumber, PageNumberStyle: s.PageNumberStyle,
		PageNumberPrefix: s.PageNumberPrefix, FirstPageHeader: s.FirstPageHeader, FirstPageFooter: s.FirstPageFooter, HideFirstPageNumber: s.HideFirstPageNumber}
	if s.Columns != nil {
		columns := flow.Columns(*s.Columns)
		section.Columns = &columns
	}
	if s.PageSize != nil {
		section.PageSize = &creator.PageSize{Width: s.PageSize.Width, Height: s.PageSize.Height}
	}
	if s.Margins != nil {
		margins := flow.Margins(*s.Margins)
		section.Margins = &margins
	}
	return section
}

func buildFlowTable(t *FlowTable) (*flow.Table, error) {
	cellStyle, err := buildFlowCellStyle(t.CellStyle)
	if err != nil {
		return nil, fmt.Errorf("table.cell_style: %w", err)
	}
	stripe, err := buildColor(t.StripeFill)
	if err != nil {
		return nil, fmt.Errorf("table.stripe_fill: %w", err)
	}
	table := &flow.Table{Header: t.Header, Rows: t.Rows, ColumnWidths: t.ColumnWidths, HeaderRows: t.HeaderRows,
		CellStyle: cellStyle, StripeFill: stripe, Caption: t.Caption, Numbered: t.Numbered, CaptionPrefix: t.CaptionPrefix,
		RepeatCaption: t.RepeatCaption, ContinuationSuffix: t.ContinuationSuffix, SplitRows: t.SplitRows}
	for _, column := range t.Columns {
		table.Columns = append(table.Columns, flow.TableColumn(column))
	}
	if t.Grid != nil {
		table.Grid = make([][]flow.TableCell, len(t.Grid))
	}
	for r, row := range t.Grid {
		for c, cell := range row {
			value, err := buildFlowTableCell(cell)
			if err != nil {
				return nil, fmt.Errorf("table.grid[%d][%d].%w", r, c, err)
			}
			table.Grid[r] = append(table.Grid[r], value)
		}
	}
	return table, nil
}

func buildFlowTableCell(cell FlowTableCell) (flow.TableCell, error) {
	appearance, err := buildFlowCellStyle(cell.Appearance)
	if err != nil {
		return flow.TableCell{}, fmt.Errorf("appearance: %w", err)
	}
	value := flow.TableCell{Text: cell.Text, Format: cell.Format, ColSpan: cell.ColSpan, RowSpan: cell.RowSpan, Appearance: appearance, Runs: buildFlowRuns(cell.Runs)}
	if cell.Style != nil {
		style, err := buildFlowTextStyle(cell.Style)
		if err != nil {
			return flow.TableCell{}, fmt.Errorf("style: %w", err)
		}
		value.Style = style
	}
	return value, nil
}

func buildFlowTextStyle(s *FlowStyle) (*flow.TextStyle, error) {
	color, err := buildColor(s.Color)
	if err != nil {
		return nil, fmt.Errorf("color: %w", err)
	}
	v := &flow.TextStyle{BasedOn: s.BasedOn, Font: s.Font, Align: s.Align, Color: color}
	for i, field := range []*float64{s.Size, s.LineHeight, s.SpaceBefore, s.SpaceAfter, s.FirstLineIndent} {
		if field == nil {
			continue
		}
		*[]*float64{&v.Size, &v.LineHeight, &v.SpaceBefore, &v.SpaceAfter, &v.FirstLineIndent}[i] = *field
		v.Set |= uint32(1 << i)
	}
	return v, nil
}

func buildFlowCellStyle(s *FlowCellStyle) (*flow.CellStyle, error) {
	if s == nil {
		return nil, nil
	}
	fill, err := buildColor(s.Fill)
	if err != nil {
		return nil, fmt.Errorf("fill: %w", err)
	}
	v := &flow.CellStyle{Fill: fill, VerticalAlign: s.VerticalAlign}
	if s.Padding != nil {
		p := flow.Margins(*s.Padding)
		v.Padding = &p
	}
	if s.Borders != nil {
		v.Borders = &flow.CellBorders{}
		for i, b := range []*FlowTableBorder{s.Borders.Top, s.Borders.Right, s.Borders.Bottom, s.Borders.Left} {
			if b == nil {
				continue
			}
			color, err := buildColor(b.Color)
			if err != nil {
				return nil, fmt.Errorf("borders.%s.color: %w", []string{"top", "right", "bottom", "left"}[i], err)
			}
			*[]**flow.TableBorder{&v.Borders.Top, &v.Borders.Right, &v.Borders.Bottom, &v.Borders.Left}[i] = &flow.TableBorder{Width: b.Width, Color: color}
		}
	}
	return v, nil
}
