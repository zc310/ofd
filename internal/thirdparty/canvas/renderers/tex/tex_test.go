package tex

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

type failingOutput struct {
	calls int
	short bool
}

func (w *failingOutput) Write(data []byte) (int, error) {
	w.calls++
	if w.calls == 1 {
		return len(data), nil
	}
	if w.short {
		return len(data) - 1, nil
	}
	return 0, io.ErrClosedPipe
}

func TestTeXPreservesFirstFailureAndClosesOnce(t *testing.T) {
	for _, short := range []bool{false, true} {
		output := &failingOutput{short: short}
		writer := New(output, 20, 10)
		writer.RenderPath(canvas.Rectangle(3, 3), canvas.DefaultStyle, canvas.Identity)
		want := io.ErrClosedPipe
		if short {
			want = io.ErrShortWrite
		}
		if !errors.Is(writer.Err(), want) || !errors.Is(writer.Close(), want) ||
			!errors.Is(writer.Close(), want) || output.calls != 2 {
			t.Fatalf("short=%v: err=%v calls=%d", short, writer.Err(), output.calls)
		}
	}
	var output bytes.Buffer
	writer := New(&output, 20, 10)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	size := output.Len()
	writer.RenderPath(canvas.Rectangle(3, 3), canvas.DefaultStyle, canvas.Identity)
	if writer.Close() != nil || output.Len() != size || strings.Count(output.String(), "\\end{pgfpicture}") != 1 {
		t.Fatal("TeX 关闭后重复写入")
	}
}

func TestTeXUnsupportedStrokePreservesSharedPath(t *testing.T) {
	path := canvas.Rectangle(3, 3)
	before := path.ToSVG()
	var output bytes.Buffer
	writer := New(&output, 20, 10)
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{}
	style.Stroke = canvas.Paint{Color: canvas.Red}
	style.StrokeWidth = 1
	style.StrokeJoiner = canvas.ArcsJoin
	writer.RenderPath(path, style, canvas.Identity.Scale(2, 1))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if path.ToSVG() != before || !strings.Contains(output.String(), "\\pgfusepath{fill}") {
		t.Fatal("TeX 未将不支持的描边转换为轮廓，或修改了共享路径")
	}
}
