package canvas

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func texScenes(t *testing.T, scenes ...*canvas.Canvas) []byte {
	t.Helper()
	var output bytes.Buffer
	doc, err := newCanvasTeXDocument(&output, drawing.TeXOptions{Resolution: geom.DPMM(10)})
	if err != nil {
		t.Fatal(err)
	}
	for _, scene := range scenes {
		if err := doc.AddPage(canvasVectorSurface{c: scene}); err != nil {
			t.Fatal(err)
		}
	}
	if err := doc.Close(); err != nil {
		t.Fatal(err)
	}
	size := output.Len()
	if doc.Close() != nil || output.Len() != size || doc.AddPage(canvasVectorSurface{c: scenes[0]}) == nil {
		t.Fatal("TeX 关闭后未保持幂等或仍接受页面")
	}
	return output.Bytes()
}

func rasterizeTeX(t *testing.T, data []byte) []*image.RGBA {
	t.Helper()
	tool, err := exec.LookPath("pdflatex")
	if err != nil {
		t.Skip("缺少 pdfLaTeX，跳过 TeX 编译及栅格验证")
	}
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("缺少 pdftoppm，跳过 TeX 栅格验证")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pages.tex"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), tool, "-no-shell-escape", "-interaction=nonstopmode", "-halt-on-error", "pages.tex")
	cmd.Dir = dir
	if diagnostic, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("TeX 编译失败：%v\n%s", err, diagnostic)
	}
	pdf, err := os.ReadFile(filepath.Join(dir, "pages.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	pages, err := testutil.RasterizePDFPages(t.Context(), pdftoppm, pdf, 254)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

func TestTeXMultiplePageSizesAndGraphicsState(t *testing.T) {
	scenes := make([]*canvas.Canvas, 0, 2)
	for _, size := range []image.Point{{20, 10}, {10, 20}} {
		scene := canvas.New(float64(size.X), float64(size.Y))
		style := canvas.DefaultStyle
		style.Fill = canvas.Paint{Color: canvas.Red}
		scene.RenderPath(canvas.Rectangle(5, 5), style, canvas.Identity.Translate(2, 2))
		scenes = append(scenes, scene)
	}
	pages := rasterizeTeX(t, texScenes(t, scenes...))
	if len(pages) != 2 {
		t.Fatalf("TeX 页数 = %d，期望 2", len(pages))
	}
	for i, want := range []image.Point{{200, 100}, {100, 200}} {
		// PDF 尺寸以有限精度的 point 写入，pdftoppm 向上取整时可能多一个像素。
		delta := pages[i].Bounds().Size().Sub(want)
		if delta.X < 0 || delta.X > 1 || delta.Y < 0 || delta.Y > 1 {
			t.Fatalf("TeX 第%d页尺寸 = %v，期望约 %v", i+1, pages[i].Bounds().Size(), want)
		}
	}
	for _, page := range pages {
		if got := color.NRGBAModel.Convert(page.At(30, page.Bounds().Dy()-30)); got != color.NRGBAModel.Convert(canvas.Red) {
			t.Fatalf("TeX 跨页颜色或变换泄漏：%v", got)
		}
	}
}

func TestTeXNativeClipsImagesAndFillRules(t *testing.T) {
	scene := canvas.New(25.4, 12.7)
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{Color: canvas.Red}
	path, clip := canvas.Rectangle(20, 10), canvas.Rectangle(5, 10)
	before := path.ToSVG()
	scene.RenderPath(canvas.Rectangle(25.4, 12.7), style, canvas.Identity)
	style.Fill = canvas.Paint{Color: canvas.Blue}
	scene.RenderClippedPath(path, style, canvas.Identity, clip)
	style.Fill = canvas.Paint{Color: canvas.Red}
	scene.RenderPath(canvas.Rectangle(2, 2), style, canvas.Identity.Translate(1, 1))
	img := image.NewRGBA(image.Rect(3, 4, 7, 8))
	for y := 4; y < 8; y++ {
		for x := 3; x < 7; x++ {
			if y < 6 {
				img.Set(x, y, canvas.Green)
			} else {
				img.Set(x, y, canvas.Blue)
			}
		}
	}
	scene.RenderClippedImage(img, canvas.Identity.Translate(10, 2), canvas.Rectangle(2, 4))
	style.Fill = canvas.Paint{Color: canvas.Blue}
	style.FillRule = canvas.EvenOdd
	scene.RenderPath(canvas.Rectangle(6, 6).Append(canvas.Rectangle(2, 2).Translate(2, 2)),
		style, canvas.Identity.Translate(17, 2))
	data := texScenes(t, scene)
	if path.ToSVG() != before || !bytes.Contains(data, []byte("\\pgfusepath{clip}")) {
		t.Fatal("TeX 裁剪修改了原路径或未保留裁剪")
	}
	pages := rasterizeTeX(t, data)
	if len(pages) != 1 || pages[0].Bounds().Size() != (image.Point{X: 254, Y: 127}) {
		t.Fatal("TeX 纸张尺寸错误")
	}
	for _, sample := range []struct {
		x, y int
		want color.Color
	}{{15, 112, canvas.Red}, {40, 100, canvas.Blue}, {80, 100, canvas.Red},
		{110, 72, canvas.Green}, {110, 102, canvas.Blue}, {130, 97, canvas.Red},
		{180, 97, canvas.Blue}, {200, 77, canvas.Red}} {
		got := color.NRGBAModel.Convert(pages[0].At(sample.x, sample.y))
		want := color.NRGBAModel.Convert(sample.want)
		if got != want {
			t.Fatalf("TeX 像素(%d,%d) = %v，期望 %v", sample.x, sample.y, got, want)
		}
	}
}

func TestTeXComplexPagesCompositeAgainstActualBackdrop(t *testing.T) {
	for _, kind := range []string{"alpha-path", "alpha-image", "multiply", "darken", "gradient"} {
		t.Run(kind, func(t *testing.T) {
			scene := canvas.New(20, 10)
			ctx := canvas.NewContext(scene)
			ctx.SetFillColor(canvas.Cyan)
			ctx.DrawPath(0, 0, canvas.Rectangle(20, 10))
			switch kind {
			case "alpha-path":
				ctx.SetFillColor(color.NRGBA{R: 255, A: 128})
				ctx.DrawPath(5, 2, canvas.Rectangle(10, 6))
			case "alpha-image", "multiply", "darken":
				img := image.NewNRGBA(image.Rect(0, 0, 10, 6))
				for y := range 6 {
					for x := 2; x < 10; x++ {
						img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 128})
					}
				}
				var source image.Image = img
				if kind == "multiply" {
					source = &cimage.MultiplyImage{Image: img}
				} else if kind == "darken" {
					seal := canvas.New(20, 10)
					seal.RenderImage(img, canvas.Identity.Translate(5, 2))
					scene.RenderCanvasDarken(seal, canvas.Identity)
					break
				}
				scene.RenderImage(source, canvas.Identity.Translate(5, 2))
			case "gradient":
				g := canvas.NewLinearGradient(canvas.Point{X: 5}, canvas.Point{X: 15})
				g.Add(0, canvas.Red)
				g.Add(1, canvas.Blue)
				ctx.SetFillGradient(g)
				ctx.DrawPath(5, 2, canvas.Rectangle(10, 6))
			}
			data := texScenes(t, scene)
			if strings.Count(string(data), " BI /W ") != 1 {
				t.Fatal("TeX 复杂页面没有按整页合成")
			}
			want := rasterize(scene, canvas.DPMM(10), canvas.DefaultColorSpace, nil)
			pages := rasterizeTeX(t, data)
			if len(pages) != 1 {
				t.Fatal("TeX 合成页数错误")
			}
			for _, point := range []image.Point{{20, 50}, {60, 50}, {80, 50}, {120, 50}, {180, 50}} {
				expected, _ := color.NRGBAModel.Convert(want.At(point.X, point.Y)).(color.NRGBA)
				actual, _ := color.NRGBAModel.Convert(pages[0].At(point.X, point.Y)).(color.NRGBA)
				for _, delta := range []int{int(actual.R) - int(expected.R), int(actual.G) - int(expected.G), int(actual.B) - int(expected.B)} {
					if delta < -2 || delta > 2 {
						t.Fatalf("TeX 合成像素%v = %v，期望 %v", point, actual, expected)
					}
				}
			}
		})
	}
}
