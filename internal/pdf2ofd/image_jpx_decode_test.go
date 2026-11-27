package pdf2ofd

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"seehuhn.de/go/membudget"
)

func TestPDFJPXGoRejectsOversizedPlanesWithRecognizableBudgetError(t *testing.T) {
	data := lowrateJPXBytes(t, lowrateJPXFixtures[0].encoded)
	data = bytes.Clone(data[bytes.Index(data, []byte("jp2c"))+4:])
	// 声明单块 2^20×2^20 图像；解码器应在分配采样平面前拒绝 4 TiB 请求。
	for _, offset := range []int{8, 12, 24, 28} {
		binary.BigEndian.PutUint32(data[offset:], 1<<20)
	}
	options, err := (Options{}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	p := pdfInterpreter{control: &conversionControl{ctx: t.Context(), options: options}}
	_, err = p.decodeJPXGo(data)
	var limit *LimitError
	if !errors.Is(err, ErrLimitExceeded) || !errors.Is(err, membudget.ErrExceeded) ||
		!errors.As(err, &limit) || limit.Resource != "jpx_decode_budget" {
		t.Fatalf("JPX 工作预算错误不可识别: %v", err)
	}
	if !errors.Is(p.control.check(), err) {
		t.Fatalf("转换未保留 JPX 预算错误: %v", p.control.check())
	}
}

//nolint:errorlint // 转换约定要求取消错误原样返回，此处必须检测包装。
func TestPDFJPXGoReturnsCancellationBeforeReadingInput(t *testing.T) {
	for _, deadline := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		want := context.Canceled
		if deadline {
			cancel()
			ctx, cancel = context.WithDeadline(t.Context(), time.Unix(1, 0))
			want = context.DeadlineExceeded
		} else {
			cancel()
		}
		p := pdfInterpreter{control: &conversionControl{ctx: ctx}}
		if _, err := p.readJPXHeader(nil); err != want {
			t.Fatalf("JPX 读头取消错误=%v，需要 %v", err, want)
		}
		if _, err := p.decodeJPXGo(nil); err != want {
			t.Fatalf("JPX 解码取消错误=%v，需要 %v", err, want)
		}
		cancel()
	}
}
