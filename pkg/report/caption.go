package report

import (
	"errors"
	"fmt"

	"github.com/zc310/ofd/pkg/creator/flow"
)

var errTableCaption = errors.New("报告表题配置无效")

func (b *Builder) prepareTableCaption(table *flow.Table, opts TableOptions) error {
	switch {
	case opts.CaptionPrefix != "" && !opts.Numbered:
		return fmt.Errorf("%w: CaptionPrefix 需要启用 Numbered", errTableCaption)
	case opts.RepeatCaption && opts.Caption == "" && !opts.Numbered:
		return fmt.Errorf("%w: RepeatCaption 需要表题或自动编号", errTableCaption)
	case opts.ContinuationSuffix != "" && !opts.RepeatCaption:
		return fmt.Errorf("%w: ContinuationSuffix 需要启用 RepeatCaption", errTableCaption)
	}
	table.Caption, table.Numbered, table.CaptionPrefix = opts.Caption, opts.Numbered, opts.CaptionPrefix
	table.RepeatCaption, table.ContinuationSuffix = opts.RepeatCaption, opts.ContinuationSuffix
	if table.Numbered && table.CaptionPrefix == "" {
		table.CaptionPrefix = "表"
	}
	if table.RepeatCaption && table.ContinuationSuffix == "" {
		table.ContinuationSuffix = "（续）"
	}
	return b.cleanCaption(&table.Caption, &table.CaptionPrefix, &table.ContinuationSuffix)
}

// 图注与表题使用相同的题注字体。这里只处理不可显示字符，编号和续页由 flow 决定。
func (b *Builder) cleanCaption(fields ...*string) error {
	var m *textMeasurer
	for _, field := range fields {
		if *field == "" {
			continue
		}
		if m == nil {
			theme := &b.Document.Options.Theme
			name := theme.Caption.Font
			if name == "" {
				name = theme.Body.Font
			}
			font, ok := b.fonts[name]
			if !ok {
				return fmt.Errorf("%w: %q", errFontNotRegistered, name)
			}
			m = b.measurer(font)
		}
		text, err := m.clean(b.ctx, *field)
		if err != nil {
			return err
		}
		*field = text
	}
	return nil
}
