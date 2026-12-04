package compare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// regionBounds 返回文字变化区域的整体边界，坐标单位为毫米。
func regionBounds(regions []TextRegion) [4]float64 {
	if len(regions) == 0 {
		return [4]float64{}
	}
	bounds := regions[0].Bounds
	for _, region := range regions[1:] {
		bounds[0] = math.Min(bounds[0], region.Bounds[0])
		bounds[1] = math.Min(bounds[1], region.Bounds[1])
		bounds[2] = math.Max(bounds[2], region.Bounds[2])
		bounds[3] = math.Max(bounds[3], region.Bounds[3])
	}
	return bounds
}

func TestPDFiumBackendRecordsActualBackendWithoutPoppler(t *testing.T) {
	// PDFium 是内嵌 WebAssembly 后端，隔离 PATH 后仍应完成文字提取和渲染。
	t.Setenv("PATH", t.TempDir())
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 200")})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Backend: "pdfium", Visual: true, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	if report.PDF == nil || report.PDF.Backend != "pdfium" {
		t.Fatalf("报告没有记录实际 PDF 后端: %+v", report.PDF)
	}
	if report.PDF.Tools["pdfium"] == "" {
		t.Fatal("报告没有记录 PDFium 实现版本")
	}
	for _, name := range []string{"pdftotext", "pdftoppm"} {
		if _, ok := report.PDF.Tools[name]; ok {
			t.Fatalf("PDFium 后端记录了未使用的 %s", name)
		}
	}
	if report.Environment == nil || !strings.Contains(report.Environment.Renderers["PDF"], "PDFium") {
		t.Fatalf("环境报告没有使用 PDFium 渲染器: %+v", report.Environment)
	}
	page := report.Inputs[0].Pages[0]
	change := report.Comparisons[0]
	if page.Text != "Amount 100" || page.Rotation != 0 || math.Abs(page.Width-216*25.4/72) > 1e-8 || math.Abs(page.Height-144*25.4/72) > 1e-8 {
		t.Fatalf("PDFium 页面文字或可见尺寸错误: %+v", page)
	}
	if change.Equal || !change.Pages[0].TextChanged || change.Pages[0].Visual == nil ||
		change.Pages[0].Visual.Width != 216 || change.Pages[0].Visual.Height != 144 {
		t.Fatalf("PDFium 文字或渲染变化未进入报告: %+v", change.Pages[0])
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "json"); err != nil {
		t.Fatal(err)
	}
	var decoded Report
	if err := json.Unmarshal(output.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.PDF == nil || decoded.PDF.Backend != "pdfium" {
		t.Fatal("JSON 报告丢失实际 PDF 后端")
	}
	for _, format := range []string{"text", "markdown", "html"} {
		output.Reset()
		if err := WriteReport(&output, report, format); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "pdfium") {
			t.Fatalf("%s 报告丢失实际 PDF 后端", format)
		}
	}
}

func TestDocumentPairPDFiumRecordsBackendInBothCrossFormatDirections(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Hello")})
	ofd := testOFD(t, "Hello")
	for _, paths := range [][2]string{{pdf, pdf}, {pdf, ofd}, {ofd, pdf}} {
		report, err := DocumentPair(t.Context(), paths[0], paths[1], &DocumentPairOptions{PDFBackend: "pdfium"})
		if err != nil {
			t.Fatal(err)
		}
		if report.PDF == nil || report.PDF.Backend != "pdfium" || report.PDF.MaxTextBytes == 0 {
			t.Fatalf("文档比较未记录 PDF 后端与限额: %+v", report.PDF)
		}
		if report.Environment.Renderers["PDF"] == "" || (report.CrossFormat && report.Environment.Renderers["OFD"] == "") {
			t.Fatalf("报告丢失实际渲染器: %+v", report.Environment)
		}
		var output bytes.Buffer
		if err := WriteReport(&output, report, "html"); err != nil {
			t.Fatal(err)
		}
		if report.CrossFormat && (strings.Contains(output.String(), `class="ignore-editor"`) ||
			!strings.Contains(output.String(), "跨格式")) {
			t.Fatal("跨格式报告出现 PDF 专用编辑器或丢失比较范围")
		}
	}
}

