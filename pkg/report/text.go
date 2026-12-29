package report

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/segmenter"
	layoutflow "github.com/zc310/ofd/internal/layout/flow"
	"golang.org/x/image/font/sfnt"
)

var (
	errUninitializedFont = errors.New("报告字体未初始化，请使用 LoadFont 加载字体")
	errTextDimensions    = errors.New("报告文字字号和可用宽度必须为有限正数")
)

func positiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

// PrepareText 将控制字符、非法 XML 字符和缺字转义为可见文本。
// 仅当 UAX #14 的不可断片段超过整行时按字素补硬换行，不向文字层插入零宽字符。
// size 以磅计，width 以毫米计，二者须为有限正数；ctx 和已加载的字体面不得为空。
func (f Font) PrepareText(ctx context.Context, text string, size, width float64) (string, error) {
	m := textMeasurer{face: f.Face}
	return m.prepare(ctx, text, size, width)
}

type textMeasurer struct {
	face  *sfnt.Font
	cache layoutflow.GlyphCache
}

func (b *Builder) measurer(f Font) *textMeasurer {
	b.metrics.face = f.Face
	return &b.metrics
}

func (m *textMeasurer) width(ctx context.Context, text []rune, size float64) (float64, error) {
	w := 0.0
	for i, r := range text {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		if r == '\n' {
			continue
		}
		glyph, advance, err := m.cache.Lookup(m.face, r)
		if err != nil {
			return 0, err
		}
		if glyph == 0 {
			// 转义文字中的字符也可能缺字，沿用字体的 .notdef 度量。
			advance, err = m.cache.Advance(m.face, glyph)
			if err != nil {
				return 0, err
			}
		}
		w += advance * size * 25.4 / 72
	}
	return w, nil
}

func (m *textMeasurer) prepare(ctx context.Context, text string, size, width float64) (string, error) {
	if err := m.validate(ctx); err != nil {
		return "", err
	}
	if !positiveFinite(size) || !positiveFinite(width) {
		return "", errTextDimensions
	}
	clean, total, err := m.sanitize(ctx, text, size)
	if err != nil || total <= width {
		return clean, err
	}
	return m.wrap(ctx, clean, size, width)
}

// clean 只处理不可显示字符，流式内容的换行留到最终排版时决定。
func (m *textMeasurer) clean(ctx context.Context, text string) (string, error) {
	if err := m.validate(ctx); err != nil {
		return "", err
	}
	clean, _, err := m.sanitize(ctx, text, 0)
	return clean, err
}

func (m *textMeasurer) validate(ctx context.Context) error {
	if ctx == nil {
		return errNilContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.face == nil {
		return errUninitializedFont
	}
	return nil
}

func (m *textMeasurer) sanitize(ctx context.Context, text string, size float64) (string, float64, error) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var clean strings.Builder
	clean.Grow(len(text))
	total := 0.0
	changed := false
	nextCheck := 0
	for i, r := range text {
		if i >= nextCheck {
			if err := ctx.Err(); err != nil {
				return "", 0, err
			}
			nextCheck = i + 1024
		}
		if r == '\n' {
			clean.WriteRune(r)
			continue
		}
		if r == '\t' {
			changed = true
			clean.WriteString("    ")
			continue
		}
		var glyph sfnt.GlyphIndex
		var advance float64
		var err error
		if size == 0 {
			glyph, err = m.cache.Index(m.face, r)
		} else {
			glyph, advance, err = m.cache.Lookup(m.face, r)
		}
		if err != nil {
			return "", 0, err
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0xfffe || r == 0xffff || glyph == 0 {
			changed = true
			if r <= 0xffff {
				fmt.Fprintf(&clean, "\\u%04X", r)
			} else {
				fmt.Fprintf(&clean, "\\U%08X", r)
			}
		} else {
			total += advance * size * 25.4 / 72
			clean.WriteRune(r)
		}
	}
	if changed {
		// 需要按转义后的实际字符重新度量。
		total = math.Inf(1)
	}
	return clean.String(), total, nil
}

func (m *textMeasurer) wrap(ctx context.Context, clean string, size, width float64) (string, error) {
	runes := []rune(clean)
	var out strings.Builder
	start := 0
	insert := func(at int) {
		if start == 0 {
			out.Grow(len(clean))
		}
		for _, r := range runes[start:at] {
			out.WriteRune(r)
		}
		out.WriteByte('\n')
		start = at
	}
	var breaker segmenter.Segmenter
	breaker.Init(runes)
	last := rune('\n')
	lines := breaker.LineIterator()
	for lines.Next() {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		part, offset := lines.Line().Text, lines.Line().Offset
		w, err := m.width(ctx, part, size)
		if err != nil {
			return "", err
		}
		if w > width {
			if last != '\n' {
				insert(offset)
			}
			used := 0.0
			for index, cluster := range layoutflow.TextClusters(part) {
				advance, err := m.width(ctx, cluster, size)
				if err != nil {
					return "", err
				}
				if used > 0 && used+advance > width {
					insert(offset + index)
					used = 0
				}
				used += advance
			}
		}
		if len(part) > 0 {
			last = part[len(part)-1]
		}
	}
	if start == 0 {
		return clean, nil
	}
	for _, r := range runes[start:] {
		out.WriteRune(r)
	}
	return out.String(), nil
}
