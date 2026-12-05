package converter

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/textdoc"
)

func init() {
	Register(&textEncoder{})
	Register(&markdownEncoder{})
}

type textEncoder struct{}

var (
	errNoTextPages = errors.New("文档没有页面")
	errTextOutput  = errors.New("未设置文本输出参数")
)

func (e *textEncoder) Name() string         { return "text" }
func (e *textEncoder) Kind() Kind           { return KindDocument }
func (e *textEncoder) Extensions() []string { return []string{".txt"} }
func (e *textEncoder) MIME() string         { return "text/plain" }
func (e *textEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	if documents, ok := textDocumentViews(input); ok {
		input = documents
	}
	return encodeOFD(input, output, conv, e.textFromDocuments)
}

func (e *textEncoder) textFromDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	if output == nil {
		return errTextOutput
	}
	total := countDocumentPages(documents)
	if total == 0 {
		return errNoTextPages
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}
	views := make([]*render.Document, len(documents))
	defer func() {
		for _, view := range views {
			view.Close()
		}
	}()
	for i, document := range documents {
		if document == nil || document.Document == nil {
			continue
		}
		views[i], err = document.NewTextView()
		if err != nil {
			return err
		}
	}
	writer := bufio.NewWriter(contextio.Writer(conv.Context(), output))
	firstPage, previousNeedsNewline, hasOutput := true, false, false
	var entries []textdoc.Entry
	err = walkDocumentPages(views, start, end, func(ref documentPage) error {
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		page, err := textdoc.ExtractPlainPageInto(conv.Context(), ref.document, ref.page, render.TextQueryOptions{
			Sources: render.TextOptions{IncludeAnnotations: true, IncludeWatermarks: true},
		}, entries)
		if err != nil {
			if conv.Context().Err() != nil {
				return conv.Context().Err()
			}
			return fmt.Errorf("提取第%d页文字失败: %w", ref.pageNumber, err)
		}
		entries = page.Entries
		if !firstPage {
			if previousNeedsNewline {
				if err := writer.WriteByte('\n'); err != nil {
					return err
				}
			}
			if err := writer.WriteByte('\f'); err != nil {
				return err
			}
			hasOutput = true
		}
		firstPage = false
		lines := arrangeTextLayout(page.Entries, page.Width)
		previousNeedsNewline = false
		for i, line := range lines {
			if i > 0 {
				if err := writer.WriteByte('\n'); err != nil {
					return err
				}
			}
			if _, err := writer.WriteString(line); err != nil {
				return err
			}
		}
		if len(lines) > 0 {
			lastLine := lines[len(lines)-1]
			previousNeedsNewline = lastLine != "" && !strings.HasSuffix(lastLine, "\n")
			hasOutput = hasOutput || len(lines) > 1 || lines[0] != ""
		}
		// 每页完成即写出，写入失败时不再提取后续页面。
		clear(entries)
		return writer.Flush()
	})
	if err != nil {
		return conv.resultError(err)
	}
	if hasOutput {
		if err := writer.WriteByte('\n'); err != nil {
			return conv.resultError(err)
		}
	}
	return conv.resultError(writer.Flush())
}

// Text 提取 input 中 OFD 文档的文字并写入 output。
// 不会保留字体、颜色和布局信息；不同文字对象按行输出，不同页面使用分页符分隔。
// 按源坐标近似聚行，不加载字体或度量实际字形宽度。
// 按页写出；出错或取消时应丢弃已经写入的部分输出。
func Text(ctx context.Context, input any, output io.Writer, opts ...Option) error {
	return Encode(ctx, "text", input, output, opts...)
}

// textDocumentViews 仅为内部文字提取借用解析模型，不创建字体或关闭调用方资源。
func textDocumentViews(input any) ([]*render.Document, bool) {
	var documents []*parser.Document
	switch value := input.(type) {
	case *parser.Document:
		documents = []*parser.Document{value}
	case []*parser.Document:
		documents = value
	default:
		return nil, false
	}
	docs := make([]*render.Document, len(documents))
	for i, d := range documents {
		docs[i] = &render.Document{Document: d}
	}
	return docs, true
}

