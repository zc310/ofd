package canvas

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/spec"
)

func TestSVGImageDarkenKeepsNativeVectorsAcrossOutputs(t *testing.T) {
	data, err := creator.Marshal(creator.Document{
		ID: "svg-darken",
		Media: []creator.Media{{ID: 1, Type: "Image", Format: "SVG",
			Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="red"/></svg>`)}},
		Pages: []creator.Page{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := render.NewDocument(color.White, ofd.Documents[0], 0)
	defer doc.Close()
	surface, err := render.NewVectorSurface(40, 20, func(ctx render.DrawContext) {
		ctx.SetFillColor(color.RGBA{G: 255, A: 255})
		ctx.DrawPath(0, 0, geom.Rectangle(40, 20))
		object := spec.ImageObject{CtImage: spec.CtImage{ //nolint:modernize // 沿用模型测试的显式嵌入写法。
			CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{X: 5, Y: 5, Width: 10, Height: 10}}, //nolint:modernize // 沿用模型测试的显式嵌入写法。
			ResourceID:    1, BlendMode: "Darken",
		}}
		doc.Image(ctx, object, nil, spec.StBox{Width: 40, Height: 20})
		object.BlendMode = ""
		object.Boundary.X = 25
		doc.Image(ctx, object, nil, spec.StBox{Width: 40, Height: 20})
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		for _, sample := range []struct {
			x    int
			want color.RGBA
		}{
			{15, color.RGBA{G: 255, A: 255}},
			{50, color.RGBA{A: 255}},
			{150, color.RGBA{R: 255, A: 255}},
		} {
			if got := img.RGBAAt(sample.x, 50); got != sample.want {
				t.Fatalf("SVG 变暗影响范围或后续普通图元异常：x=%d，得到=%v，预期=%v", sample.x, got, sample.want)
			}
		}
	}
	t.Run("PNG", func(t *testing.T) { check(t, surface.Rasterize(geom.DPMM(5), nil)) })
	t.Run("PDF", func(t *testing.T) { assertSurfacePDFPixels(t, surface, check) })
	t.Run("SVG", func(t *testing.T) {
		var output bytes.Buffer
		if err := surface.Write(&output, "svg"); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(output.Bytes(), []byte("mix-blend-mode:darken")) ||
			!bytes.Contains(output.Bytes(), []byte("<path")) || bytes.Contains(output.Bytes(), []byte("<image")) {
			t.Fatal("SVG 图片丢失变暗模式或被栅格化")
		}
	})
}
