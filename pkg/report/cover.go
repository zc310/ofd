package report

import (
	"errors"
	"strings"

	"github.com/zc310/ofd/pkg/creator/flow"
)

var (
	errCoverPosition = errors.New("封面只能在报告开头添加一次")
	errCoverTitle    = errors.New("封面标题和文档标题不能同时为空")
)

// Cover 配置报告封面。Title 留空时使用文档标题，其他空字段不显示。
type Cover struct {
	Title, Subtitle string
	Author, Date    string
	// Logo 为 PNG、JPEG 或 GIF 编码数据，添加时复制。
	Logo []byte
}

// Cover 在报告开头添加独立封面节。封面隐藏页眉页脚，计入总页数，
// 不生成目录条目和大纲。较长的封面内容可续页，正文另起一页。
func (b *Builder) Cover(c Cover) {
	if b.err != nil {
		return
	}
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	if len(b.Document.Blocks) != 0 {
		b.err = errCoverPosition
		return
	}
	if strings.TrimSpace(c.Title) == "" {
		c.Title = b.Document.Metadata.Title
	}
	if strings.TrimSpace(c.Title) == "" {
		b.err = errCoverTitle
		return
	}
	o := &b.Document.Options
	header, footer, numbers := o.Header, o.Footer, o.PageNumbers
	empty, hidden := "", false
	b.Document.AddSection(flow.Section{Header: &empty, Footer: &empty, PageNumbers: &hidden})
	height := o.PageSize.Height - o.MarginTop - o.MarginBottom
	if len(c.Logo) > 0 {
		b.Image(flow.Image{Data: c.Logo, Width: min(60, b.ContentWidth()), Height: min(30, height*0.18)})
	}
	title := o.Theme.Headings[0]
	title.Align = "center"
	title.Size *= 1.4
	title.SpaceBefore = min(45, height*0.16)
	b.Block(flow.KindParagraph, 0, c.Title, title)
	body := o.Theme.Body
	body.Align = "center"
	body.Color = paletteColor(b.palette.Muted, Muted)
	if strings.TrimSpace(c.Subtitle) != "" {
		subtitle := body
		subtitle.Size *= 1.3
		b.Block(flow.KindParagraph, 0, c.Subtitle, subtitle)
	}
	body.SpaceBefore = min(30, height*0.12)
	for _, line := range []string{c.Author, c.Date} {
		if strings.TrimSpace(line) != "" {
			b.Block(flow.KindParagraph, 0, line, body)
			body.SpaceBefore = 0
		}
	}
	if b.err != nil {
		b.Document.Blocks = nil
		return
	}
	b.Document.AddSection(flow.Section{Header: &header, Footer: &footer, PageNumbers: &numbers})
}
