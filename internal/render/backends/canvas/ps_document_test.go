package canvas

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func psScene(t *testing.T, scene *canvas.Canvas) []byte {
	t.Helper()
	var output bytes.Buffer
	doc, err := newCanvasPSDocument(&output, drawing.PSOptions{Resolution: geom.DPMM(10)})
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.AddPage(canvasVectorSurface{c: scene}); err != nil {
		t.Fatal(err)
	}
	if err := doc.Close(); err != nil {
		t.Fatal(err)
	}
	size := output.Len()
	if doc.Close() != nil || output.Len() != size || doc.AddPage(canvasVectorSurface{c: scene}) == nil {
		t.Fatal("PS 关闭后未保持幂等或仍接受页面")
	}
	return output.Bytes()
}

func rasterizePS(t *testing.T, data []byte) image.Image {
	t.Helper()
	pages := rasterizePSPages(t, data)
	if len(pages) != 1 {
		t.Fatalf("期望单页 PS，实际 %d 页", len(pages))
	}
	return pages[0]
}

func rasterizePSPages(t *testing.T, data []byte) []image.Image {
	t.Helper()
	tool, err := exec.LookPath("gs")
	if err != nil {
		t.Skip("缺少 Ghostscript，跳过 PS 栅格验证")
	}
	dir := t.TempDir()
	input, output := filepath.Join(dir, "page.ps"), filepath.Join(dir, "page-%03d.png")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), tool, "-q", "-dSAFER", "-dBATCH", "-dNOPAUSE",
		"-sDEVICE=png16m", "-r254", "-sOutputFile="+output, input)
	if diagnostic, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("PS 解释失败：%v\n%s", err, diagnostic)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "page-*.png"))
	if err != nil {
		t.Fatal(err)
	}
	pages := make([]image.Image, 0, len(paths))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, img)
	}
	return pages
}

func TestPSMultiplePageSizesAndGraphicsState(t *testing.T) {
	var output bytes.Buffer
	doc, err := newCanvasPSDocument(&output, drawing.PSOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []image.Point{{20, 10}, {10, 20}} {
		scene := canvas.New(float64(size.X), float64(size.Y))
		style := canvas.DefaultStyle
		style.Fill = canvas.Paint{Color: canvas.Red}
		scene.RenderPath(canvas.Rectangle(5, 5), style, canvas.Identity.Translate(2, 2))
		if err := doc.AddPage(canvasVectorSurface{c: scene}); err != nil {
			t.Fatal(err)
		}
	}
	if err := doc.Close(); err != nil {
		t.Fatal(err)
	}
	pages := rasterizePSPages(t, output.Bytes())
	if len(pages) != 2 || pages[0].Bounds().Size() != (image.Point{X: 200, Y: 100}) ||
		pages[1].Bounds().Size() != (image.Point{X: 100, Y: 200}) {
		t.Fatal("PS 多页未保留各自的物理尺寸")
	}
	for _, page := range pages {
		if got := color.NRGBAModel.Convert(page.At(30, page.Bounds().Dy()-30)); got != color.NRGBAModel.Convert(canvas.Red) {
			t.Fatalf("PS 跨页颜色或变换泄漏：%v", got)
		}
	}
}

func TestPSNativeClipsPreserveFollowingColorsAndPhysicalSize(t *testing.T) {
	scene := canvas.New(25.4, 12.7)
	style := canvas.DefaultStyle
	style.Fill = canvas.Paint{Color: canvas.Red}
	path, clip := canvas.Rectangle(20, 10), canvas.Rectangle(5, 10)
	before := path.ToSVG()
	scene.RenderPath(canvas.Rectangle(25.4, 12.7), style, canvas.Identity)
	style.Fill = canvas.Paint{Color: canvas.Blue}
	scene.RenderClippedPath(path, style, canvas.Identity, clip)
	// 裁剪内改变的画笔不能污染外部缓存；此红色必须仍覆盖蓝色部分。
	style.Fill = canvas.Paint{Color: canvas.Red}
	scene.RenderPath(canvas.Rectangle(2, 2), style, canvas.Identity.Translate(1, 1))
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			img.Set(x, y, canvas.Green)
		}
	}
	scene.RenderClippedImage(img, canvas.Identity.Translate(10, 2), canvas.Rectangle(2, 4))
	data := psScene(t, scene)
	if path.ToSVG() != before || !bytes.Contains(data, []byte("clip newpath")) {
		t.Fatal("原生 PS 裁剪修改了原路径或未保留裁剪")
	}
	result := rasterizePS(t, data)
	if result.Bounds().Dx() != 254 || result.Bounds().Dy() != 127 {
		t.Fatalf("PS 物理尺寸错误：%v", result.Bounds())
	}
	for _, sample := range []struct {
		x, y int
		want color.Color
	}{{15, 112, canvas.Red}, {40, 100, canvas.Blue}, {80, 100, canvas.Red},
		{110, 97, canvas.Green}, {130, 97, canvas.Red}} {
		got := color.NRGBAModel.Convert(result.At(sample.x, sample.y))
		want := color.NRGBAModel.Convert(sample.want)
		if got != want {
			t.Fatalf("PS 像素(%d,%d) = %v，期望 %v", sample.x, sample.y, got, want)
		}
	}
}

func TestPSComplexPagesCompositeAgainstActualBackdrop(t *testing.T) {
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
					for x := range 10 {
						if x >= 2 {
							img.SetNRGBA(x, y, color.NRGBA{R: 255, A: 128})
						}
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
			data := psScene(t, scene)
			if strings.Count(string(data), "/ImageType 1") != 1 {
				t.Fatal("复杂页面没有按整页合成")
			}
			want := rasterize(scene, canvas.DPMM(10), canvas.DefaultColorSpace, nil)
			got := rasterizePS(t, data)
			for _, point := range []image.Point{{20, 50}, {60, 50}, {80, 50}, {120, 50}, {180, 50}} {
				expected, _ := color.NRGBAModel.Convert(want.At(point.X, point.Y)).(color.NRGBA)
				actual, _ := color.NRGBAModel.Convert(got.At(point.X, point.Y)).(color.NRGBA)
				for _, delta := range []int{int(actual.R) - int(expected.R), int(actual.G) - int(expected.G), int(actual.B) - int(expected.B)} {
					if delta < -2 || delta > 2 {
						t.Fatalf("PS 合成像素%v = %v，期望 %v", point, actual, expected)
					}
				}
			}
		})
	}
}
