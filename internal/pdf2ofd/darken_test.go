package pdf2ofd

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/pkg/creator"
)

func TestDarkenBlackPaintKeepsVectorsAndPassesStrict(t *testing.T) {
	for _, tc := range []struct {
		name, paint  string
		paths, texts int
	}{
		{"fill", "0 g 20 20 40 40 re f", 2, 0},
		{"stroke", "0 G 3 w 20 20 40 40 re S", 2, 0},
		{"fill-stroke", "/Opaque gs 0 g 0 G 3 w 20 20 40 40 re B", 2, 0},
		{"text", "0 g BT /F1 18 Tf 15 45 Td (Black) Tj ET", 1, 1},
		{"unused-fill", "1 0 0 rg 0 G 3 w 20 20 40 40 re S", 2, 0},
		{"unused-stroke", "1 0 0 RG 0 g 20 20 40 40 re f", 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// 单次半透明纯黑及不透明填充/描边组合保留矢量；极小预算禁止栅格化。
			input := transparencyPDF(".2 .6 .8 rg 0 0 100 100 re f /GS gs "+tc.paint,
				"/ExtGState << /GS 6 0 R /Opaque 7 0 R >>", "<< /BM /Darken /ca .4 /CA .4 >>", "<< /ca 1 /CA 1 >>")
			var output bytes.Buffer
			err := ConvertWithOptions(t.Context(), input, &output, "", Options{
				Strict: true, Limits: Limits{MaxImagePixels: 1},
				OnDiagnostic: func(d Diagnostic) { t.Errorf("纯黑绘制不应报告近似：%+v", d) },
			})
			if err != nil {
				t.Fatal(err)
			}
			ofd, err := parser.NewOFD(output.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = ofd.Close() })
			page := ofd.Documents[0].Pages[0]
			if err := page.EnsureLoaded(); err != nil {
				t.Fatal(err)
			}
			layer := page.Content().Layer[0]
			if paths, texts, images := layerPaths(layer), layerTexts(layer), layerImages(layer); len(paths) != tc.paths || len(texts) != tc.texts || len(images) != 0 {
				t.Fatalf("纯黑内容未保留矢量：路径=%d 文字=%d 图片=%d", len(paths), len(texts), len(images))
			}
			img := textFidelityRaster(t, ofd, page)
			transparencyCompareSource(t, input, img, "source")
			pdf := textFidelityPDFOutput(t, ofd, page)
			transparencyCompareSource(t, pdf, img, "roundtrip")
			if tc.texts > 0 && !strings.Contains(textFidelityExtractPDF(t, pdf), "Black") {
				t.Fatal("PDF 输出丢失可提取文字")
			}
		})
	}
}

func TestDarkenReportsOnlyActualCompositingWithOriginalStateSource(t *testing.T) {
	// Other 未设置 BM；警告应指向提供 Darken 的 GS，而非后续状态或绘图对象。
	input := transparencyPDF("0 g /GS gs 10 10 10 10 re f q /Other gs 30 10 10 10 re f Q .5 g 10 30 10 10 re f 1 0 0 rg 30 30 10 10 re f",
		"/ExtGState << /GS 6 0 R /Other 7 0 R >>", "<< /BM /Darken >>", "<< /ca .5 >>")
	var output bytes.Buffer
	var diagnostics []Diagnostic
	options := Options{OnDiagnostic: func(d Diagnostic) { diagnostics = append(diagnostics, d) }}
	if err := ConvertWithOptions(t.Context(), input, &output, "", options); err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Code != "graphics.blend" ||
		diagnostics[0].Object != 6 || diagnostics[0].Resource != "GS" || diagnostics[0].Page != 1 {
		t.Fatalf("合成诊断未保留原始状态来源或重复报告：%+v", diagnostics)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ofd.Close() })
	page := ofd.Documents[0].Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	layer := page.Content().Layer[0]
	if len(layerPaths(layer)) != 2 || len(layerImages(layer)) != 2 {
		t.Fatal("同一次 gs 的绘制应按实际颜色分别保留矢量或合成")
	}
	options.Strict = true
	diagnostics = nil
	output.Reset()
	if err := ConvertWithOptions(t.Context(), input, &output, "", options); !errors.Is(err, ErrUnsupported) || output.Len() != 0 {
		t.Fatalf("需要合成的 Darken 应拒绝 Strict：错误=%v 输出=%d", err, output.Len())
	}
	unused := transparencyPDF("q /GS gs Q 0 g 10 10 10 10 re f",
		"/ExtGState << /GS 6 0 R >>", "<< /BM /Darken >>")
	diagnostics = nil
	if err := ConvertWithOptions(t.Context(), unused, &output, "", options); err != nil || len(diagnostics) != 0 {
		t.Fatalf("未使用的 Darken 不应触发诊断：错误=%v 诊断=%+v", err, diagnostics)
	}
}

