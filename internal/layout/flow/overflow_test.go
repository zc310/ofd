package flow

import (
	"strings"
	"testing"
)

func TestOverflowWrapRespectsIndentNormalBreaksAndTrailingSpaces(t *testing.T) {
	e := codeWrapEngine(t)
	style := TextStyle{Font: "Mono", Size: 12, LineHeight: 1.5, OverflowWrap: "anywhere"}
	unit := e.state.width("X", ptToMM(style.Size), style.Font)
	for _, tc := range []struct {
		text string
		want string
	}{
		{"abcdefghijklm    \nZ", "abcde|fghijklm|Z"},
		{"A test", "A|test"},
		{"abcde   ", "abcde"},
		{`ABCD\u0000EFGH`, `ABCD|\u0000EF|GH`},
	} {
		lines := e.breakLines([]Run{{Text: tc.text}}, style, unit*8, unit*3)
		got := make([]string, 0, len(lines))
		for _, line := range lines {
			var text strings.Builder
			for _, a := range line.atoms {
				text.WriteString(a.text)
			}
			got = append(got, text.String())
		}
		if e.state.err != nil || strings.Join(got, "|") != tc.want {
			t.Errorf("%q 断行得到 %q，期望 %q，错误 %v", tc.text, got, tc.want, e.state.err)
		}
	}
}

func TestOverflowWrapKeepsGraphemeAcrossStyledAtoms(t *testing.T) {
	e := codeWrapEngine(t)
	key := metricKey{font: "Mono"}
	unit := e.state.width("x", 3, "Mono")
	segment := []atom{
		{text: "xe", size: 3, key: key, width: 2 * unit},
		{text: "\u0301yz", size: 3, key: key, strike: true, href: "https://example.org"},
	}
	var lines []string
	add := func(line []atom) {
		var s strings.Builder
		for _, a := range line {
			if strings.Contains(a.text, "\u0301") && (!a.strike || a.href == "") {
				t.Fatal("组合字符的链接或样式丢失")
			}
			s.WriteString(a.text)
		}
		lines = append(lines, s.String())
	}
	add(e.splitOverflow(segment, unit*2, unit*2, add))
	if got := strings.Join(lines, "|"); !strings.Contains(got, "e\u0301") || strings.Join(lines, "") != "xe\u0301yz" || len(lines) < 2 {
		t.Fatalf("跨样式组合字符断行异常：%q", got)
	}
}
