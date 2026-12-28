// Package highlight 定义流式代码高亮接口。
package highlight

import "context"

// Color 是代码文字的 RGB 前景色。
type Color struct {
	R, G, B uint8
}

// Span 是带可选前景色的代码片段；Color 为空时使用默认代码文字色。
type Span struct {
	Text  string
	Color *Color
}

// Highlighter 为代码着色。返回的各行片段必须是有效 UTF-8，并完整保留输入的行数及文字。
// 同一字素跨越多个片段时使用该字素首个字符的颜色，避免颜色边界改变折行。
// 不支持的语言、其他错误或无效结果会使排版回退到灰色纯文本。
type Highlighter interface {
	Highlight(ctx context.Context, text, language string) ([][]Span, error)
}
