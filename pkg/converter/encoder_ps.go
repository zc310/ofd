package converter

import (
	"errors"
	"fmt"
	"io"

	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/version"
)

//nolint:gochecknoinits // 编码器按注册表约定在导入时注册。
func init() { Register(&psEncoder{}) }

var (
	errPSOutputMissing = errors.New("未设置 PS 输出参数")
	errPSNoPages       = errors.New("文档没有页面")
)

type psEncoder struct{}

func (*psEncoder) Name() string         { return "ps" }
func (*psEncoder) Kind() Kind           { return KindDocument }
func (*psEncoder) Extensions() []string { return []string{".ps"} }
func (*psEncoder) MIME() string         { return "application/postscript" }
func (e *psEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	if output == nil {
		return errPSOutputMissing
	}
	return encodeOFD(input, output, conv, e.encodeDocuments)
}

func (*psEncoder) encodeDocuments(documents []*render.Document, output io.Writer, conv *Converter) (err error) {
	total := countDocumentPages(documents)
	if total == 0 {
		return errPSNoPages
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}
	doc, err := render.NewPSDocument(output, render.PSOptions{
		Resolution: conv.dpi, Creator: "zc310/ofd v" + version.Version,
	})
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
			return fmt.Errorf("写入 PS 第%d页失败: %w", page.pageNumber, err)
		}
		return conv.checkCancelled()
	})
}
