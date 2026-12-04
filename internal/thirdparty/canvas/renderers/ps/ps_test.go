package ps

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

func TestPSPreservesSharedPathAndResetsPageState(t *testing.T) {
	var output bytes.Buffer
	r := New(&output, 25.4, 50.8, nil)
	path := canvas.Rectangle(5, 5)
	before := path.ToSVG()
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{Color: canvas.Red}
	r.RenderPath(path, style, canvas.Identity.Translate(2, 3))
	if err := r.NewPage(50.8, 25.4); err != nil {
		t.Fatal(err)
	}
	r.RenderPath(path, style, canvas.Identity)
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	size := output.Len()
	if err := r.Close(); err != nil || output.Len() != size {
		t.Fatal("重复关闭再次输出内容")
	}
	if r.NewPage(1, 1) == nil {
		t.Fatal("关闭后仍可分页")
	}
	if path.ToSVG() != before || strings.Count(output.String(), "1 0 0 setrgbcolor") != 2 {
		t.Fatal("修改了共享路径或跨页颜色缓存未重置")
	}
	if !strings.Contains(output.String(), "/PageSize [72 144]") || !strings.Contains(output.String(), "%%BoundingBox: 0 0 144 144\n") {
		t.Fatal("纸张尺寸未按毫米换算为 point")
	}
}

type failPSWriter struct {
	err error
}

func (w failPSWriter) Write([]byte) (int, error) { return 0, w.err }

func TestPSReportsOutputErrorsAndShortWrites(t *testing.T) {
	want := errors.New("写出失败")
	for _, err := range []error{want, nil} {
		r := New(failPSWriter{err: err}, 10, 10, nil)
		expected := err
		if expected == nil {
			expected = io.ErrShortWrite
		}
		if !errors.Is(r.Err(), expected) || !errors.Is(r.Close(), expected) || !errors.Is(r.Close(), expected) {
			t.Fatal("PS 丢失写入错误")
		}
	}
}
