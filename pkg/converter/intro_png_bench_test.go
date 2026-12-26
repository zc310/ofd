package converter

import (
	"errors"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type introPNGCounter struct {
	bytes int64
}

func (w *introPNGCounter) Write(p []byte) (int, error) {
	w.bytes += int64(len(p))
	return len(p), nil
}

func (*introPNGCounter) Close() error { return nil }

// 测量完整文档的解析、200 DPI 绘制与 PNG 编码，输出字节不落盘。
func BenchmarkPNGIntro200DPI(b *testing.B) {
	benchmarkPNG200DPI(b, "intro.ofd")
}

func BenchmarkPNGZSBK200DPI(b *testing.B) {
	benchmarkPNG200DPI(b, "zsbk.ofd")
}

func benchmarkPNG200DPI(b *testing.B, name string) {
	b.Helper()
	input := filepath.Join("..", "..", "testdata", "ofdrw", name)
	if _, err := os.Stat(input); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			b.Skipf("缺少样本 %s", input)
		}
		b.Fatal(err)
	}

	for _, mode := range []struct {
		name  string
		level int
	}{{"compact", 0}, {"fast", 1}} {
		b.Run(mode.name, func(b *testing.B) {
			var output introPNGCounter
			options := []Option{
				PNG(), DPI(200), BgColor(color.White), PNGCompressionLevel(mode.level),
				Writer(func(int) (io.WriteCloser, error) { return &output, nil }),
			}
			b.ReportAllocs()
			for b.Loop() {
				output.bytes = 0
				if err := Image(b.Context(), input, options...); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(output.bytes), "output-bytes/op")
		})
	}
}
