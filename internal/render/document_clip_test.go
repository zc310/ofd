package render

import (
	"bytes"
	"encoding/xml"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/image/font/gofont/goregular"
)

func clipTestPath(t *testing.T, data string) spec.PathObject {
	t.Helper()
	var object spec.PathObject
	if err := xml.Unmarshal([]byte(data), &object); err != nil {
		t.Fatal(err)
	}
	return object
}

func clipTestSurface(t *testing.T, draw func(DrawContext)) VectorSurface {
	t.Helper()
	surface, err := NewVectorSurface(40, 40, draw)
	if err != nil {
		t.Fatal(err)
	}
	return surface
}

func clipTestDocument(t *testing.T) *Document {
	t.Helper()
	if err := RegisterFallbackFont(goregular.TTF, t.Name(), FontRegular); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = UnregisterFallbackFont(t.Name()) })
	doc := NewDocument(nil, nil, 0)
	t.Cleanup(doc.Close)
	if err := doc.UseFallbackFont(t.Name()); err != nil {
		t.Fatal(err)
	}
	return doc
}

func rectangleClip(width, height float64) *spec.Clips {
	return &spec.Clips{Clip: []spec.CtClip{{Area: []spec.ClipArea{{Path: &spec.CtPath{
		AbbreviatedData: spec.PathData{
			{Type: spec.MoveTo, Points: []spec.StPos{{}}},
			{Type: spec.LineTo, Points: []spec.StPos{{X: width}}},
			{Type: spec.LineTo, Points: []spec.StPos{{X: width, Y: height}}},
			{Type: spec.LineTo, Points: []spec.StPos{{Y: height}}},
			{Type: spec.Close},
		},
	}}}}}}
}

func TestTextObjectAndParentClipHideDisjointGlyphs(t *testing.T) {
	doc := clipTestDocument(t)
	for _, kind := range []string{"object", "parent", "text area"} {
		t.Run(kind, func(t *testing.T) {
			object := spec.TextObject{CtText: spec.CtText{
				CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{X: 5, Y: 5, Width: 30, Height: 12}},
				Size:          10, TextCode: []spec.TextCode{{Y: 10, Value: "HELLO"}},
			}}
			var parent *geom.Path
			switch kind {
			case "object":
				object.Clips = rectangleClip(1, 1)
			case "parent":
				parent = geom.Rectangle(1, 1)
			case "text area":
				// 使用同一字体构建裁剪，不能与文字绘制锁自锁。
				object.Clips = &spec.Clips{Clip: []spec.CtClip{{Area: []spec.ClipArea{{Text: &spec.CtText{
					Size: 1, TextCode: []spec.TextCode{{Y: 1, Value: "H"}},
				}}}}}}
			}
			surface := clipTestSurface(t, func(ctx DrawContext) {
				var budget renderBudget
				budget.reset()
				doc.textWithBudget(ctx, object, nil, spec.StBox{Width: 40, Height: 40}, nil, parent, &budget)
			})
			img := surface.Rasterize(geom.DPMM(10), nil)
			for i := 3; i < len(img.Pix); i += 4 {
				if img.Pix[i] != 0 {
					t.Fatal("不相交裁剪区之外仍有文字像素")
				}
			}
		})
	}
}

func TestImageClipUsesSameTextRegionAsPathClip(t *testing.T) {
	doc := clipTestDocument(t)
	text := &spec.CtText{Size: 10, TextCode: []spec.TextCode{{Y: 10, Value: "H"}}}
	clips := &spec.Clips{Clip: []spec.CtClip{{Area: []spec.ClipArea{{Text: text}}}}}
	want := doc.buildPathClip(clips, spec.StBox{}, nil, nil)
	got := doc.buildImageClip(clips, 0, 0, spec.IdentityCTM())
	if want == nil || want.Empty() || got == nil || !want.Equals(got) {
		t.Fatal("图片和路径没有使用相同的文字裁剪轮廓")
	}
}

