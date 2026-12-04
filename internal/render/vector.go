package render

import (
	"io"

	"github.com/zc310/ofd/internal/render/drawing"
)

// 矢量输出契约定义在 drawing 包，render 通过别名保持既有调用点可用。
type (
	VectorSurface = drawing.VectorSurface
	PDFOptions    = drawing.PDFOptions
	PDFDocument   = drawing.PDFDocument
	PSOptions     = drawing.PSOptions
	PSDocument    = drawing.PSDocument
	TeXOptions    = drawing.TeXOptions
	TeXDocument   = drawing.TeXDocument
	PageLink      = drawing.PageLink
	PageOutline   = drawing.PageOutline
	LinkTarget    = drawing.LinkTarget
	DestType      = drawing.DestType
)

// 目的地类型别名，供大纲与跳转目标使用。
const (
	DestFit = drawing.DestFit
	DestXYZ = drawing.DestXYZ
)

// NewPDFDocument 创建 PDF 文档；未注册写入器时返回错误。
func NewPDFDocument(w io.Writer, options PDFOptions) (PDFDocument, error) {
	return drawing.NewPDFDocument(w, options)
}

// NewPSDocument 创建多页 PostScript 文档写入器。
func NewPSDocument(w io.Writer, options PSOptions) (PSDocument, error) {
	return drawing.NewPSDocument(w, options)
}

// NewTeXDocument 创建单个多页 PGF/LaTeX 文档写入器。
func NewTeXDocument(w io.Writer, options TeXOptions) (TeXDocument, error) {
	return drawing.NewTeXDocument(w, options)
}

// NewVectorSurface 创建一张宽高（毫米）给定的矢量表面，并在创建时回调一次绘制。
//
// 与 Document.Page 的区别是尺寸自定：拼版（N-up）需要的是一张比源页大的纸，
// 再把若干源页按变换画进去。draw 为空时只得到一张空白纸。
func NewVectorSurface(width, height float64, draw func(DrawContext)) (VectorSurface, error) {
	return drawing.NewVectorSurface(width, height, draw)
}
