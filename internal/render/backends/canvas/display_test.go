package canvas

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	canvasgio "github.com/zc310/ofd/internal/thirdparty/canvas/renderers/gio"
)

type displayCapture struct {
	*canvas.Canvas

	images []image.Image
	paths  int
	clips  int
}

func (c *displayCapture) RenderImage(img image.Image, _ canvas.Matrix) {
	c.images = append(c.images, img)
}

func (c *displayCapture) RenderPath(_ *canvas.Path, _ canvas.Style, _ canvas.Matrix) {
	c.paths++
}

func (c *displayCapture) RenderText(text *canvas.Text, matrix canvas.Matrix) {
	text.RenderTo(c, matrix, 0)
}

func (c *displayCapture) RenderClippedImage(img image.Image, matrix canvas.Matrix, _ *canvas.Path) {
	c.RenderImage(img, matrix)
	c.clips++
}

func (c *displayCapture) RenderClippedText(text *canvas.Text, matrix canvas.Matrix, _ *canvas.Path) {
	c.RenderText(text, matrix)
	c.clips++
}

func (c *displayCapture) RenderClippedPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix, _ *canvas.Path) {
	c.RenderPath(path, style, matrix)
	c.clips++
}

func (c *displayCapture) PushPathClip(_ *canvas.Path, _ canvas.Matrix) func() {
	c.clips++
	return func() {}
}

func (c *displayCapture) RenderCanvas(scene *canvas.Canvas, matrix canvas.Matrix) {
	scene.RenderViewTo(c, matrix)
}

func (c *displayCapture) RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix) {
	scene.RenderViewTo(c, matrix)
}

// 印章页必须保留正文和矢量章的路径，不能再用整页或局部合成图片替代。
func TestPrepareDisplayPreservesVectorsAndOriginalImages(t *testing.T) {
	for _, bitmap := range []bool{false, true} {
		page := canvas.New(40.1, 30.15)
		page.RenderPath(canvas.Circle(5), canvas.DefaultStyle, canvas.Identity.Translate(12, 15))
		var sourceImage image.Image
		if bitmap {
			img := image.NewNRGBA(image.Rect(0, 0, 10, 10))
			for y := range 10 {
				for x := range 10 {
					img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
				}
			}
			sourceImage = img
			ctx := canvas.NewContext(page)
			backend := &canvasBackend{ctx: ctx}
			backend.DrawImageMultiply(img, 10, 10, 1)
		} else {
			seal := canvas.New(10, 10)
			style := canvas.DefaultStyle
			style.Fill = canvas.Paint{Color: canvas.Red}
			seal.RenderPath(canvas.Circle(5), style, canvas.Identity.Translate(5, 5))
			page.RenderCanvasMultiply(seal, canvas.Identity.Translate(10, 10))
		}
		source := canvasVectorSurface{c: page}
		prepared, ok := source.PrepareDisplay().(canvasVectorSurface)
		if !ok {
			t.Fatal("准备后的表面类型无效")
		}
		capture := &displayCapture{Canvas: canvas.New(page.W, page.H)}
		prepared.RenderTo(capture)
		if capture.paths == 0 || bitmap && capture.clips == 0 {
			t.Fatal("准备后的印章页丢失矢量路径或图片裁剪")
		}
		if bitmap {
			if len(capture.images) != 1 || capture.images[0] != sourceImage {
				t.Fatal("位图印章未复用原始图片")
			}
		} else if len(capture.images) != 0 {
			t.Fatal("矢量印章页被转换成图片")
		}
		if prepared.Weight() < source.Weight() || prepared.PrepareDisplay() != prepared {
			t.Fatal("显示记录未按保留资源计费或重复准备")
		}
	}
}

func TestPrepareDisplayKeepsOrdinaryPagesVector(t *testing.T) {
	source := canvasVectorSurface{c: canvas.New(40, 30)}
	source.c.RenderPath(canvas.Rectangle(10, 10), canvas.DefaultStyle, canvas.Identity)
	if prepared := source.PrepareDisplay(); prepared != source {
		t.Fatal("普通矢量页面被替换")
	}
}

func TestPrepareDisplayKeepsGradientSealVisible(t *testing.T) {
	page := canvas.New(40, 30)
	page.RenderPath(canvas.Rectangle(10, 10), canvas.DefaultStyle, canvas.Identity)
	seal := canvas.New(10, 10)
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{Gradient: (canvas.Grad{
		{Offset: 0, Color: canvas.Red}, {Offset: 1, Color: canvas.Blue},
	}).ToLinear(canvas.Point{}, canvas.Point{X: 10})}
	seal.RenderPath(canvas.Rectangle(10, 10), style, canvas.Identity)
	page.RenderCanvasMultiply(seal, canvas.Identity.Translate(5, 5))
	prepared, ok := (canvasVectorSurface{c: page}).PrepareDisplay().(canvasVectorSurface)
	if !ok {
		t.Fatal("准备后的表面类型无效")
	}
	capture := &displayCapture{Canvas: canvas.New(page.W, page.H)}
	prepared.RenderTo(capture)
	if capture.paths != 2 || len(capture.images) != 0 {
		t.Fatalf("渐变印章被丢弃或转成图片：路径=%d，图片=%d", capture.paths, len(capture.images))
	}
}

