package flow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/highlight"
	chromahighlight "github.com/zc310/ofd/pkg/creator/highlight/chroma"
)

type testHighlighter func(context.Context, string, string) ([][]highlight.Span, error)

func (h testHighlighter) Highlight(ctx context.Context, text, language string) ([][]highlight.Span, error) {
	return h(ctx, text, language)
}

func TestCodeHighlightDefaultsAndInvalidResultsFallBack(t *testing.T) {
	for name, h := range map[string]highlight.Highlighter{
		"未配置": nil,
		"错误": testHighlighter(func(context.Context, string, string) ([][]highlight.Span, error) {
			return nil, errors.New("失败")
		}),
		"行数不符": testHighlighter(func(context.Context, string, string) ([][]highlight.Span, error) {
			return nil, nil
		}),
		"改写原文": testHighlighter(func(context.Context, string, string) ([][]highlight.Span, error) {
			return [][]highlight.Span{{{Text: "changed"}}}, nil
		}),
	} {
		t.Run(name, func(t *testing.T) {
			lines, err := codeSpans(t.Context(), "\treturn 42", "go", h)
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 1 || len(lines[0]) != 1 || lines[0][0].text != "    return 42" ||
				lines[0][0].color == nil || lines[0][0].color.R != 0x57 ||
				lines[0][0].color.G != 0x60 || lines[0][0].color.B != 0x6a {
				t.Fatalf("未回退为灰色原文: %+v", lines)
			}
		})
	}
}

func TestCodeHighlightRejectsSpansSplittingUTF8(t *testing.T) {
	h := testHighlighter(func(_ context.Context, text, _ string) ([][]highlight.Span, error) {
		return [][]highlight.Span{{{Text: text[:1]}, {Text: text[1:]}}}, nil
	})
	lines, err := codeSpans(t.Context(), "é", "go", h)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || len(lines[0]) != 1 || lines[0][0].text != "é" {
		t.Fatalf("跨 UTF-8 字节切分未回退为完整原文: %+v", lines)
	}
	if color := lines[0][0].color; color == nil || color.R != 0x57 || color.G != 0x60 || color.B != 0x6a {
		t.Fatalf("跨 UTF-8 字节切分应回退灰色: %+v", color)
	}
}

func TestCodeHighlightUsesDeclaredLanguageAndPreservesPhysicalLines(t *testing.T) {
	t.Parallel()
	for _, language := range []string{"go", "golang", "GO", "js", "javascript", "python", "json", "yaml", "sh"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			source := "\treturn 42 // note\r\n\n  value = \"hello\""
			lines, err := codeSpans(t.Context(), source, language, chromahighlight.New())
			if err != nil {
				t.Fatal(err)
			}
			if len(lines) != 3 {
				t.Fatalf("高亮改变了物理行数: %d", len(lines))
			}
			for i, want := range splitCodeLines(source) {
				var got strings.Builder
				for _, span := range lines[i] {
					got.WriteString(span.text)
				}
				if got.String() != expandCodeTabs(want) {
					t.Fatalf("高亮改写了第 %d 行: %q", i, got.String())
				}
			}
		})
	}
}

func TestCodeHighlightKeepsMultilineCommentsAndStrings(t *testing.T) {
	lines, err := codeSpans(t.Context(), "/* first\nsecond */\nvar s = `first\nsecond`", "go", chromahighlight.New())
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || len(lines[0]) != 1 || len(lines[1]) != 1 || len(lines[3]) == 0 {
		t.Fatalf("跨行词元被错误拆分: %+v", lines)
	}
	if color := lines[1][0].color; color.R != 0x57 || color.G != 0x60 || color.B != 0x6a {
		t.Fatalf("续行注释没有保持 GitHub 灰色: %+v", color)
	}
	for _, span := range lines[3] {
		if color := span.color; color.R != 0x0a || color.G != 0x30 || color.B != 0x69 {
			t.Fatalf("续行字符串没有保持 GitHub 深蓝色: %+v", color)
		}
	}
}

func TestCodeWithoutKnownLanguageStaysGrayAndDoesNotGuess(t *testing.T) {
	for _, language := range []string{"", " ", "unknown-ofd-language", "text", "plaintext", "txt"} {
		t.Run(language, func(t *testing.T) {
			lines, err := codeSpans(t.Context(), "func main() {\n    return 42\n}", language, chromahighlight.New())
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range lines {
				if len(line) != 1 {
					t.Fatalf("未标注语言的代码不应分词: %+v", line)
				}
				if color := line[0].color; color.R != 0x57 || color.G != 0x60 || color.B != 0x6a {
					t.Fatalf("无语言或未知语言应使用灰字: %+v", color)
				}
			}
		})
	}
}

func TestCodeHighlightReturnsCancellationUnchanged(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := codeSpans(ctx, "return 42", "go", chromahighlight.New()); err != context.Canceled { //nolint:errorlint // 转换链要求原样返回取消错误。
		t.Fatalf("取消错误被包装或吞掉: %v", err)
	}
}
