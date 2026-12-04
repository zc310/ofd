package drawing

import (
	"errors"
	"io"

	"github.com/zc310/ofd/internal/render/geom"
)

// PSOptions 控制 PostScript 输出；Resolution 仅影响复杂页面的整页合成。
type PSOptions struct {
	Resolution geom.Resolution
	Creator    string
}

// PSDocument 按页写入 PostScript；页面尺寸保留毫米语义，文字输出为轮廓。
type PSDocument interface {
	AddPage(page VectorSurface) error
	// Close 幂等，保留首次关闭错误；关闭后不再接受页面。
	Close() error
}

var newPSDocument func(io.Writer, PSOptions) (PSDocument, error)

var errNoPSDocument = errors.New("未注册 PS 文档写入器（请空白导入 internal/render/backends/canvas 或注册自定义工厂）")

// RegisterPSDocumentFactory 替换 PS 文档工厂并返回旧值；nil 清除注册。
func RegisterPSDocumentFactory(fn func(io.Writer, PSOptions) (PSDocument, error)) func(io.Writer, PSOptions) (PSDocument, error) {
	factoryMu.Lock()
	defer factoryMu.Unlock()
	previous := newPSDocument
	newPSDocument = fn
	return previous
}

// NewPSDocument 创建 PS 写入器，未注册时返回错误。
func NewPSDocument(w io.Writer, options PSOptions) (PSDocument, error) {
	factoryMu.RLock()
	fn := newPSDocument
	factoryMu.RUnlock()
	if fn == nil {
		return nil, errNoPSDocument
	}
	return fn(w, options)
}