func TestPDFBackendDoesNotFallbackAfterExplicitSelectionFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Budget")})
	if _, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{Backend: "poppler"}); err == nil || !strings.Contains(err.Error(), "pdftotext") {
		t.Fatalf("缺少 Poppler 时自动切换了后端: %v", err)
	}
	dir := t.TempDir()
	if _, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{Backend: "pdfium", MaxTextBytes: 1, TempDir: dir}); !errors.Is(err, errPDFLimit) {
		t.Fatalf("PDFium 超限后没有返回原错误: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("PDFium 失败后遗留快照: %v %v", entries, err)
	}
}

func TestPDFiumCropExcludesInvisibleText(t *testing.T) {
	pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Visible") + " BT /F1 8 Tf 24 170 Td (Hidden) Tj ET"})
	report, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{Backend: "pdfium"})
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Inputs[0].Pages[0].Text; got != "Visible" {
		t.Fatalf("裁剪框之外的文字进入比较: %q", got)
	}
}

func TestPDFiumCropAndRotationMapTextAndRasterConsistently(t *testing.T) {
	const pointMM = 25.4 / 72
	want := map[int][4]float64{}
	var baseline [4]float64
	for _, rotation := range []int{0, 90, 180, 270} {
		t.Run(strconv.Itoa(rotation), func(t *testing.T) {
			a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100"), rotation: rotation})
			b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 200"), rotation: rotation})
			report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Backend: "pdfium", Visual: true, DPI: 72})
			if err != nil {
				t.Fatal(err)
			}
			page := report.Inputs[0].Pages[0]
			width, height := 216.0, 144.0
			pixelWidth, pixelHeight := 216, 144
			if rotation == 90 || rotation == 270 {
				width, height = height, width
				pixelWidth, pixelHeight = pixelHeight, pixelWidth
			}
			if page.Rotation != rotation || math.Abs(page.Width-width*pointMM) > 1e-8 || math.Abs(page.Height-height*pointMM) > 1e-8 {
				t.Fatalf("旋转后的可见页面尺寸错误: %+v", page)
			}
			visual := report.Comparisons[0].Pages[0].Visual
			if visual == nil || visual.Width != pixelWidth || visual.Height != pixelHeight {
				t.Fatalf("渲染像素尺寸没有使用旋转后的 CropBox: %+v", visual)
			}
			regions := report.Comparisons[0].Pages[0].TextRegions
			bounds := regionBounds(regions)
			if len(regions) == 0 || bounds[2] <= bounds[0] || bounds[3] <= bounds[1] ||
				bounds[0] < 0 || bounds[1] < 0 || bounds[2] > page.Width+1e-6 || bounds[3] > page.Height+1e-6 {
				t.Fatalf("文字变化区域不在可见页面内: %v %+v", regions, page)
			}
			if rotation == 0 {
				baseline = bounds
			}
			want[rotation] = bounds
		})
	}
	if t.Failed() {
		return
	}
	width, height := 216*pointMM, 144*pointMM
	for rotation, got := range want {
		var expected [4]float64
		switch rotation {
		case 0:
			expected = baseline
		case 90:
			expected = [4]float64{height - baseline[3], baseline[0], height - baseline[1], baseline[2]}
		case 180:
			expected = [4]float64{width - baseline[2], height - baseline[3], width - baseline[0], height - baseline[1]}
		case 270:
			expected = [4]float64{baseline[1], width - baseline[2], baseline[3], width - baseline[0]}
		}
		for i := range got {
			if math.Abs(got[i]-expected[i]) > 0.05 {
				t.Fatalf("旋转 %d 的文字坐标映射错误: got %v, want %v（基准 %v）", rotation, got, expected, baseline)
			}
		}
	}
}

func TestPDFiumIgnoreRegionsFilterTextAndPixels(t *testing.T) {
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 200")})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{
		Backend: "pdfium", Visual: true,
		IgnoreRegions: []IgnoreRegion{{Width: 100, Height: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || report.Inputs[0].Pages[0].Text != "" || report.Comparisons[0].Pages[0].Visual.ChangedPixels != 0 {
		t.Fatal("PDFium 忽略区域没有同时应用于文字和画面")
	}
}

func TestPDFiumReviewJoinsWrappingAndRegressionKeepsLineBoundaries(t *testing.T) {
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("alpha beta")})
	b := writePDFTest(t, pdfTestPage{content: "BT /F1 12 Tf 24 90 Td (alpha) Tj 0 -14 Td (beta) Tj ET"})
	for _, profile := range []string{"review", "regression"} {
		report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Backend: "pdfium", Profile: profile})
		if err != nil {
			t.Fatal(err)
		}
		if report.Comparisons[0].Equal != (profile == "review") {
			t.Fatalf("PDFium %s 换行处理不符合模式规则: %q → %q", profile, report.Inputs[0].Pages[0].Text, report.Inputs[1].Pages[0].Text)
		}
	}
}

