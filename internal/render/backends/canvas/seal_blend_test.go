package canvas

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func TestSealMultiplyDoesNotAffectFollowingOrdinaryImage(t *testing.T) {
	t.Run("位图印章", func(t *testing.T) { testSealMultiplyDoesNotAffectFollowingOrdinaryImage(t, false) })
	t.Run("矢量印章", func(t *testing.T) { testSealMultiplyDoesNotAffectFollowingOrdinaryImage(t, true) })
}

func testSealMultiplyDoesNotAffectFollowingOrdinaryImage(t *testing.T, vector bool) {
	t.Helper()
	src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.NRGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	scene := canvas.New(40, 20)
	ctx := canvas.NewContext(scene)
	ctx.SetCoordSystem(canvas.CartesianIV)
	backend := &canvasBackend{ctx: ctx}
	backend.SetFillColor(color.NRGBA{G: 255, A: 255})
	backend.DrawPath(0, 0, geom.Rectangle(40, 20))
	if vector {
		seal := canvas.New(10, 10)
		style := canvas.DefaultStyle
		style.Fill = canvas.Paint{Color: canvas.Red}
		seal.RenderPath(canvas.Rectangle(10, 10), style, canvas.Identity)
		backend.Push()
		backend.Translate(5, 5)
		if !backend.DrawSurfaceMultiply(canvasVectorSurface{c: seal}) {
			t.Fatal("后端不支持矢量印章叠底")
		}
		backend.Pop()
	} else {
		backend.DrawImageMultiply(src, 5, 5, 1)
	}
	backend.DrawImage(src, 25, 5, 1)
	surface := canvasVectorSurface{c: scene}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		want := color.RGBA{A: 255}
		if got := img.RGBAAt(50, 50); got != want {
			t.Fatalf("红章与绿色底图混合得到 %v，预期 %v", got, want)
		}
		if got := img.RGBAAt(150, 50); got != (color.RGBA{R: 255, A: 255}) {
			t.Fatalf("印章后的普通图片错误地使用叠底：%v", got)
		}
	}
	t.Run("PNG", func(t *testing.T) {
		check(t, surface.Rasterize(geom.DPMM(5), nil))
	})
	t.Run("PDF", func(t *testing.T) {
		assertSurfacePDFPixels(t, surface, check)
	})
}

func TestClippedMultiplyImagePreservesBackdropAndFollowingImage(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	draw.Draw(src, src.Bounds(), image.NewUniform(canvas.Red), image.Point{}, draw.Src)
	scene := canvas.New(40, 20)
	style := canvas.DefaultStyle
	style.Fill.Color = color.RGBA{G: 255, A: 255}
	scene.RenderPath(canvas.Rectangle(40, 20), style, canvas.Identity)
	scene.RenderClippedImage(&cimage.MultiplyImage{Image: src}, canvas.Identity.Translate(5, 5), canvas.Rectangle(5, 10))
	scene.RenderImage(src, canvas.Identity.Translate(25, 5))
	surface := canvasVectorSurface{c: scene}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		for _, sample := range []struct {
			x    int
			want color.RGBA
		}{
			{35, color.RGBA{A: 255}},
			{65, color.RGBA{G: 255, A: 255}},
			{150, color.RGBA{R: 255, A: 255}},
		} {
			if got := img.RGBAAt(sample.x, 50); got != sample.want {
				t.Fatalf("裁剪叠底内部、外部或后续图片异常：x=%d，得到=%v，预期=%v", sample.x, got, sample.want)
			}
		}
	}
	t.Run("PNG", func(t *testing.T) { check(t, surface.Rasterize(geom.DPMM(5), nil)) })
	t.Run("PDF", func(t *testing.T) { assertSurfacePDFPixels(t, surface, check) })
}

func assertSurfacePDFPixels(t *testing.T, surface render.VectorSurface, check func(*testing.T, *image.RGBA)) {
	t.Helper()
	tool, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("缺少 pdftoppm")
	}
	var output bytes.Buffer
	pdf, err := render.NewPDFDocument(&output, render.PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.AddPage(surface, nil); err != nil {
		t.Fatal(err)
	}
	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}
	pages, err := testutil.RasterizePDFPages(t.Context(), tool, output.Bytes(), 127)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("PDF 页数=%d，预期 1", len(pages))
	}
	check(t, pages[0])
}

// 真实样例的透明 PNG 印章包含全不透明红色墨迹，五角星与发证机关文字相交。
// GB/T 33190—2016 §18.2.3 仅规定外观定位；此处保护印章混合的显示兼容策略。
func TestZsbkSealKeepsUnderlyingTextInRasterPDFAndSVG(t *testing.T) {
	testSealKeepsUnderlyingText(t, "zsbk.ofd", [4]float64{102, 155, 114, 163}, []string{"某某省住房和城乡建设厅"})
}

// 999.ofd 的 OFD 矢量印章与棕色发票标题重叠，背景透明仍不足以保护底字。
// PDF 的章内字形保留矢量外观，原文移到注释说明；SVG 继续保留原生文字。
func Test999VectorSealKeepsUnderlyingTitleAndVectorSeal(t *testing.T) {
	testSealKeepsUnderlyingText(t, "999.ofd", [4]float64{90, 8, 120, 16}, []string{"重庆增值税电子普通发票", "国家税务总局"})
}

