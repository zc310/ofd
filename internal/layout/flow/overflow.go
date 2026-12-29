package flow

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (e *engine) wrapAnywhere(style TextStyle) bool {
	mode := style.OverflowWrap
	if mode == "" {
		mode = e.state.opts.OverflowWrap
	}
	return mode == "anywhere"
}

// overflowUnits 在完整片段上找字素边界，再按各自的实际字体累计推进量。
// 回调拿到单元的字节长度与宽度；行内代码、脚注编号保留原来的粘连约束。
func (e *engine) overflowUnits(segment []atom, visit func(int, float64)) {
	if len(segment) == 1 {
		a := segment[0]
		if a.glue != 0 || utf8.RuneCountInString(a.text) == 1 {
			visit(len(a.text), a.width)
			return
		}
	}
	var text []rune
	for _, a := range segment {
		text = append(text, []rune(a.text)...)
	}
	index, pos, length := 0, 0, 0
	width := 0.0
	for _, cluster := range TextClusters(text) {
		if err := e.state.ctx.Err(); err != nil {
			e.state.err = err
			return
		}
		n := 0
		for _, r := range cluster {
			n += utf8.RuneLen(r)
		}
		length += n
		glue := 0
		for n > 0 {
			a := segment[index]
			take := min(n, len(a.text)-pos)
			width += e.state.width(a.text[pos:pos+take], a.size, a.key.font) * atomScale(a)
			n -= take
			pos += take
			glue = a.glue
			if pos == len(a.text) {
				index++
				pos = 0
			}
		}
		if glue != 0 && index < len(segment) && segment[index].glue == glue {
			continue
		}
		visit(length, width)
		length, width = 0, 0
	}
}

// splitOverflow 仅在换行处拆分绘制片段，保留链接、样式和缩放；首行扣除缩进。
func (e *engine) splitOverflow(segment []atom, first, width float64, emit func([]atom)) []atom {
	// 末尾空白不能触发额外换行，仍保留给后续文字的正常间距处理。
	visible := 0
	for _, a := range segment {
		visible += len(a.text)
	}
	for _, a := range slices.Backward(segment) {
		s := a.text
		trimmed := strings.TrimRightFunc(s, unicode.IsSpace)
		visible -= len(s) - len(trimmed)
		if trimmed != "" {
			break
		}
	}
	index, pos := 0, 0
	takeLine := func(length int) []atom {
		var line []atom
		for length > 0 {
			a := segment[index]
			n := min(length, len(a.text)-pos)
			if n != len(a.text) {
				a.text = a.text[pos : pos+n]
				a.width = e.state.width(a.text, a.size, a.key.font) * atomScale(a)
				a.space = isWhitespace(a.text)
			}
			line = append(line, a)
			length -= n
			pos += n
			if pos == len(segment[index].text) {
				index++
				pos = 0
			}
		}
		return line
	}
	used, limit := 0.0, first
	length := 0
	e.overflowUnits(segment, func(n int, advance float64) {
		if visible > 0 && length > 0 && used+advance > limit+0.001 {
			emit(takeLine(length))
			length, used, limit = 0, 0, width
		}
		visible -= n
		length += n
		used += advance
	})
	return takeLine(length)
}
