package canvas

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"io"
	"os/exec"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/font/gofont/goregular"
)

// 表45未定义 BlendMode；厂商文字扩展应在已有底图上混合，并恢复后续绘制状态。
func TestDarkenTextPreservesBackdropAndFollowingDrawing(t *testing.T) {
	family := canvas.NewFontFamily("Darken")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	scene := canvas.New(40, 20)
	ctx := canvas.NewContext(scene)
	ctx.SetCoordSystem(canvas.CartesianIV)
	backend := &canvasBackend{ctx: ctx, vector: true}
	backend.SetFillColor(color.RGBA{B: 200, A: 255})
	backend.DrawPath(0, 0, geom.Rectangle(40, 20))
	backend.WithDarken(func() {
		ctx.DrawText(3, 13, canvas.NewTextLine(family.Face(24, color.NRGBA{R: 255, A: 128}), "Darken", canvas.Left))
	})
	backend.SetFillColor(color.RGBA{R: 255, A: 255})
	backend.DrawPath(30, 0, geom.Rectangle(10, 5))
	surface := canvasVectorSurface{c: scene}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		found := false
		for y := 30; y < 85; y++ {
			for x := 10; x < 145; x++ {
				pixel := img.RGBAAt(x, y)
				if pixel.B > 70 && pixel.B < 140 && pixel.R < 5 && pixel.G < 5 {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("未找到按底图变暗的半透明文字像素")
		}
		if pixel := img.RGBAAt(175, 10); pixel.R < 250 || pixel.B > 5 {
			t.Fatalf("后续普通图元受混合模式影响：%v", pixel)
		}
	}
	t.Run("PNG", func(t *testing.T) { check(t, surface.Rasterize(geom.DPMM(5), nil)) })
	t.Run("PDF", func(t *testing.T) { assertSurfacePDFPixels(t, surface, check) })
	t.Run("SVG", func(t *testing.T) {
		var output bytes.Buffer
		if err := surface.Write(&output, "svg"); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(output.Bytes(), []byte("mix-blend-mode:darken")) || !bytes.Contains(output.Bytes(), []byte("<text")) {
			t.Fatal("SVG 未保留文字及变暗混合")
		}
	})
	t.Run("PDF文字", func(t *testing.T) {
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("缺少 pdftotext")
		}
		var output bytes.Buffer
		pdf, err := render.NewPDFDocument(&output, render.PDFOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err = pdf.AddPage(surface, nil); err != nil {
			t.Fatal(err)
		}
		if err = pdf.Close(); err != nil {
			t.Fatal(err)
		}
		command := exec.CommandContext(t.Context(), tool, "-", "-")
		command.Stdin = bytes.NewReader(output.Bytes())
		text, err := command.CombinedOutput()
		if err != nil || !bytes.Contains(text, []byte("Darken")) {
			t.Fatalf("PDF 文字提取失败：%q，%v", text, err)
		}
	})
}

func TestOFDTextBlendModeReachesSVG(t *testing.T) {
	data, err := creator.Marshal(creator.Document{
		ID: "darken-text", PageSize: creator.PageSize{Width: 40, Height: 20},
		Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Text{X: 2, Y: 2, Width: 30, Height: 10, Size: 5, Font: "Go", Value: "Darken"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	changed := false
	for _, file := range reader.File {
		src, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(src)
		closeErr := src.Close()
		if err != nil || closeErr != nil {
			t.Fatalf("读取 OFD 条目：%v / %v", err, closeErr)
		}
		for _, prefix := range []string{"<ofd:TextObject ", "<TextObject "} {
			if bytes.Contains(content, []byte(prefix)) {
				content = bytes.Replace(content, []byte(prefix), []byte(prefix+`BlendMode=" darken " Alpha="127" `), 1)
				changed = true
				break
			}
		}
		dst, err := writer.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = dst.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil || !changed {
		t.Fatalf("创建带混合模式的 OFD：changed=%v err=%v", changed, err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := render.NewDocument(color.White, ofd.Documents[0], 0)
	defer doc.Close()
	surface, err := doc.Page(doc.Pages[0])
	if err != nil {
		t.Fatal(err)
	}
	var svg bytes.Buffer
	if err = surface.Write(&svg, "svg"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(svg.Bytes(), []byte("mix-blend-mode:darken")) || !bytes.Contains(svg.Bytes(), []byte("<text")) {
		t.Fatal("OFD 文字未以变暗模式输出到 SVG")
	}
}

func TestDarkenTextRespectsClip(t *testing.T) {
	family := canvas.NewFontFamily("Darken clip")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	page := canvas.New(40, 20)
	ctx := canvas.NewContext(page)
	backend := &canvasBackend{ctx: ctx, vector: true}
	style := canvas.DefaultStyle
	style.Fill.Color = color.RGBA{B: 200, A: 255}
	page.RenderPath(canvas.Rectangle(40, 20), style, canvas.Identity)
	backend.WithDarken(func() {
		text := canvas.NewTextLine(family.Face(24, color.NRGBA{R: 255, A: 128}), "Darken", canvas.Left)
		ctx.RenderClippedText(text, canvas.Identity.Translate(3, 7), canvas.Rectangle(10, 12))
	})
	surface := canvasVectorSurface{c: page}
	check := func(t *testing.T, img *image.RGBA) {
		t.Helper()
		found := false
		for y := range 100 {
			for x := range 200 {
				pixel := img.RGBAAt(x, y)
				if x >= 66 && pixel.B < 190 {
					t.Fatalf("裁剪区外的底图被修改：%d,%d %v", x, y, pixel)
				}
				if x < 65 && pixel.B < 140 {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("裁剪区内没有变暗文字")
		}
	}
	t.Run("PNG", func(t *testing.T) { check(t, surface.Rasterize(geom.DPMM(5), nil)) })
	t.Run("PDF", func(t *testing.T) { assertSurfacePDFPixels(t, surface, check) })
}
