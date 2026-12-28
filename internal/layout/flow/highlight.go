package flow

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/highlight"
)

type codeSpan struct {
	text  string
	color *creator.Color
}

// 高亮只能改变颜色；结果不完整或改写原文时回退为灰色纯文本。
func codeSpans(ctx context.Context, text, language string, highlighter highlight.Highlighter) ([][]codeSpan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lines := splitCodeLines(text)
	plain := make([][]codeSpan, len(lines))
	gray := &creator.Color{R: 0x57, G: 0x60, B: 0x6a}
	for i, line := range lines {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lines[i] = expandCodeTabs(line)
		plain[i] = []codeSpan{{text: lines[i], color: gray}}
	}
	language = strings.ToLower(strings.TrimSpace(language))
	if highlighter == nil || language == "" || len(lines) == 0 {
		return plain, nil
	}
	result, err := highlighter.Highlight(ctx, strings.Join(lines, "\n"), language)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(result) != len(lines) {
		return plain, nil //nolint:nilerr // 高亮失败时保留原始纯文本。
	}
	colored := make([][]codeSpan, len(lines))
	// 保留高亮器的颜色引用关系，避免合并原本独立的文字片段。
	palette := make(map[*highlight.Color]*creator.Color)
	for i, line := range result {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		offset := 0
		for _, span := range line {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !utf8.ValidString(span.Text) || !strings.HasPrefix(lines[i][offset:], span.Text) {
				return plain, nil
			}
			offset += len(span.Text)
			if span.Text == "" {
				continue
			}
			var color *creator.Color
			if span.Color != nil {
				color = palette[span.Color]
				if color == nil {
					color = &creator.Color{R: span.Color.R, G: span.Color.G, B: span.Color.B}
					palette[span.Color] = color
				}
			}
			colored[i] = append(colored[i], codeSpan{text: span.Text, color: color})
		}
		if offset != len(lines[i]) {
			return plain, nil
		}
	}
	return colored, nil
}
