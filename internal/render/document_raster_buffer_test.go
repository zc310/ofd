package render

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/geom"
)

func TestRasterPageBufferReuseKeepsPixelsAcrossSizes(t *testing.T) {
	const input = "../../testdata/ofdrw/intro.ofd"
	ofd, err := parser.NewOFD(input)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少样例 %s", input)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(color.White, ofd.Documents[0], geom.DPI(150))
	defer doc.Close()
	dst := &image.RGBA{}
	for _, dpi := range []float64{150, 96, 300, 150} {
		for _, page := range []*parser.Page{doc.Pages[len(doc.Pages)-1], doc.Pages[0]} {
			want, err := doc.RasterizePage(page, BackendCanvas, geom.DPI(dpi), nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := doc.RasterizePage(page, BackendCanvas, geom.DPI(dpi), dst)
			if err != nil || got != dst || got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("DPI=%g，复用缓冲留下前一页像素或改变输出：%v", dpi, err)
			}
		}
	}
	doc.Close()
	if _, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(150), dst); err == nil {
		t.Fatal("关闭后仍接受绘制")
	}
}
