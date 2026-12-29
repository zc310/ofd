package report

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zc310/ofd/pkg/creator/flow"
)

var errTOCOptions = errors.New("报告目录选项最多只能指定一组")

var errLabel = errors.New("报告引用目标无效")

// KeepTogether 同步调用 add，让其中追加的相邻内容尽量同页。
// 换页、换栏、分节和自动目录分隔各组。超高组仍按 flow 的分页规则续排。
// add 只应通过 Builder 添加内容，不应删除或重排已有块。
func (b *Builder) KeepTogether(add func()) {
	if b.err != nil || add == nil {
		return
	}
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	start := len(b.Document.Blocks)
	add()
	if b.err != nil {
		return
	}
	var previous *flow.Block
	for i := start; i < len(b.Document.Blocks); i++ {
		block := &b.Document.Blocks[i]
		switch block.Kind {
		case flow.KindPageBreak, flow.KindColumnBreak, flow.KindSection, flow.KindTOC:
			previous = nil
			continue
		}
		if previous != nil {
			previous.KeepWithNext = true
		}
		block.KeepTogether = true
		previous = block
	}
}

// LabelLast 为最后一个内容块设置唯一 ID，供 flow.Run 的 Target、PageRef、
// TitleRef 或 CaptionRef 引用。不会跳过换页或分节块，也不会覆盖已有 ID。
// Build 时由 flow 校验 ID 和引用关系。
func (b *Builder) LabelLast(id string) {
	if b.err != nil {
		return
	}
	blocks := b.Document.Blocks
	if id == "" || len(blocks) == 0 {
		b.err = fmt.Errorf("%w: 需要非空 ID 和已有内容块", errLabel)
		return
	}
	last := &blocks[len(blocks)-1]
	if last.ID != "" {
		b.err = fmt.Errorf("%w: 内容块已有 ID %q", errLabel, last.ID)
		return
	}
	last.ID = id
}

// BodyOptions 配置新正文节的页码和首页例外。
type BodyOptions struct {
	// StartPageNumber 为零时延续编号，正数时重新编号，目录与页码引用同步使用显示编号。
	StartPageNumber int
	// FirstPageHeader 和 FirstPageFooter 为 nil 时沿用常规设置，指向空串时隐藏对应文字。
	FirstPageHeader, FirstPageFooter *string
}

// StartBody 让后续内容从新节开始。常规页眉页脚沿用报告配置。
func (b *Builder) StartBody(o BodyOptions) {
	if b.err != nil {
		return
	}
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	if o.StartPageNumber < 0 {
		b.err = fmt.Errorf("%w: 正文起始页码不能为负数", errPageSetup)
		return
	}
	for _, text := range []*string{o.FirstPageHeader, o.FirstPageFooter} {
		if text != nil && strings.ContainsAny(*text, "\r\n") {
			b.err = fmt.Errorf("%w: 首页页眉页脚必须为单行", errPageSetup)
			return
		}
	}
	section := flow.Section{FirstPageHeader: cloneValue(o.FirstPageHeader), FirstPageFooter: cloneValue(o.FirstPageFooter)}
	if o.StartPageNumber > 0 {
		section.StartPageNumber = &o.StartPageNumber
		b.Document.Options.ReferencePageNumbers = "section"
	}
	b.Document.AddSection(section)
}

// TOC 在当前位置添加可点击的自动目录。无参数时标题为“目录”，收录一至三级标题。
// 可传入一组 flow.TOC；显式配置的 Title 为空时省略目录标题。
// Build 根据最终分页生成页码，没有匹配条目时返回错误。
func (b *Builder) TOC(options ...flow.TOC) {
	if b.err != nil {
		return
	}
	if len(options) > 1 {
		b.err = errTOCOptions
		return
	}
	config := flow.TOC{Title: "目录", MaxLevel: 3}
	if len(options) == 1 {
		config = options[0]
	}
	if config.Title != "" {
		style := b.Document.Options.Theme.Headings[0]
		f, ok := b.fonts[style.Font]
		if !ok {
			b.err = fmt.Errorf("%w: %q", errFontNotRegistered, style.Font)
			return
		}
		config.Title, b.err = b.measurer(f).clean(b.ctx, config.Title)
		if b.err != nil {
			return
		}
	}
	b.Document.AddTOC(config)
}

// PageBreak 让后续内容从新的一页开始，末尾换页不生成空白页。
func (b *Builder) PageBreak() {
	if b.err == nil {
		b.Document.AddPageBreak()
	}
}

// Divider 添加与版心等宽的水平矢量分隔线，尽量与后续内容同页。
func (b *Builder) Divider() {
	if b.err == nil {
		b.Document.Blocks = append(b.Document.Blocks, flow.Block{Kind: flow.KindThematicBreak, KeepWithNext: true})
	}
}
