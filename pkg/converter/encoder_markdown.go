package converter

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"

	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/textdoc"
	markdownpkg "github.com/zc310/ofd/internal/textdoc/markdown"
)

type markdownEncoder struct{}

func (e *markdownEncoder) Name() string         { return "markdown" }
func (e *markdownEncoder) Kind() Kind           { return KindDocument }
func (e *markdownEncoder) Extensions() []string { return []string{".md", ".markdown"} }
func (e *markdownEncoder) MIME() string         { return "text/markdown" }
func (e *markdownEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	if documents, ok := textDocumentViews(input); ok {
		input = documents
	}
	return encodeOFD(input, output, conv, e.markdownFromDocuments)
}

func (e *markdownEncoder) markdownFromDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	return markdownDocuments(documents, output, conv)
}

// Markdown 提取 input 中 OFD 文档的文字并写入 Markdown 文档。
// “第 X 章”识别为二级标题，其他标题按字号和编号层级输出。
// 按页写出；出错或取消时应丢弃已经写入的部分输出。
func Markdown(ctx context.Context, input any, output io.Writer, opts ...Option) error {
	return Encode(ctx, "markdown", input, output, opts...)
}

func markdownDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	if output == nil {
		return errors.New("未设置Markdown输出参数")
	}
	if err := conv.checkCancelled(); err != nil {
		return err
	}
	docs := parserDocuments(documents)
	total := textdoc.Count(docs)
	if total == 0 {
		return errNoTextPages
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}
	if err := conv.checkCancelled(); err != nil {
		return err
	}

	writer := bufio.NewWriter(contextio.Writer(conv.Context(), output))
	title := strings.TrimSpace(conv.docTitle)
	if title == "" {
		title = "OFD 文档"
	}
	if _, err := writer.WriteString("# " + markdownpkg.EscapeLine(title) + "\n\n"); err != nil {
		return err
	}

	firstPage := true
	err = textdoc.WalkPages(conv.Context(), docs, start, end, func(page textdoc.Page) error {
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		if len(page.Entries) == 0 {
			return nil
		}
		if !firstPage {
			if _, err := writer.WriteString("\n---\n\n"); err != nil {
				return err
			}
		}
		firstPage = false
		// 页内布局推断只保留当前页，写出后即可释放条目和页面字符串。
		var markdown strings.Builder
		markdownpkg.RenderPage(&markdown, page.Entries, page.Height, conv.MarkdownTables())
		if _, err := writer.WriteString(markdown.String()); err != nil {
			return err
		}
		return writer.Flush()
	})
	if err != nil {
		return conv.resultError(err)
	}
	return conv.resultError(writer.Flush())
}