// 厂商将发票章声明为 Watermark/ImageObject，显式 Darken 不应按普通覆盖忽略。
func TestWatermarkDarkenKeepsInvoiceTitleAndRules(t *testing.T) {
	testSealKeepsUnderlyingText(t, "20240531141733.ofd", [4]float64{90, 8, 120, 20}, []string{"电子发票（增值税专用发票）"})
}

func testSealKeepsUnderlyingText(t *testing.T, fixture string, region [4]float64, wantText []string) {
	t.Helper()
	ofd, err := parser.NewOFD(filepath.Join("../../../../testdata/ofdrw", fixture))
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少样例：%v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := render.NewDocument(canvas.White, ofd.Documents[0], 0)
	defer doc.Close()
	page := doc.Pages[0]
	box, err := page.PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	withoutSeal, err := render.NewVectorSurface(box.Width, box.Height, func(ctx render.DrawContext) {
		ctx.SetFillColor(canvas.White)
		ctx.DrawPath(0, 0, geom.Rectangle(box.Width, box.Height))
		doc.PageContent(ctx, page, false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if fixture == "20240531141733.ofd" {
		withoutSeal = invoiceWithoutWatermark(t)
	}
	withSeal, err := doc.Page(page)
	if err != nil {
		t.Fatal(err)
	}
	assertTextVisible := func(t *testing.T, before, after *image.RGBA) {
		t.Helper()
		assertSealTextVisible(t, region, before, after)
	}
	t.Run("PNG", func(t *testing.T) {
		actual, err := doc.RasterizePage(page, render.BackendCanvas, geom.DPI(120), nil)
		if err != nil {
			t.Fatal(err)
		}
		assertTextVisible(t, withoutSeal.Rasterize(geom.DPI(120), nil), actual)
	})
	t.Run("SVG", func(t *testing.T) {
		var output bytes.Buffer
		if err := withSeal.Write(&output, "svg"); err != nil {
			t.Fatal(err)
		}
		blend := "multiply"
		if fixture == "20240531141733.ofd" {
			blend = "darken"
		}
		if !bytes.Contains(output.Bytes(), []byte(`mix-blend-mode:`+blend)) {
			t.Fatal("SVG 丢失印章混合语义")
		}
		var text strings.Builder
		decoder := xml.NewDecoder(bytes.NewReader(output.Bytes()))
		for {
			token, err := decoder.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if data, ok := token.(xml.CharData); ok {
				text.Write(data)
			}
		}
		compact := strings.Join(strings.Fields(text.String()), "")
		for _, want := range wantText {
			if !strings.Contains(compact, want) {
				t.Fatalf("SVG 丢失原生文字 %q", want)
			}
		}
	})
	var output bytes.Buffer
	pdf, err := render.NewPDFDocument(&output, render.PDFOptions{SubsetFonts: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, surface := range []render.VectorSurface{withoutSeal, withSeal} {
		if err := pdf.AddPage(surface, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}
	t.Run("PDFPixels", func(t *testing.T) {
		tool, err := exec.LookPath("pdftoppm")
		if err != nil {
			t.Skip("缺少 pdftoppm")
		}
		pages, err := testutil.RasterizePDFPages(t.Context(), tool, output.Bytes(), 120)
		if err != nil {
			t.Fatal(err)
		}
		if len(pages) != 2 {
			t.Fatalf("PDF 页数=%d，预期 2", len(pages))
		}
		assertTextVisible(t, pages[0], pages[1])
	})
	t.Run("PDFText", func(t *testing.T) {
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("缺少 pdftotext")
		}
		path := filepath.Join(t.TempDir(), "seal.pdf")
		if err := os.WriteFile(path, output.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		text, err := exec.CommandContext(t.Context(), tool, "-f", "2", "-l", "2", path, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("PDF 文字提取失败：%v，%s", err, text)
		}
		compact := strings.Join(strings.Fields(string(text)), "")
		for _, want := range wantText {
			if want == "国家税务总局" {
				if strings.Contains(compact, want) {
					t.Fatalf("章内小字不应混入正文提取：%s", text)
				}
				continue
			}
			if !strings.Contains(compact, want) {
				t.Fatalf("正文或印章文字 %q 不可提取：%s", want, text)
			}
		}
	})
}

func assertSealTextVisible(t *testing.T, region [4]float64, before, after *image.RGBA) {
	t.Helper()
	// 检查印章与正文相交的区域，包含黑字或棕色发票标题。
	dpmm := 120.0 / 25.4
	preserved, red := 0, 0
	for y := int(region[1] * dpmm); y < int(region[3]*dpmm); y++ {
		for x := int(region[0] * dpmm); x < int(region[2]*dpmm); x++ {
			old, got := before.RGBAAt(x, y), after.RGBAAt(x, y)
			if old.R < 220 && old.G < 150 && old.B < 100 {
				// 叠底和变暗均不应把原有深色文字变亮。
				if int(got.R) > int(old.R)+4 {
					t.Fatalf("印章遮住了底下文字，像素 (%d,%d)：%v → %v", x, y, old, got)
				}
				preserved++
			}
			if got.R > 180 && got.G < 80 && got.B < 80 {
				red++
			}
		}
	}
	if preserved < 20 || red < 20 {
		t.Fatalf("回归区域没有同时覆盖底字与红章：文字=%d，红章=%d", preserved, red)
	}
}