func TestPathBoundaryClipsOverflowInRasterAndPDF(t *testing.T) {
	object := clipTestPath(t, `<PathObject Boundary="5 5 5 5" Fill="true" Stroke="false"><FillColor Value="0 0 0"/><AbbreviatedData>M 0 0 L 20 0 L 20 20 L 0 20 C</AbbreviatedData></PathObject>`)
	surface := clipTestSurface(t, func(ctx DrawContext) {
		(&Document{}).Path(ctx, object, nil, spec.StBox{Width: 40, Height: 40})
	})
	check := func(t *testing.T, img image.Image) {
		t.Helper()
		inside := color.NRGBAModel.Convert(img.At(70, 70)).(color.NRGBA)
		outside := color.NRGBAModel.Convert(img.At(150, 150)).(color.NRGBA)
		if inside.A == 0 || inside.R > 10 || (outside.A != 0 && outside.R < 245) {
			t.Fatalf("Boundary内外像素错误：inside=%v outside=%v", inside, outside)
		}
	}
	check(t, surface.Rasterize(geom.DPMM(10), nil))
	t.Run("PDF", func(t *testing.T) { check(t, clipPDFImage(t, surface, 254)) })
}

func clipPDFBytes(t *testing.T, surface VectorSurface, options ...PDFOptions) []byte {
	t.Helper()
	var output bytes.Buffer
	var opts PDFOptions
	if len(options) > 0 {
		opts = options[0]
	}
	pdf, err := NewPDFDocument(&output, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.AddPage(surface, nil); err != nil {
		t.Fatal(err)
	}
	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func clipPDFImage(t *testing.T, surface VectorSurface, dpi int, options ...PDFOptions) image.Image {
	t.Helper()
	tool, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("缺少pdftoppm，跳过PDF像素检查")
	}
	pages, err := testutil.RasterizePDFPages(t.Context(), tool, clipPDFBytes(t, surface, options...), dpi)
	if err != nil {
		t.Fatal(err)
	}
	return pages[0]
}

func TestPartialTextClipKeepsVisiblePixelsAndPDFText(t *testing.T) {
	doc := clipTestDocument(t)
	object := spec.TextObject{CtText: spec.CtText{
		CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{X: 5, Y: 5, Width: 30, Height: 12}, Clips: rectangleClip(4, 12)},
		Size:          10, TextCode: []spec.TextCode{{Y: 10, Value: "HELLO"}},
	}}
	surface := clipTestSurface(t, func(ctx DrawContext) {
		doc.Text(ctx, object, nil, spec.StBox{Width: 40, Height: 40})
	})
	check := func(t *testing.T, img image.Image) {
		t.Helper()
		ink := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if c.A > 100 && c.R < 100 {
					ink++
					if x > 90 {
						t.Fatalf("裁剪右侧仍有文字像素：(%d,%d)", x, y)
					}
				}
			}
		}
		if ink < 100 {
			t.Fatalf("裁剪区内文字丢失：%d像素", ink)
		}
	}
	check(t, surface.Rasterize(geom.DPMM(10), nil))
	t.Run("PDF pixels", func(t *testing.T) { check(t, clipPDFImage(t, surface, 254)) })
	t.Run("PDF text", func(t *testing.T) {
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("缺少pdftotext")
		}
		path := filepath.Join(t.TempDir(), "clipped.pdf")
		if err := os.WriteFile(path, clipPDFBytes(t, surface), 0o600); err != nil {
			t.Fatal(err)
		}
		text, err := exec.CommandContext(t.Context(), tool, path, "-").CombinedOutput()
		if err != nil || !strings.Contains(string(text), "HELLO") {
			t.Fatalf("裁剪文字不能提取：%v %s", err, text)
		}
	})
}

func TestSimpleCompositeHonorsOwnClipWithoutRasterizing(t *testing.T) {
	doc := &Document{}
	path := clipTestPath(t, `<PathObject Boundary="0 0 20 20" Fill="true" Stroke="false"><FillColor Value="0 0 0"/><AbbreviatedData>M 0 0 L 20 0 L 20 20 L 0 20 C</AbbreviatedData></PathObject>`)
	unit := &spec.CompositeGraphicUnit{Width: 20, Height: 20, Content: spec.CTPageBlock{Items: []spec.PageItem{{Kind: spec.PageItemPath, Path: &path}}}}
	object := spec.CompositeObject{CtComposite: spec.CtComposite{CTGraphicUnit: spec.CTGraphicUnit{
		Boundary: spec.StBox{Width: 20, Height: 20}, Clips: rectangleClip(5, 20),
	}}}
	surface := clipTestSurface(t, func(ctx DrawContext) {
		if !doc.renderSimpleCompositeVector(ctx, object, unit, nil, spec.StBox{Width: 40, Height: 40}, nil, nil) {
			t.Fatal("单纯填充路径应保留矢量")
		}
	})
	img := surface.Rasterize(geom.DPMM(10), nil)
	if img.RGBAAt(20, 100).A != 255 || img.RGBAAt(100, 100).A != 0 {
		t.Fatal("复合对象自身的裁剪未生效")
	}
}
