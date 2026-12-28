// Package chroma 提供基于 Chroma 的代码高亮器。
package chroma

import (
	"context"
	"errors"
	"fmt"
	"strings"

	chromalib "github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/zc310/ofd/pkg/creator/highlight"
)

var errHighlight = errors.New("代码高亮失败")

// Highlighter 使用 Chroma 为代码着色。
type Highlighter struct{}

// New 创建使用 GitHub 浅色主题前景色的高亮器。
func New() Highlighter { return Highlighter{} }

// Highlight 按声明语言为代码着色。
func (Highlighter) Highlight(ctx context.Context, text, language string) ([][]highlight.Span, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lexer := lexers.Get(strings.ToLower(strings.TrimSpace(language)))
	if lexer == nil || lexer.Config().Name == "plaintext" {
		return nil, fmt.Errorf("%w：不支持的代码语言: %s", errHighlight, language)
	}
	return highlightCode(ctx, lexer, text+"\n", strings.Count(text, "\n")+1)
}

// 分词迭代器可能通过 panic 报错，在边界恢复供排版降级。
//
//nolint:nonamedreturns // 恢复 panic 时需要修改返回值。
func highlightCode(ctx context.Context, lexer chromalib.Lexer, text string, lineCount int) (lines [][]highlight.Span, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			lines, err = nil, fmt.Errorf("%w：代码分词失败: %v", errHighlight, failure)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	iterator, err := lexer.Tokenise(text, chromalib.WithState("root"))
	if err != nil {
		return nil, err
	}
	lines = make([][]highlight.Span, lineCount)
	style := styles.Get("github")
	foreground := &highlight.Color{R: 0x1f, G: 0x23, B: 0x28}
	palette := make(map[chromalib.Colour]*highlight.Color)
	offset, row := 0, 0
	for token := range iterator {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(text[offset:], token.Value) {
			return nil, fmt.Errorf("%w：代码分词改变了原文", errHighlight)
		}
		offset += len(token.Value)
		color := foreground
		if value := style.Get(token.Type).Colour; value.IsSet() && token.Type != chromalib.Error && !token.Type.InCategory(chromalib.Text) {
			color = palette[value]
			if color == nil {
				color = &highlight.Color{R: value.Red(), G: value.Green(), B: value.Blue()}
				palette[value] = color
			}
		}
		for _, part := range strings.SplitAfter(token.Value, "\n") {
			if content := strings.TrimSuffix(part, "\n"); content != "" && row < lineCount {
				lines[row] = append(lines[row], highlight.Span{Text: content, Color: color})
			}
			if strings.HasSuffix(part, "\n") {
				row++
			}
		}
	}
	if offset != len(text) || row != lineCount {
		return nil, fmt.Errorf("%w：代码分词丢失文字或换行", errHighlight)
	}
	return lines, nil
}
