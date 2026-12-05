package textdoc

import (
	"context"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/pkg/spec"
)

// ExtractPositionedPage 为纯文本转换和页面比较提取同一套带坐标的片段。
// options 显式选择文字来源；不创建或关闭调用方的渲染文档。
func ExtractPositionedPage(ctx context.Context, document *render.Document, page *parser.Page, options render.TextQueryOptions) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	layouts, err := document.QueryTextLayouts(page, options)
	if err != nil {
		return Page{}, err
	}
	for i := range layouts {
		layout := &layouts[i]
		if layout.TemplateID != 0 {
			continue
		}
		if font := document.GetFont(spec.StID(layout.Font)); font != nil {
			layout.FallbackFontFamily = strings.TrimSpace(font.FontName)
			if layout.FallbackFontFamily == "" {
				layout.FallbackFontFamily = strings.TrimSpace(font.FamilyName)
			}
		}
	}
	entries, err := EntriesFromLayouts(ctx, layouts)
	if err != nil {
		return Page{}, err
	}
	box, err := page.PhysicalBox()
	if err != nil {
		return Page{}, err
	}
	return Page{Entries: entries, Width: box.Width, Height: box.Height, Source: page, Owner: document.Document}, nil
}

// ExtractPlainPage 为纯文本导出提取近似位置，不加载字体或构造完整字符布局。
func ExtractPlainPage(ctx context.Context, document *render.Document, page *parser.Page, options render.TextQueryOptions) (Page, error) {
	return ExtractPlainPageInto(ctx, document, page, options, nil)
}

// ExtractPlainPageInto 复用调用方独占的条目缓冲区，返回值借用其存储。
// 下次复用前必须消费完当前页面，不能同时保留多页的条目引用。
func ExtractPlainPageInto(ctx context.Context, document *render.Document, page *parser.Page, options render.TextQueryOptions, buffer []Entry) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	entries := buffer[:0]
	err := document.WalkTextSpans(page, options, func(layout render.TextLayout) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries = appendLayoutEntries(entries, layout)
		return nil
	})
	if err != nil {
		return Page{}, err
	}
	box, err := page.PhysicalBox()
	if err != nil {
		return Page{}, err
	}
	return Page{Entries: entries, Width: box.Width, Height: box.Height, Source: page, Owner: document.Document}, nil
}

// EntriesFromLayouts 从映射到页面坐标的字符布局重建片段；绘制顺序不等于阅读顺序。
// 定位复用渲染层对 GB/T 33190—2016 §8.1.5、§11.2、§11.3 的实现，
// 聚行和片段间空格属于版面启发式，不是标准规定的文档逻辑结构。
func EntriesFromLayouts(ctx context.Context, layouts []render.TextLayout) ([]Entry, error) {
	entries := make([]Entry, 0, len(layouts))
	for _, layout := range layouts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entries = appendLayoutEntries(entries, layout)
	}
	return entries, ctx.Err()
}

func appendLayoutEntries(entries []Entry, layout render.TextLayout) []Entry {
	entry := Entry{Text: EnsureUTF8(layout.Text), X: layout.X, Y: layout.Y,
		Width: layout.Width, Size: layout.Size, FontName: layout.FallbackFontFamily,
		Bold: layout.Bold, Italic: layout.Italic, WidthEstimated: layout.WidthEstimated}
	switch layout.Source {
	case render.TextSourceTemplate:
		entry.Source = EntrySourceTemplate
	case render.TextSourceAnnotation, render.TextSourceWatermark, render.TextSourceSeal:
		entry.Source = EntrySourceAnnotation
	}
	// 竖排、反向或旋转文字仍保留 run 内的原始字符顺序。
	directional := layout.ReadDirection != 0
	for _, glyph := range layout.Glyphs {
		if math.Abs(glyph.Angle) > 1 {
			directional = true
			break
		}
	}
	if directional || len(layout.Glyphs) == 0 || !utf8.ValidString(layout.Text) {
		entries = append(entries, entry)
		return entries
	}
	// 同一 TextCode 可通过 DeltaY 跨行；按实际字符位置拆分，避免
	// 使用整个 TextObject 的 Boundary 宽度覆盖其它 TextCode。
	for start := 0; start < len(layout.Glyphs); {
		first := layout.Glyphs[start]
		end, right := start, first.X
		var text strings.Builder
		for end < len(layout.Glyphs) {
			glyph := layout.Glyphs[end]
			if math.Abs(glyph.Y-first.Y) > RowTolerance(layout.Size, layout.Size, 1) {
				break
			}
			text.WriteString(glyph.Text)
			right = math.Max(right, glyph.X+glyph.Width)
			end++
		}
		entry.Text, entry.X, entry.Y, entry.Width = text.String(), first.X, first.Y, right-first.X
		entries = append(entries, entry)
		start = end
	}
	return entries
}

// ReadingText 按从上到下、同行从左到右聚合片段。保留源片段中的
// 空白，只在片段间存在可见字距时补空格，去掉行首尾的排版填充空白。
func ReadingText(ctx context.Context, entries []Entry) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var text strings.Builder
	for _, row := range Rows(entries) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var line strings.Builder
		var previous Entry
		for i, entry := range row {
			if i > 0 && line.Len() > 0 {
				last, _ := utf8.DecodeLastRuneInString(previous.Text)
				first, _ := utf8.DecodeRuneInString(entry.Text)
				gap := entry.X - (previous.X + previous.Width)
				size := math.Min(previous.Size, entry.Size)
				if !unicode.IsSpace(last) && !unicode.IsSpace(first) && gap > math.Max(0.1, size*0.2) {
					line.WriteByte(' ')
				}
			}
			line.WriteString(entry.Text)
			previous = entry
		}
		value := strings.TrimSpace(line.String())
		if value == "" {
			continue
		}
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(value)
	}
	return text.String(), ctx.Err()
}
