package drawing

import (
	"errors"
	"io"

	"github.com/zc310/ofd/internal/render/geom"
)

// TeXOptions 控制 PGF/LaTeX 输出，Resolution 用于复杂页面合成。
type TeXOptions struct {
	Resolution geom.Resolution
}

// TeXDocument 写入可由 pdfLaTeX 或 LuaLaTeX 编译的单个多页文档。
type TeXDocument interface { //nolint:iface // 各格式保留独立工厂契约，允许后续扩展格式特有选项。
	AddPage(page VectorSurface) error
	// Close 幂等，保留首次关闭错误；关闭后不再接受页面。
	Close() error
}

var (
	newTeXDocument   func(io.Writer, TeXOptions) (TeXDocument, error)
	errNoTeXDocument = errors.New("未注册 TeX 文档写入器")
)

// RegisterTeXDocumentFactory 替换 TeX 工厂并返回旧值；nil 清除注册。
func RegisterTeXDocumentFactory(fn func(io.Writer, TeXOptions) (TeXDocument, error)) func(io.Writer, TeXOptions) (TeXDocument, error) {
	factoryMu.Lock()
	defer factoryMu.Unlock()
	previous := newTeXDocument
	newTeXDocument = fn
	return previous
}

// NewTeXDocument 创建 TeX 写入器，未注册时返回错误。
func NewTeXDocument(w io.Writer, options TeXOptions) (TeXDocument, error) {
	factoryMu.RLock()
	fn := newTeXDocument
	factoryMu.RUnlock()
	if fn == nil {
		return nil, errNoTeXDocument
	}
	return fn(w, options)
}
