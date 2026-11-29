package converter

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"io"
	"os"
	"strings"
	"testing"

	webpcodec "github.com/zc310/ofd/internal/media/webp"
	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/webp"
)

func TestWebPMultiplePagesWithBothRasterPaths(t *testing.T) {
	input := conversionOutputFixture(t, 2)
	for _, backend := range []string{"", "canvas"} {
		t.Run("backend="+backend, func(t *testing.T) {
			var pages []*bytes.Buffer
			err := Image(t.Context(), input, WEBP(), DPI(48), RasterBackend(backend),
				Writer(func(page int) (io.WriteCloser, error) {
					if page != len(pages)+1 {
						t.Fatalf("页码 = %d", page)
					}
					buf := new(bytes.Buffer)
					pages = append(pages, buf)
					return testWriteCloser{Writer: buf}, nil
				}))
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) != 2 {
				t.Fatalf("输出 %d 页，期望 2 页", len(pages))
			}
			for i, page := range pages {
				if _, err := webp.Decode(bytes.NewReader(page.Bytes())); err != nil {
					t.Fatalf("第 %d 页 WebP 无法解码: %v", i+1, err)
				}
			}
		})
	}
}

func BenchmarkWebPPageEncoding(b *testing.B) {
	if _, err := os.Stat(formatFixture); errors.Is(err, os.ErrNotExist) {
		b.Skipf("缺少测试文档: %s", formatFixture)
	} else if err != nil {
		b.Fatal(err)
	}
	var page image.Image
	if err := Image(b.Context(), formatFixture, Page(1), DPI(150), BgColor(color.White),
		ImageWriter(func(_ int, img image.Image) error {
			page = img
			return nil
		})); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := webpcodec.Encode(io.Discard, page); err != nil {
			b.Fatal(err)
		}
	}
}

func TestWebPOversizePageFailsBeforeRasterization(t *testing.T) {
	input, err := creator.Marshal(creator.Document{
		ID: "large-webp", PageSize: creator.PageSize{Width: 400, Height: 20},
		Pages: []creator.Page{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range []string{"", "canvas"} {
		created := false
		err := Image(t.Context(), input, WEBP(), DPI(1200), RasterBackend(backend),
			Writer(func(int) (io.WriteCloser, error) {
				created = true
				return testWriteCloser{Writer: io.Discard}, nil
			}))
		if err == nil || !strings.Contains(err.Error(), "16383") || created {
			t.Fatalf("backend=%q err=%v created=%v", backend, err, created)
		}
	}
	if err := HTML(t.Context(), input, io.Discard, HTMLWEBP(), DPI(1200)); err == nil || !strings.Contains(err.Error(), "16383") {
		t.Fatalf("HTML 超大页面错误 = %v", err)
	}
}