func TestPDFiumInheritedMediaBoxAndRotation(t *testing.T) {
	content := pdfTextContent("Inherited")
	pdf := writeStructureObjects(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 240 180] /Rotate 90 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		"<< /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
	})
	report, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{Backend: "pdfium", Visual: true, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	page := report.Inputs[0].Pages[0]
	if page.Rotation != 90 || math.Abs(page.Width-180*25.4/72) > 1e-8 || math.Abs(page.Height-240*25.4/72) > 1e-8 {
		t.Fatalf("继承的 MediaBox 和旋转没有被 PDFium 识别: %+v", page)
	}
	if page.Text != "Inherited" {
		t.Fatalf("继承页面边界的文字提取错误: %q", page.Text)
	}
	visual := report.Comparisons[0].Pages[0].Visual
	if visual == nil || visual.Width != 180 || visual.Height != 240 {
		t.Fatalf("继承页面边界的渲染尺寸错误: %+v", visual)
	}
}

func TestPDFiumCancellationCleansSnapshots(t *testing.T) {
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("before")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("after")})
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := PDFFiles(ctx, []string{a, b}, PDFOptions{
		Backend: "pdfium", TempDir: dir,
		OnProgress: func(event PDFProgress) {
			if event.Stage == "text" {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("PDFium 处理期间的取消错误不可识别: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("PDFium 取消后遗留快照: %v %v", entries, err)
	}
}

func TestPDFiumMultipleTargetsReusePoolAndKeepBaseline(t *testing.T) {
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Before")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("After")})
	report, err := PDFFiles(t.Context(), []string{a, b, a, b}, PDFOptions{Backend: "pdfium", Visual: true, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Comparisons) != 3 || report.Comparisons[0].Equal || !report.Comparisons[1].Equal || report.Comparisons[2].Equal {
		t.Fatal("多目标复用 PDFium 实例时改变了基准或目标结果")
	}
}

func TestPDFiumUnicodeTextBudgetCountsUTF8BytesOnce(t *testing.T) {
	write := func(last string) string {
		t.Helper()
		content := pdfTextContent("AB")
		cmap := "/CIDInit /ProcSet findresource begin 12 dict begin begincmap\n" +
			"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
			"/CMapName /TestUnicode def /CMapType 2 def\n" +
			"1 begincodespacerange <00> <FF> endcodespacerange\n" +
			"2 beginbfchar <41> <4E2D> <42> <" + last + "> endbfchar\n" +
			"endcmap CMapName currentdict /CMap defineresource pop\nend\nend" //nolint:dupword // PostScript 需依次关闭 CMap 外层的两个字典。
		stream := func(value string) string {
			return "<< /Length " + strconv.Itoa(len(value)) + " >>\nstream\n" + value + "\nendstream"
		}
		return writeStructureObjects(t, []string{
			"<< /Type /Catalog /Pages 2 0 R >>",
			"<< /Type /Pages /Kids [4 0 R] /Count 1 >>",
			"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /ToUnicode 6 0 R >>",
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 240 180] /Resources << /Font << /F1 3 0 R >> >> /Contents 5 0 R >>",
			stream(content), stream(cmap),
		})
	}
	a, b := write("6587"), write("5143")
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Backend: "pdfium", MaxTextBytes: 6})
	if err != nil {
		t.Fatal(err)
	}
	if report.Inputs[0].Pages[0].Text != "中文" || report.Inputs[1].Pages[0].Text != "中元" {
		t.Fatal("PDFium 没有使用 ToUnicode 映射提取中文")
	}
	if !report.Comparisons[0].Pages[0].TextChanged || len(report.Comparisons[0].Pages[0].TextRegions) == 0 {
		t.Fatal("中文字符变化没有生成文字差异和位置")
	}
}

func TestPDFBackendOptionsRejectUnknownValue(t *testing.T) {
	if _, err := NormalizePDFOptions(PDFOptions{Backend: "native"}); !errors.Is(err, errPDFOptions) {
		t.Fatalf("未知 PDF 后端没有被拒绝: %v", err)
	}
	options, err := NormalizePDFOptions(PDFOptions{})
	if err != nil || options.Backend != "poppler" {
		t.Fatalf("默认 PDF 后端不是 Poppler: %+v %v", options, err)
	}
}
