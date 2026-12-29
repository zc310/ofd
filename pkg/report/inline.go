package report

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/zc310/ofd/pkg/creator/flow"
)

// RichParagraph 添加带行内样式和链接的正文。片段在添加时复制，空切片不占空间。
// Bold 优先使用已加载的同族粗体，缺少相应字形样式时沿用已有字体。
func (b *Builder) RichParagraph(runs []flow.Run) {
	if b.err != nil || len(runs) == 0 {
		return
	}
	style := b.Document.Options.Theme.Body
	runs = slices.Clone(runs)
	b.err = b.prepareRuns(runs, style.Font)
	if b.err == nil {
		b.Document.Blocks = append(b.Document.Blocks, flow.Block{Kind: flow.KindParagraph, Runs: runs})
	}
}

// Footnote 注册页底脚注，供正文或表格中的独立 flow.Run{Footnote: id} 引用。
// 按首次引用顺序编号，同页只显示一次。定义可晚于引用，Build 时校验。
func (b *Builder) Footnote(note flow.Footnote) {
	if b.err != nil {
		return
	}
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	opts := &b.Document.Options
	name := opts.Theme.Body.Font
	if style := opts.FootnoteStyle; style != nil && style.Font != "" {
		name = style.Font
	}
	if note.Style = cloneValue(note.Style); note.Style != nil {
		note.Style.Color = cloneCellColor(note.Style.Color)
		if note.Style.Font != "" {
			name = note.Style.Font
		}
	}
	note.Runs = slices.Clone(note.Runs)
	if b.err = b.prepareInline(&note.Text, note.Runs, name); b.err == nil {
		opts.Footnotes = append(opts.Footnotes, note)
	}
}

func (b *Builder) prepareInline(text *string, runs []flow.Run, name string) error {
	f, ok := b.fonts[name]
	if !ok {
		return fmt.Errorf("%w: %q", errFontNotRegistered, name)
	}
	if len(runs) > 0 {
		return b.prepareRuns(runs, name)
	}
	var err error
	*text, err = b.measurer(f).clean(b.ctx, *text)
	return err
}

// prepareRuns 按片段字体转义文字，保留跨片段的 CRLF 语义。
func (b *Builder) prepareRuns(runs []flow.Run, base string) error {
	previousCR := false
	for i := range runs {
		run := &runs[i]
		name := run.Font
		if name == "" {
			name = base
		}
		if run.Bold && name == "Flow-Regular" && b.Document.Options.BoldFont != "" {
			name = b.Document.Options.BoldFont
		}
		f, ok := b.fonts[name]
		if !ok {
			return fmt.Errorf("%w: %q", errFontNotRegistered, name)
		}
		if run.Text != "" {
			if previousCR {
				run.Text = strings.TrimPrefix(run.Text, "\n")
			}
			previousCR = strings.HasSuffix(run.Text, "\r")
		} else if run.PageRef != "" || run.TitleRef != "" || run.CaptionRef != "" || run.Footnote != "" {
			previousCR = false
		}
		clean, err := b.measurer(f).clean(b.ctx, run.Text)
		if err != nil {
			return err
		}
		run.Text = clean
	}
	return nil
}

// BulletList 添加无序列表。字体没有圆点时使用短横线。
func (b *Builder) BulletList(items []string) { b.list(items, false) }

// NumberedList 添加从 1 开始的有序列表，每次调用重新编号。
func (b *Builder) NumberedList(items []string) { b.list(items, true) }

func (b *Builder) list(items []string, ordered bool) {
	if b.err != nil || len(items) == 0 {
		return
	}
	style := b.Document.Options.Theme.Body
	f, ok := b.fonts[style.Font]
	if !ok {
		b.err = fmt.Errorf("%w: %q", errFontNotRegistered, style.Font)
		return
	}
	m := b.measurer(f)
	marker := "•"
	if !ordered {
		glyph, err := m.cache.Index(f.Face, '•')
		if err != nil {
			b.err = err
			return
		}
		if glyph == 0 {
			marker = "-"
		}
	}
	blocks := make([]flow.Block, 0, len(items))
	for i, item := range items {
		if ordered {
			marker = strconv.Itoa(i+1) + "."
		}
		text, err := m.clean(b.ctx, item)
		if err != nil {
			b.err = err
			return
		}
		blocks = append(blocks, flow.Block{Kind: flow.KindListItem, Marker: marker, Text: text})
	}
	b.Document.Blocks = append(b.Document.Blocks, blocks...)
}
