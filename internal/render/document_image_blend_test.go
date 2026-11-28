package render

import (
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/spec"
)

type blendModeCapture struct {
	DrawContext

	darken int
	normal int
}

type vectorBlendCapture struct {
	*blendModeCapture

	depth, calls int
}

func (c *vectorBlendCapture) WithDarken(draw func()) {
	c.calls++
	c.depth++
	defer func() { c.depth-- }()
	draw()
}

func (c *blendModeCapture) RenderImageDarken(image.Image, geom.Matrix, *geom.Path) {
	c.darken++
}

func (c *blendModeCapture) RenderImage(image.Image, geom.Matrix) {
	c.normal++
}

func TestImageBlendModeAcceptsCaseAndWhitespace(t *testing.T) {
	data, err := creator.Marshal(creator.Document{ID: "blend-mode", Media: []creator.Media{{
		ID: 1, Type: "Image", Format: "PNG", Data: solidPNG(t, 2, 2, color.NRGBA{R: 255, A: 255}),
	}}, Pages: []creator.Page{{}}})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(nil, ofd.Documents[0], 0)
	defer doc.Close()
	for _, tc := range []struct {
		mode   string
		darken int
	}{
		{"Darken", 1}, {"  dArKeN \t", 1}, {"Multiply", 0}, {"", 0},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			clipTestSurface(t, func(ctx DrawContext) {
				capture := &blendModeCapture{DrawContext: ctx}
				doc.Image(capture, spec.ImageObject{CtImage: spec.CtImage{ //nolint:modernize // 兼容项目 Go 版本。
					CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{Width: 10, Height: 10}}, //nolint:modernize // 兼容项目 Go 版本。
					ResourceID:    1, BlendMode: tc.mode,
				}}, nil, spec.StBox{Width: 20, Height: 20})
				if capture.darken != tc.darken || capture.normal != 1-tc.darken {
					t.Fatalf("模式 %q: darken=%d normal=%d", tc.mode, capture.darken, capture.normal)
				}
			})
		})
	}
}

func TestSVGImageDarkenWrapsVectorEmbeddingOrUsesImageFallback(t *testing.T) {
	var active *vectorBlendCapture
	vectors, rasters := 0, 0
	setSVGSceneFactory(t, func([]byte) (SVGScene, error) {
		return &checkedSVGScene{
			fakeSVGScene: fakeSVGScene{w: 10, h: 10}, //nolint:modernize // 沿用测试场景的显式嵌入写法。
			vector: func() {
				vectors++
				if active == nil || active.depth != 1 {
					t.Error("SVG 矢量嵌入没有处于变暗范围内")
				}
			},
			raster: func(geom.Resolution) image.Image {
				rasters++
				return image.NewNRGBA(image.Rect(0, 0, 10, 10))
			},
		}, nil
	})
	data, err := creator.Marshal(creator.Document{
		ID: "svg-blend",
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
	doc := NewDocument(nil, ofd.Documents[0], 0)
	defer doc.Close()
	object := spec.ImageObject{CtImage: spec.CtImage{ //nolint:modernize // 沿用模型测试的显式嵌入写法。
		CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{Width: 10, Height: 10}}, //nolint:modernize // 沿用模型测试的显式嵌入写法。
		ResourceID:    1, BlendMode: " dArKeN ",
	}}
	clipTestSurface(t, func(ctx DrawContext) {
		base := &blendModeCapture{DrawContext: ctx}
		active = &vectorBlendCapture{blendModeCapture: base}
		doc.Image(active, object, nil, spec.StBox{Width: 20, Height: 20})
		if vectors != 1 || rasters != 0 || active.calls != 1 || active.depth != 0 || base.darken != 0 {
			t.Fatalf("矢量变暗路径异常：vectors=%d rasters=%d calls=%d depth=%d images=%d",
				vectors, rasters, active.calls, active.depth, base.darken)
		}
		active = nil
		doc.Image(base, object, nil, spec.StBox{Width: 20, Height: 20})
		if vectors != 1 || rasters != 1 || base.darken != 1 || base.normal != 0 {
			t.Fatalf("仅支持图片混合的后端丢失变暗：vectors=%d rasters=%d darken=%d normal=%d",
				vectors, rasters, base.darken, base.normal)
		}
	})
}
