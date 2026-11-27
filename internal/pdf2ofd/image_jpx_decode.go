package pdf2ofd

import (
	"bytes"
	"errors"
	"fmt"

	"seehuhn.de/go/jpx"
	"seehuhn.de/go/membudget"
)

// JPX 的工作预算同时覆盖按输入分配的缓冲区与熵解码处理量；独立于 PDF
// 解压流字节预算，避免微小码流绕过像素预检后放大解码器的内部工作。
const jpxDecodeBudget int64 = 1 << 30

func (p *pdfInterpreter) jpxDecodeError(err error) error {
	if errors.Is(err, membudget.ErrExceeded) {
		return p.control.fail(fmt.Errorf("%w: %w", &LimitError{
			Resource: "jpx_decode_budget", Actual: jpxDecodeBudget + 1, Limit: jpxDecodeBudget,
		}, err))
	}
	return err
}

func (p *pdfInterpreter) readJPXHeader(data []byte) (*jpx.Header, error) {
	if err := p.control.check(); err != nil {
		return nil, err
	}
	header, err := jpx.ReadHeader(bytes.NewReader(data), membudget.New(jpxDecodeBudget))
	if cancelled := p.control.check(); cancelled != nil {
		return nil, cancelled
	}
	return header, p.jpxDecodeError(err)
}

func (p *pdfInterpreter) decodeJPXGo(data []byte) (*jpx.Image, error) {
	if err := p.control.check(); err != nil {
		return nil, err
	}
	budget := membudget.New(jpxDecodeBudget)
	decoded, err := jpx.Decode(bytes.NewReader(data), &jpx.Options{Budget: budget})
	if cancelled := p.control.check(); cancelled != nil {
		return nil, cancelled
	}
	if err != nil {
		return nil, p.jpxDecodeError(err)
	}
	// 颜色与透明度在 PDF 层处理；这里只把子采样分量对齐到图像网格，
	// 不应用 JP2 调色板、通道关联或颜色转换。
	decoded, err = jpx.Upsample(decoded, budget)
	if cancelled := p.control.check(); cancelled != nil {
		return nil, cancelled
	}
	return decoded, p.jpxDecodeError(err)
}
