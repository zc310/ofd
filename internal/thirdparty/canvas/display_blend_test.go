package canvas_test

import (
	"fmt"
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/rasterizer"
)

// 以同一 CPU 扫描器对照显示记录，排除 GPU 色彩空间和抗锯齿差异。
type displayClipRaster struct {
	*rasterizer.Rasterizer

	active *canvas.Path
}

func (r *displayClipRaster) RenderImage(img image.Image, matrix canvas.Matrix) {
	if r.active != nil {
		img = canvas.ClipImage(img, r.active.Copy().Transform(matrix.Inv()))
	}
	r.Rasterizer.RenderImage(img, matrix)
}

func (r *displayClipRaster) PushPathClip(path *canvas.Path, matrix canvas.Matrix) func() {
	old := r.active
	path = path.Copy().Transform(matrix)
	if old != nil {
		path = path.And(old)
	}
	r.active = path
	return func() { r.active = old }
}

func (r *displayClipRaster) RenderPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix) {
	path = path.Copy()
	if r.active != nil {
		path = path.And(r.active.Copy().Transform(matrix.Inv()))
	}
	r.Rasterizer.RenderPath(path, style, matrix)
}

func displayRect(scene *canvas.Canvas, path *canvas.Path, ink color.RGBA) {
	style := canvas.DefaultStyle
	style.Fill.Color = ink
	scene.RenderPath(path, style, canvas.Identity)
}

func TestNestedMultiplyPreparationPreservesComplementClips(t *testing.T) {
	inner := canvas.New(20, 20)
	displayRect(inner, canvas.Rectangle(20, 20), color.RGBA{R: 128, A: 128})
	ink := canvas.New(20, 20)
	displayRect(ink, canvas.Rectangle(5, 10).Translate(5, 5), color.RGBA{B: 128, A: 128})
	inner.RenderCanvasMultiply(ink, canvas.Identity)
	page := canvas.New(20, 20)
	page.RenderCanvasMultiply(inner, canvas.Identity)
	expected := rasterizer.Draw(page, canvas.DPMM(4), canvas.DefaultColorSpace)
	actual := &displayClipRaster{Rasterizer: rasterizer.New(20, 20, canvas.DPMM(4), canvas.DefaultColorSpace)}
	page.PrepareVectorDisplay().RenderViewTo(actual, canvas.Identity)
	for _, point := range [][2]int{{8, 40}, {28, 40}, {60, 40}} {
		assertDisplayPixel(t, actual, expected, point[0], point[1])
	}
}

func TestNestedDarkenOverridesMultiplyAndRestoresOuterState(t *testing.T) {
	for _, bitmap := range []bool{false, true} {
		t.Run(fmt.Sprintf("图片=%v", bitmap), func(t *testing.T) {
			page := canvas.New(20, 20)
			displayRect(page, canvas.Rectangle(20, 20), color.RGBA{R: 200, G: 200, B: 200, A: 255})
			outer := canvas.New(20, 20)
			displayRect(outer, canvas.Rectangle(20, 20), color.RGBA{R: 100, G: 100, B: 100, A: 128})
			if bitmap {
				img := image.NewRGBA(image.Rect(0, 0, 10, 20))
				for y := range 20 {
					for x := range 10 {
						img.SetRGBA(x, y, color.RGBA{R: 150, G: 150, B: 150, A: 255})
					}
				}
				outer.RenderImage(&cimage.DarkenImage{Image: img}, canvas.Identity)
			} else {
				inner := canvas.New(20, 20)
				displayRect(inner, canvas.Rectangle(10, 20), color.RGBA{R: 150, G: 150, B: 150, A: 255})
				outer.RenderCanvasDarken(inner, canvas.Identity)
			}
			displayRect(outer, canvas.Rectangle(5, 20).Translate(15, 0), color.RGBA{R: 128, G: 128, B: 128, A: 255})
			page.RenderCanvasMultiply(outer, canvas.Identity)
			expected := rasterizer.Draw(page, canvas.DPMM(4), canvas.DefaultColorSpace)
			if got := expected.RGBAAt(20, 40); got.R != 150 {
				t.Fatalf("CPU 内层变暗没有覆盖外层叠底状态：%v", got)
			}
			if got := expected.RGBAAt(68, 40); got.R > 100 {
				t.Fatalf("CPU 内层变暗结束后没有恢复叠底：%v", got)
			}
			actual := &displayClipRaster{Rasterizer: rasterizer.New(20, 20, canvas.DPMM(4), canvas.DefaultColorSpace)}
			page.PrepareVectorDisplay().RenderViewTo(actual, canvas.Identity)
			for _, x := range []int{20, 48, 68} {
				assertDisplayPixel(t, actual, expected, x, 40)
			}
		})
	}
}

