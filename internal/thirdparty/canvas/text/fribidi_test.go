//go:build !fribidi || js

package text

import (
	"testing"

	"github.com/benoitkugler/textprocessing/fribidi"
)

// referenceEmbeddingLevels 保留完整的双向算法结果，用于校验只计算层级、
// 跳过视觉重排的快速路径。
func referenceEmbeddingLevels(str []rune) []int {
	pbase := fribidi.CharType(fribidi.ON)
	vis, _ := fribidi.LogicalToVisual(fribidi.DefaultFlags, str, &pbase)
	levels := make([]int, len(str))
	for i, level := range vis.EmbeddingLevels {
		levels[i] = int(level)
	}
	return levels
}

// EmbeddingLevels 必须与完整双向算法的层级一致，包括 RTL、显式控制符、
// 阿拉伯数字和行尾空白的层级重置。
func TestEmbeddingLevelsMatchesBidiAlgorithm(t *testing.T) {
	for _, value := range []string{
		"",
		"abc",
		"The quick brown fox jumps over the lazy dog.",
		"中华人民共和国字体渲染测试",
		"abc العربية def",
		"العربية",
		"עברית",
		"abc \u05d0\u05d1\u05d2 def",
		"123 \u05d0 456",
		"a١٢٣b",
		"abc\u202bdef\u202c",
		"abc\u202adef\u202c",
		"abc\u202edef\u202c",
		"\u2067abc\u2069 def",
		"\u2066\u05d0\u2069 def",
		"العربية   ",
		"\u202babc\u202c   ",
		"abc\nالعربية\n123",
		"a(b)c",
		"a(\u05d0)b",
		"مرحبا (test) 123",
	} {
		runes := []rune(value)
		want := referenceEmbeddingLevels(runes)
		got := EmbeddingLevels(runes)
		if len(got) != len(want) {
			t.Fatalf("%q: 层级数量为 %d，期望 %d", value, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%q: 第 %d 个字符层级为 %d，期望 %d，全部为 %v", value, i, got[i], want[i], got)
			}
		}
	}
}

// 0x0590 以下的快速判定不能漏掉任何 RTL、显式方向控制或阿拉伯数字字符。
func TestSimpleBidiRuneBelowHebrewHasNoRtlType(t *testing.T) {
	for r := range rune(0x0590) {
		if !simpleBidiRune(r) {
			continue
		}
		if bidiTypeUnsafe(fribidi.GetBidiType(r)) {
			t.Fatalf("U+%04X 被误判为简单 LTR 字符", r)
		}
	}
}
