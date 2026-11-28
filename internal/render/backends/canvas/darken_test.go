package canvas

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// 对照文档移除注解外观，其余字节沿用真实 fixture，不修改共享页面或原始包。
func invoiceWithoutWatermark(t *testing.T) render.VectorSurface {
	t.Helper()
	data, err := os.ReadFile("../../../../testdata/ofdrw/20240531141733.ofd")
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少样例：%v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	source, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for _, entry := range source.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("读取样例条目失败：%v，%v", readErr, closeErr)
		}
		if entry.Name == "Doc_0/Annots/Page_0/Annotation.xml" {
			data = []byte(`<PageAnnot xmlns="http://www.ofdspec.org/2016"/>`)
		}
		dst, err := writer.Create(entry.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dst.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	doc := render.NewDocument(canvas.White, ofd.Documents[0], 0)
	t.Cleanup(func() { doc.Close(); ofd.Close() })
	page, err := doc.Page(doc.Pages[0])
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestDarkenImagePreservesClipAndFollowingOrdinaryImage(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.NRGBA{R: 231, G: 22, B: 27, A: 255}), image.Point{}, draw.Src)
	scene := canvas.New(40, 20)
	ctx := canvas.NewContext(scene)
	backend := &canvasBackend{ctx: ctx}
	ctx.SetFillColor(color.RGBA{R: 128, G: 128, B: 128, A: 255})
	ctx.DrawPath(0, 0, canvas.Rectangle(40, 20))
	backend.RenderImageDarken(src, canvas.Identity.Translate(5, 5), canvas.Rectangle(5, 10))
	ctx.DrawImage(25, 5, src, canvas.DPMM(1))
	surface := canvasVectorSurface{c: scene}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		for _, sample := range []struct {
			x    int
			want color.RGBA
		}{
			{35, color.RGBA{R: 128, G: 22, B: 27, A: 255}},
			{60, color.RGBA{R: 128, G: 128, B: 128, A: 255}},
			{150, color.RGBA{R: 231, G: 22, B: 27, A: 255}},
		} {
			if got := img.RGBAAt(sample.x, 50); got != sample.want {
				t.Fatalf("位置 %d：得到 %v，预期 %v", sample.x, got, sample.want)
			}
		}
	}
	t.Run("PNG", func(t *testing.T) { check(t, surface.Rasterize(geom.DPMM(5), nil)) })
	t.Run("PDF", func(t *testing.T) {
		assertSurfacePDFPixels(t, surface, check)
	})
}