func assertDisplayPixel(t *testing.T, actual, expected image.Image, x, y int) {
	t.Helper()
	got, _ := color.RGBAModel.Convert(actual.At(x, y)).(color.RGBA)
	want, _ := color.RGBAModel.Convert(expected.At(x, y)).(color.RGBA)
	for _, pair := range [][2]uint8{{got.R, want.R}, {got.G, want.G}, {got.B, want.B}, {got.A, want.A}} {
		if delta := int(pair[0]) - int(pair[1]); delta < -1 || delta > 1 {
			t.Fatalf("显示记录颜色或裁剪异常：位置=(%d,%d)，得到=%v，预期=%v", x, y, got, want)
		}
	}
}

func TestDarkenPreparationCompositesTranslucentBackdropBeforeTakingMinimum(t *testing.T) {
	for _, background := range []string{"纯色", "半透明底色", "渐变", "图片", "图案"} {
		for _, bitmap := range []bool{false, true} {
			for _, alpha := range []uint8{128, 255} {
				t.Run(fmt.Sprintf("%s/图片墨迹=%v/透明度=%d", background, bitmap, alpha), func(t *testing.T) {
					page := canvas.New(20, 20)
					base := color.RGBA{R: 200, G: 200, B: 200, A: 255}
					if background == "半透明底色" {
						base = color.RGBA{R: 100, G: 100, B: 100, A: 128}
					}
					displayRect(page, canvas.Rectangle(20, 20), base)
					style := canvas.DefaultStyle
					switch background {
					case "渐变":
						style.Fill = canvas.Paint{Gradient: canvas.Grad{
							{Offset: 0, Color: canvas.White}, {Offset: 1, Color: canvas.Black},
						}.ToLinear(canvas.Point{}, canvas.Point{X: 20})}
						page.RenderPath(canvas.Rectangle(20, 20), style, canvas.Identity.Translate(2, 0).Scale(.8, 1))
					case "图片":
						img := image.NewNRGBA(image.Rect(0, 0, 20, 20))
						for y := range 20 {
							for x := range 20 {
								img.SetNRGBA(x, y, color.NRGBA{R: uint8(100 + 4*x), G: uint8(50 + 5*y), B: uint8(200 - x), A: 128})
							}
						}
						page.RenderImage(img, canvas.Identity.Translate(1, 0))
					case "图案":
						style.Fill = canvas.Paint{Pattern: canvas.NewLineHatch(canvas.Red, 0, 5, 2)}
						page.RenderPath(canvas.Rectangle(20, 20), style, canvas.Identity)
					}
					displayRect(page, canvas.Rectangle(20, 20), color.RGBA{A: 128})
					ink := color.RGBA{R: uint8(uint32(150) * uint32(alpha) / 255), G: uint8(uint32(150) * uint32(alpha) / 255),
						B: uint8(uint32(150) * uint32(alpha) / 255), A: alpha}
					clip := canvas.Rectangle(10, 20)
					if bitmap {
						img := image.NewRGBA(image.Rect(0, 0, 20, 20))
						for y := range 20 {
							for x := range 20 {
								img.SetRGBA(x, y, ink)
							}
						}
						page.RenderClippedImage(&cimage.DarkenImage{Image: img}, canvas.Identity, clip)
					} else {
						scene := canvas.New(20, 20)
						style.Fill = canvas.Paint{Color: ink}
						scene.RenderClippedPath(canvas.Rectangle(20, 20), style, canvas.Identity, clip)
						page.RenderCanvasDarken(scene, canvas.Identity)
					}
					expected := rasterizer.Draw(page, canvas.DPMM(4), canvas.DefaultColorSpace)
					actual := &displayClipRaster{Rasterizer: rasterizer.New(20, 20, canvas.DPMM(4), canvas.DefaultColorSpace)}
					page.PrepareVectorDisplay().RenderViewTo(actual, canvas.Identity)
					for _, point := range [][2]int{{10, 30}, {30, 50}, {50, 30}, {70, 50}} {
						assertDisplayPixel(t, actual, expected, point[0], point[1])
					}
				})
			}
		}
	}
}
