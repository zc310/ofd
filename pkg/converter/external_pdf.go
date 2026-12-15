package converter

import (
	"errors"
	"io"
)

var errExternalPDFOutputMissing = errors.New("未设置外部转换输出参数")

// ExternalPDFRoute 执行已匹配的外部 PDF 后端，并按请求输出 PDF 或 OFD。
type ExternalPDFRoute func(input any, output io.Writer, conv *Converter) error

// WithExternalPDFRoutes 为本次 Convert 提供外部 PDF 路由。resolve 收到调用方指定的
// 输入格式、路径输入的文件名和规范化的目标格式，未匹配时返回 nil。可传入
// pkg/converter/import/external 的 Config.Route。
func WithExternalPDFRoutes(resolve func(from, filename, to string) ExternalPDFRoute) Option {
	return func(c *Converter) { c.externalPDFRoute = resolve }
}
