package flow

import (
	"strings"
	"testing"
)

func TestSegmentsKeepEarlierTextAndStylesAfterBufferReuse(t *testing.T) {
	e := codeWrapEngine(t)
	key := metricKey{font: "Mono"}
	first := e.segments([]Run{{Text: "first", Strike: true, Href: "https://example.org"}}, 12, key)
	for _, n := range []int{5, 6, 32, 256, 4096, 1} {
		text := strings.Repeat("X", n)
		got := e.segments([]Run{{Text: text}}, 12, key)
		if len(got) == 0 || got[0][0].text != text || got[0][0].strike || got[0][0].href != "" {
			t.Fatalf("长度 %d 的文字复用了先前样式或文字：%v", n, e.state.err)
		}
	}
	if len(first) == 0 || first[0][0].text != "first" || !first[0][0].strike || first[0][0].href != "https://example.org" {
		t.Fatal("复用临时空间改变了先前分段")
	}
	if cap(e.segmentStyles) > 256 || cap(e.segmentRunes) > 256 {
		t.Fatal("长段落的临时空间未释放")
	}
}
