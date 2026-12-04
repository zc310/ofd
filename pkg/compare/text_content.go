package compare

import (
	"context"
	"fmt"
	"strings"
	"unicode"
)

const maxTextOrigins = 200_000

func normalizeTextMode(mode string) (string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" || mode == "strict" || mode == "content" {
		return mode, nil
	}
	return "", fmt.Errorf("%w: 文本模式须为 strict 或 content", errTextInput)
}

// 内容模式仅整理空白与折行，不改写数字、标点、大小写或连字符。
// 来源映射按连续原文区间合并，避免为每个 Unicode 字符分配一个记录。
func prepareTextContent(ctx context.Context, source *TextSource) error {
	var out []rune
	var origins, pending []TextOrigin
	lineBreak := false
	appendOrigin := func(target *[]TextOrigin, origin TextOrigin) {
		n := len(*target)
		if n > 0 {
			last := &(*target)[n-1]
			if last.Line == origin.Line && last.Page == origin.Page && last.SourceEnd == origin.SourceStart &&
				last.End == origin.Start && last.End-last.Start == last.SourceEnd-last.SourceStart &&
				origin.End-origin.Start == origin.SourceEnd-origin.SourceStart {
				last.End, last.SourceEnd = origin.End, origin.SourceEnd
				return
			}
		}
		*target = append(*target, origin)
	}
	for _, line := range source.Lines {
		if err := ctx.Err(); err != nil {
			return err
		}
		offset := line.Start
		for _, r := range line.Text {
			if offset%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			origin := TextOrigin{SourceStart: offset, SourceEnd: offset + 1, Line: line.Number, Page: line.Page}
			offset++
			if unicode.IsSpace(r) {
				lineBreak = lineBreak || r == '\n' || r == '\r' || r == '\f'
				// 尚未确定是否保留空白，只按原文行聚合。
				if len(pending) > 0 && pending[len(pending)-1].Line == origin.Line {
					pending[len(pending)-1].SourceEnd = origin.SourceEnd
				} else {
					pending = append(pending, origin)
				}
				continue
			}
			if len(pending) > 0 && len(out) > 0 {
				space := true
				if lineBreak {
					previous := out[len(out)-1]
					space = !continuousWriting(previous) && !continuousWriting(r)
				}
				if space {
					start := len(out)
					out = append(out, ' ')
					for _, p := range pending {
						p.Start, p.End = start, start+1
						appendOrigin(&origins, p)
					}
				}
			}
			pending, lineBreak = pending[:0], false
			origin.Start, origin.End = len(out), len(out)+1
			out = append(out, r)
			appendOrigin(&origins, origin)
			if len(origins) > maxTextOrigins {
				return fmt.Errorf("%w: 内容来源映射超过 200000 段", errTextInput)
			}
			if len(out)%4096 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
		}
	}
	source.ComparedLines = []TextLine{}
	start, originIndex := 0, 0
	for i, r := range out {
		// 句界仅用于展示和局部对齐，拼接所有比较单元仍是完整规范化正文。
		end := i + 1
		boundary := strings.ContainsRune("。！？!?；;", r) ||
			(r == '.' && (end == len(out) || out[end] == ' '))
		if !boundary && end != len(out) {
			continue
		}
		line := TextLine{Number: len(source.ComparedLines) + 1, Start: start, End: end, Text: string(out[start:end])}
		for originIndex < len(origins) && origins[originIndex].End <= start {
			originIndex++
		}
		for j := originIndex; j < len(origins) && origins[j].Start < end; j++ {
			p := origins[j]
			from, to := max(p.Start, start), min(p.End, end)
			if p.End-p.Start == p.SourceEnd-p.SourceStart {
				p.SourceStart += from - p.Start
				p.SourceEnd -= p.End - to
			}
			p.Start, p.End = from, to
			line.Origins = append(line.Origins, p)
		}
		source.ComparedLines = append(source.ComparedLines, line)
		if len(source.ComparedLines) > maxPlainTextLines {
			return fmt.Errorf("%w: 内容比较单元超过 100000 段", errTextInput)
		}
		start = end
	}
	return ctx.Err()
}

func continuousWriting(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) ||
		strings.ContainsRune("，。！？；：、（）《》「」『』【】", r)
}
