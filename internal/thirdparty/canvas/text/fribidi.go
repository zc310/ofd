//go:build !fribidi || js

package text

import (
	"github.com/benoitkugler/textprocessing/fribidi"
)

// EmbeddingLevels returns the embedding levels for each rune of a mixed LTR/RTL string. A change in level means a change in direction.
func EmbeddingLevels(str []rune) []int {
	// 常见文本没有 RTL 字符或显式方向控制符，此时所有层级都是 0，可跳过
	// 双向算法的运行列表、括号配对和重排。0x0590 以下的非控制字符均为
	// LTR、数字或中性字符，不会产生奇数层级。
	simple := true
	for _, r := range str {
		if simpleBidiRune(r) {
			continue
		}
		if bidiTypeUnsafe(fribidi.GetBidiType(r)) {
			simple = false
			break
		}
	}
	if simple {
		return make([]int, len(str))
	}

	bidiTypes := make([]fribidi.CharType, len(str))
	bracketTypes := make([]fribidi.BracketType, len(str))
	for i, r := range str {
		bidiTypes[i] = fribidi.GetBidiType(r)
		// 括号只会影响中性字符的方向解析。
		if bidiTypes[i] == fribidi.ON {
			bracketTypes[i] = fribidi.GetBracket(r)
		}
	}

	pbase := fribidi.ParType(fribidi.ON) // neutral direction
	embeddingLevels, _ := fribidi.GetParEmbeddingLevels(bidiTypes, bracketTypes, &pbase)
	levels := make([]int, len(embeddingLevels))
	for i, level := range embeddingLevels {
		levels[i] = int(level)
	}

	// GetParEmbeddingLevels 只实现 L1 的前三步；行尾的空白和显式控制符
	// 需要按段落基本方向重置（UBA L1 第 4 步，原先由 ReorderLine 完成）。
	baseLevel := 0
	if pbase.IsRtl() {
		baseLevel = 1
	}
	for i := len(bidiTypes) - 1; 0 <= i; i-- {
		if !trailingBidiReset(bidiTypes[i]) {
			break
		}
		levels[i] = baseLevel
	}
	return levels
}

// simpleBidiRune 报告 rune 是否一定不会引入非零的嵌入层级（LTR 基本方向）。
func simpleBidiRune(r rune) bool {
	if 0x0590 <= r {
		return false
	}
	switch {
	case r == '\u200E': // LRM 是强 LTR 字符
		return true
	case r == '\u200F': // RLM
		return false
	case 0x202A <= r && r <= 0x202E: // LRE/RLE/PDF/LRO/RLO
		return false
	case 0x2066 <= r && r <= 0x2069: // LRI/RLI/FSI/PDI
		return false
	}
	return true
}

// bidiTypeUnsafe 报告字符是否可能产生 RTL、显式层级或阿拉伯数字层级。
func bidiTypeUnsafe(t fribidi.CharType) bool {
	// AN 在 LTR 段落中按 I1 提升到第 2 层，同样会改变分项结果。
	return t.IsRtl() || t == fribidi.AN || t == fribidi.LRE || t == fribidi.LRO ||
		t == fribidi.LRI || t == fribidi.FSI || t == fribidi.PDI || t == fribidi.PDF
}

// trailingBidiReset 对应 L1 第 4 步：行尾空白、边界中性字符和显式控制符
// 重置为段落基本层级。
func trailingBidiReset(t fribidi.CharType) bool {
	switch t {
	case fribidi.LRE, fribidi.RLE, fribidi.LRO, fribidi.RLO, fribidi.PDF,
		fribidi.BN, fribidi.WS:
		return true
	}
	return false
}
