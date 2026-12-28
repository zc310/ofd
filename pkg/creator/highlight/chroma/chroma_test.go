package chroma

import (
	"context"
	"errors"
	"iter"
	"testing"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

// 用可控词法器覆盖 Chroma 文档约定的 panic 错误边界和禁止改写原文的约束。
type testLexer struct {
	chroma.Lexer

	tokenise func() (iter.Seq[chroma.Token], error)
}

func (l testLexer) Tokenise(string, ...chroma.TokeniseOption) (iter.Seq[chroma.Token], error) {
	return l.tokenise()
}

func TestCodeHighlightRejectsLexerErrorsAndChangedText(t *testing.T) {
	for _, kind := range []string{"error", "panic", "iterator_panic", "changed", "missing"} {
		t.Run(kind, func(t *testing.T) {
			lexer := testLexer{tokenise: func() (iter.Seq[chroma.Token], error) {
				switch kind {
				case "error":
					return nil, errors.New("分词失败")
				case "panic":
					panic("词法器失败")
				case "iterator_panic":
					return func(func(chroma.Token) bool) { panic("迭代失败") }, nil
				case "changed":
					return chroma.Literator(chroma.Token{Type: chroma.Text, Value: "changed"}), nil
				default:
					return chroma.Literator(chroma.Token{Type: chroma.Text, Value: "code"}), nil
				}
			}}
			if _, err := highlightCode(t.Context(), lexer, "code\n", 1); err == nil {
				t.Fatal("分词错误或改写原文未报错")
			}
		})
	}
}

// v3 不再使用 EOF 哨兵，零值词元不应让遍历提前结束。
func TestCodeHighlightConsumesV3SequenceUntilCompletion(t *testing.T) {
	lexer := testLexer{tokenise: func() (iter.Seq[chroma.Token], error) {
		return chroma.Literator(chroma.Token{}, chroma.Token{Type: chroma.Text, Value: "code\n"}), nil
	}}
	lines, err := highlightCode(t.Context(), lexer, "code\n", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || len(lines[0]) != 1 || lines[0][0].Text != "code" {
		t.Fatalf("词元序列被错误提前截断: %+v", lines)
	}
}

func TestCodeHighlightCancellationStopsV3Producer(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stopped := false
	lexer := testLexer{tokenise: func() (iter.Seq[chroma.Token], error) {
		return func(yield func(chroma.Token) bool) {
			defer func() { stopped = true }()
			if !yield(chroma.Token{Type: chroma.Text, Value: "co"}) {
				return
			}
			cancel()
			if yield(chroma.Token{Type: chroma.Text, Value: "de\n"}) {
				t.Error("取消后仍请求后续词元")
			}
		}, nil
	}}
	if _, err := highlightCode(ctx, lexer, "code\n", 1); err != context.Canceled { //nolint:errorlint // 验证原样返回取消错误。
		t.Fatalf("迭代期间取消错误被包装或吞掉: %v", err)
	}
	if !stopped {
		t.Fatal("取消后没有结束词元生产者")
	}
}

func TestCodeHighlightReturnsCancellationUnchanged(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := highlightCode(ctx, lexers.Get("go"), "return 42\n", 1); err != context.Canceled { //nolint:errorlint // 验证未被包装。
		t.Fatalf("分词取消错误被包装或吞掉: %v", err)
	}
}
