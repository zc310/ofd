package converter

import (
	"errors"
	"fmt"
	"io"

	"github.com/zc310/ofd/internal/render"
)

//nolint:gochecknoinits // 编码器按注册表约定在导入时注册。
func init() { Register(&texEncoder{}) }

var (
	errTeXOutputMissing = errors.New("未设置 TeX 输出参数")
	errTeXNoPages       = errors.New("文档没有页面")
)

type texEncoder struct{}

func (*texEncoder) Name() string         { return "tex" }
func (*texEncoder) Kind() Kind           { return KindDocument }
func (*texEncoder) Extensions() []string { return []string{".tex"} }
func (*texEncoder) MIME() string         { return "application/x-tex" }
func (e *texEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	if output == nil {
		return errTeXOutputMissing
	}
	return encodeOFD(input, output, conv, e.encodeDocuments)
}

func (*texEncoder) encodeDocuments(documents []*render.Document, output io.Writer, conv *Converter) (err error) {
	total := countDocumentPages(documents)
	if total == 0 {
		return errTeXNoPages
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}
	doc, err := render.NewTeXDocument(output, render.TeXOptions{Resolution: conv.dpi})
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := doc.Close(); err == nil {
			err = closeErr
		}
	}()
	return walkDocumentPages(documents, start, end, func(page documentPage) error {
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		surface, err := page.document.Page(page.page)
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
		}
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		if err := doc.AddPage(surface); err != nil {
			return fmt.Errorf("写入 TeX 第%d页失败: %w", page.pageNumber, err)
		}
		return conv.checkCancelled()
	})
}