func TestPreparedSealFixturesKeepTextVisibleOnGPU(t *testing.T) {
	for _, fixture := range []struct {
		name   string
		region [4]float64
	}{
		{"zsbk.ofd", [4]float64{102, 155, 114, 163}},
		{"999.ofd", [4]float64{90, 8, 120, 16}},
		{"20240531141733.ofd", [4]float64{90, 8, 120, 20}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			ofd, err := parser.NewOFD(filepath.Join("../../../../testdata/ofdrw", fixture.name))
			if errors.Is(err, os.ErrNotExist) {
				t.Skipf("缺少样例：%v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer ofd.Close()
			doc := render.NewDocument(canvas.White, ofd.Documents[0], 0)
			defer doc.Close()
			surface, err := doc.Page(doc.Pages[0])
			if err != nil {
				t.Fatal(err)
			}
			source, ok := surface.(canvasVectorSurface)
			if !ok {
				t.Fatal("页面不是 canvas 表面")
			}
			prepared, ok := source.PrepareDisplay().(canvasVectorSurface)
			if !ok {
				t.Fatal("准备后的表面类型无效")
			}
			capture := &displayCapture{Canvas: canvas.New(surface.Width(), surface.Height())}
			prepared.RenderTo(capture)
			if capture.paths < 20 {
				t.Fatal("真实样例正文未保留矢量轮廓")
			}
			original := &displayCapture{Canvas: canvas.New(surface.Width(), surface.Height())}
			source.RenderTo(original)
			if fixture.name == "999.ofd" && len(capture.images) != len(original.images) {
				t.Fatalf("矢量发票新增显示图片：原图=%d，显示图=%d", len(original.images), len(capture.images))
			}
			const density = 5
			width, height := geom.RasterPixels(surface.Width(), geom.DPMM(density)),
				geom.RasterPixels(surface.Height(), geom.DPMM(density))
			window, err := headless.NewWindow(width, height)
			if err != nil {
				t.Skipf("无可用的无头 GPU 环境：%v", err)
			}
			defer window.Release()
			frame := func(scene canvasVectorSurface) *image.RGBA {
				var ops op.Ops
				transform := op.Affine(f32.NewAffine2D(density, 0, 0, 0, density, 0)).Push(&ops)
				scene.RenderTo(canvasgio.New(layout.Context{Ops: &ops}, scene.Width(), scene.Height()))
				transform.Pop()
				if err := window.Frame(&ops); err != nil {
					t.Fatal(err)
				}
				img := image.NewRGBA(image.Rect(0, 0, width, height))
				if err := window.Screenshot(img); err != nil {
					t.Fatal(err)
				}
				return img
			}
			withoutSeal, err := render.NewVectorSurface(surface.Width(), surface.Height(), func(ctx render.DrawContext) {
				ctx.SetFillColor(canvas.White)
				ctx.DrawPath(0, 0, geom.Rectangle(surface.Width(), surface.Height()))
				doc.PageContent(ctx, doc.Pages[0], false)
			})
			if err != nil {
				t.Fatal(err)
			}
			if fixture.name == "20240531141733.ofd" {
				withoutSeal = invoiceWithoutWatermark(t)
			}
			plain, ok := withoutSeal.(canvasVectorSurface)
			if !ok {
				t.Fatal("无章页面不是 canvas 表面")
			}
			before, after := frame(plain), frame(prepared)
			preserved, red := 0, 0
			for y := int(fixture.region[1] * density); y < int(fixture.region[3]*density); y++ {
				for x := int(fixture.region[0] * density); x < int(fixture.region[2]*density); x++ {
					old, got := before.RGBAAt(x, y), after.RGBAAt(x, y)
					if old.R < 220 && old.G < 150 && old.B < 100 {
						if int(got.R) > int(old.R)+12 {
							t.Fatalf("印章遮住底字 (%d,%d)：%v → %v", x, y, old, got)
						}
						preserved++
					}
					if got.R > 180 && got.G < 80 && got.B < 80 {
						red++
					}
				}
			}
			if preserved < 20 || red < 20 {
				t.Fatalf("回归区域未覆盖底字和红章：底字=%d，红章=%d", preserved, red)
			}
		})
	}
}
