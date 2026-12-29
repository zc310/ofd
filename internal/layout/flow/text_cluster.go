package flow

import (
	"iter"
	"strconv"

	"github.com/go-text/typesetting/segmenter"
)

// TextClusters 按 rune 偏移返回完整字素。可见 Unicode 转义保留为一个单元，
// 最后一位数字附带的组合字符也归入该单元。
func TextClusters(text []rune) iter.Seq2[int, []rune] {
	return func(yield func(int, []rune) bool) {
		var breaker segmenter.Segmenter
		breaker.Init(text)
		it := breaker.GraphemeIterator()
		for it.Next() {
			g := it.Grapheme()
			cluster := g.Text
			if cluster[0] == '\\' {
				length := escapeLength(text[g.Offset:])
				for len(cluster) < length && it.Next() {
					next := it.Grapheme()
					cluster = text[g.Offset : next.Offset+len(next.Text)]
				}
			}
			if !yield(g.Offset, cluster) {
				return
			}
		}
	}
}

func escapeLength(text []rune) int {
	if len(text) < 6 {
		return 0
	}
	length := 6
	switch text[1] {
	case 'u':
	case 'U':
		length = 10
	default:
		return 0
	}
	if len(text) < length {
		return 0
	}
	if _, err := strconv.ParseUint(string(text[2:length]), 16, 32); err != nil {
		return 0
	}
	return length
}
