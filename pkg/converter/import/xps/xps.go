// Package xps 为 converter 注册 XPS 导入器，以及 XPS→PDF 的直接转换器。
// 转换依赖目标机器已安装 libgxps 的 xpstopdf 命令。
package xps

import (
	"fmt"
	"io"

	"github.com/zc310/ofd/internal/convert/inputfile"
	"github.com/zc310/ofd/internal/convert/xps"
	"github.com/zc310/ofd/internal/pdf2ofd"
	"github.com/zc310/ofd/pkg/converter"
)

type xpsImporter struct{}

func (xpsImporter) Name() string         { return "xps" }
func (xpsImporter) Extensions() []string { return []string{".xps"} }
func (xpsImporter) MIME() string         { return "application/vnd.ms-xpsdocument" }

func (xpsImporter) Import(input any, output io.Writer, conv *converter.Converter) error {
	pdf, err := convertToPDF(input, conv)
	if err != nil {
		return err
	}
	return pdf2ofd.ConvertWithOptions(conv.Context(), pdf, output, "", conv.PDFImportOptions())
}

type xpsTransformer struct{}

func (xpsTransformer) From() []string { return []string{"xps"} }
func (xpsTransformer) To() string     { return "pdf" }

func (xpsTransformer) Transform(input any, output io.Writer, conv *converter.Converter) error {
	if output == nil {
		return fmt.Errorf("未设置 PDF 输出参数")
	}
	pdf, err := convertToPDF(input, conv)
	if err != nil {
		return err
	}
	_, err = output.Write(pdf)
	return err
}

func convertToPDF(input any, conv *converter.Converter) ([]byte, error) {
	tempDir := ""
	if conv != nil {
		tempDir = conv.TempDir()
	}
	path, cleanup, err := inputfile.Prepare(conv.Context(), input, inputfile.Options{
		TempDir: tempDir, Extension: ".xps", Limit: conv.TempInputLimit(),
	})
	if err != nil {
		return nil, err
	}
	defer cleanup()
	options := xps.Options{TempDir: tempDir}
	if conv != nil {
		options.Xpstopdf = conv.XpstopdfPath()
		options.Timeout = conv.OfficeTimeout()
	}
	return xps.ConvertToPDF(conv.Context(), path, options)
}

func init() {
	converter.RegisterImporter(xpsImporter{})
	converter.RegisterTransformer(xpsTransformer{})
}