// collectTextPages 按全局页码校验并提取页面。
func collectTextPages(ctx context.Context, documents []*render.Document, page int) ([]textdoc.Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	docs := parserDocuments(documents)
	total := textdoc.Count(docs)
	if total == 0 {
		return nil, errNoTextPages
	}
	start, end, err := pageRange(total, page)
	if err != nil {
		return nil, err
	}
	return textdoc.Collect(ctx, docs, start, end)
}

// parserDocuments 从 render.Document 中提取底层 parser.Document。
func parserDocuments(documents []*render.Document) []*parser.Document {
	docs := make([]*parser.Document, len(documents))
	for i, d := range documents {
		if d != nil {
			docs[i] = d.Document
		}
	}
	return docs
}

const textLayoutColumns = 80

// arrangeTextLayout 将文字对象按 y 聚成行、行内按 x 排列，并用前导和间隔空格
// 近似还原列位置。纯文本只有行列两个维度，因此只能做到近似对齐。
func arrangeTextLayout(entries []textdoc.Entry, pageWidth float64) []string {
	rows := textdoc.RowsInPlace(entries)
	if len(rows) == 0 {
		return nil
	}

	unit := pageWidth / textLayoutColumns
	if !textdoc.Finite(unit) || unit <= 0 {
		unit = 1
	}
	minX := textdoc.RowLeft(rows[0])
	for _, row := range rows[1:] {
		minX = math.Min(minX, textdoc.RowLeft(row))
	}

	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, layoutTextRow(row, minX, unit))
	}
	return lines
}

func layoutTextRow(row []textdoc.Entry, minX, unit float64) string {
	var builder strings.Builder
	width := 0

	for index, entry := range row {
		if index > 0 && touchingTextEntries(row[index-1], entry) {
			// 高亮等富文本会按颜色拆成多个文字对象；几何上连续的同字体片段
			// 直接拼接，不把对象边界变成额外空格，也不重复补原文已有的空白。
			builder.WriteString(entry.Text)
			width += textdoc.DisplayWidth(entry.Text)
			continue
		}
		column := textColumn((entry.X-minX)/unit, unit)
		switch {
		case index == 0:
			builder.WriteString(strings.Repeat(" ", column))
		case column > width:
			builder.WriteString(strings.Repeat(" ", column-width))
		default:
			builder.WriteByte(' ')
			column = width + 1
		}
		builder.WriteString(entry.Text)
		width = column + textdoc.DisplayWidth(entry.Text)
	}
	return builder.String()
}

func touchingTextEntries(previous, next textdoc.Entry) bool {
	tolerance := 0.01
	if previous.WidthEstimated {
		tolerance = math.Max(tolerance, previous.Size*0.1)
	}
	return previous.FontName != "" && previous.FontName == next.FontName &&
		previous.Width > 0 && previous.Size > 0 &&
		math.Abs(previous.Size-next.Size) < 0.001 && math.Abs(previous.Y-next.Y) < 0.001 &&
		math.Abs(previous.X+previous.Width-next.X) < tolerance
}

// textColumn 把行内横向偏移换算成列号，并限制在版心列数内。
//
// 损坏文档可能写入远超页面尺寸的坐标，例如实测样本中 TextObject 的 Boundary
// 达到 1e14mm。若不设上限，该偏移换算出的列号会直接决定前导空格数量，
// strings.Repeat 将申请到无法分配的内存并触发 runtime out of memory，因此
// 必须在换算成 int 之前就截断，避免 int 转换本身溢出。
func textColumn(offset, unit float64) int {
	if !textdoc.Finite(offset) || !textdoc.Finite(unit) || unit <= 0 || offset <= 0 {
		return 0
	}
	if offset >= float64(textLayoutColumns) {
		return textLayoutColumns
	}
	return int(math.Round(offset))
}