func TestDarkenImageKeepsBlackBackdropUnderRedStamp(t *testing.T) {
	input := transparencyPDF("0 g 30 30 40 40 re f q /GS gs 60 0 0 60 20 20 cm /Im Do Q",
		"/ExtGState << /GS 6 0 R >> /XObject << /Im 7 0 R >>", "<< /BM /Darken >>",
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /BitsPerComponent 8 /ColorSpace /DeviceRGB /Length 3 >>\nstream\n\xff\x00\x00\nendstream")
	ofd, page, _ := transparencyConvert(t, input)
	if len(layerImages(page.Content().Layer[0])) != 1 {
		t.Fatal("红章图片仍需合成")
	}
	img := textFidelityRaster(t, ofd, page)
	got := img.RGBAAt(100, 100)
	if got.R != 0 || got.G != 0 || got.B != 0 {
		t.Fatalf("红章遮住了底下的黑色内容：%v", got)
	}
	transparencyCompareSource(t, input, img, "source")
	transparencyCompareSource(t, textFidelityPDFOutput(t, ofd, page), img, "roundtrip")
}

func TestDarkenBlackWithSoftMaskStillComposites(t *testing.T) {
	input := transparencyPDF("/GS gs 0 g 10 10 80 80 re f",
		"/ExtGState << /GS 6 0 R >>",
		"<< /BM /Darken /SMask << /S /Luminosity /G 7 0 R >> >>",
		transparencyForm(".5 g 10 10 80 80 re f", "/I true", ""))
	ofd, page, _ := transparencyConvert(t, input)
	if len(layerImages(page.Content().Layer[0])) != 1 || len(layerPaths(page.Content().Layer[0])) != 0 {
		t.Fatal("纯黑优化不应绕过软掩码")
	}
	img := textFidelityRaster(t, ofd, page)
	transparencyCompareSource(t, input, img, "source")
}

func TestDarkenTranslucentFillStrokeStillCompositesWithoutDarkOverlap(t *testing.T) {
	input := transparencyPDF(".2 .6 .8 rg 0 0 100 100 re f /GS gs 0 g 0 G 3 w 20 20 m 60 20 l 60 60 l B",
		"/ExtGState << /GS 6 0 R >>", "<< /BM /Darken /ca .4 /CA .4 >>")
	ofd, page, _ := transparencyConvert(t, input)
	if len(layerImages(page.Content().Layer[0])) != 1 {
		t.Fatal("半透明填充与描边组合应继续合成")
	}
	img := textFidelityRaster(t, ofd, page)
	transparencyCompareSource(t, input, img, "source")
	transparencyCompareSource(t, textFidelityPDFOutput(t, ofd, page), img, "roundtrip")
}

func TestDarkenBlackInsideTransparencyGroupStillComposites(t *testing.T) {
	input := transparencyPDF(".2 .6 .8 rg 0 0 100 100 re f q /Outer gs /Fm Do Q",
		"/ExtGState << /Outer 6 0 R >> /XObject << /Fm 7 0 R >>",
		"<< /ca .5 >>",
		transparencyForm("/Inner gs 0 g 10 10 80 80 re f", "/I true", "/ExtGState << /Inner 8 0 R >>"),
		"<< /BM /Darken >>")
	ofd, page, _ := transparencyConvert(t, input)
	layer := page.Content().Layer[0]
	if len(layerImages(layer)) != 1 || len(layerPaths(layer)) != 1 {
		t.Fatal("组内纯黑内容不应绕过组透明度直接写入页面")
	}
	img := textFidelityRaster(t, ofd, page)
	transparencyCompareSource(t, input, img, "source")
	transparencyCompareSource(t, textFidelityPDFOutput(t, ofd, page), img, "roundtrip")
}

func TestDarkenRejectsComplexAndMixedPaints(t *testing.T) {
	fill := true
	alpha := uint8(102)
	for _, item := range []creator.Item{
		creator.Image{},
		creator.Path{Fill: true, FillColor: &creator.Color{R: 1}},
		creator.Path{Fill: true, FillColor: &creator.Color{Axial: &creator.AxialShading{}}},
		creator.Path{Fill: true, FillColor: &creator.Color{Pattern: &creator.Pattern{}}},
		creator.Path{Fill: true, FillColor: &creator.Color{ColorSpace: 1}},
		creator.Path{Fill: true, FillColor: &creator.Color{Components: []int{0, 0, 0}}},
		creator.Path{Fill: true, FillColor: &creator.Color{}, DrawParam: "paint"},
		creator.Path{Fill: true, Stroke: true, FillColor: &creator.Color{}, StrokeColor: &creator.Color{R: 255}},
		creator.Path{Fill: true, Stroke: true, FillColor: &creator.Color{Alpha: &alpha}, StrokeColor: &creator.Color{}},
		creator.Path{Fill: true, Stroke: true, FillColor: &creator.Color{}, StrokeColor: &creator.Color{}, Alpha: &alpha},
		creator.Text{Fill: &fill, Stroke: true, FillColor: &creator.Color{R: 255}, StrokeColor: &creator.Color{}},
	} {
		if darkenKeepsSource(item) {
			t.Fatalf("复杂颜色或混合颜色不应省略合成：%+v", item)
		}
	}
}
