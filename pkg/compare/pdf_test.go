package compare

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

type pdfTestPage struct {
	content  string
	rotation int
}

func requirePoppler(t *testing.T) {
	t.Helper()
	for _, name := range []string{"pdftotext", "pdftoppm"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("缺少 PDF 比较测试依赖 %s: %v", name, err)
		}
	}
}

func pdfTextContent(text string) string {
	return fmt.Sprintf("BT /F1 12 Tf 24 90 Td (%s) Tj ET", text)
}

func writePDFTest(t *testing.T, pages ...pdfTestPage) string {
	t.Helper()
	objects := make([]string, 0, 3+2*len(pages))
	objects = append(objects, "<< /Type /Catalog /Pages 2 0 R >>", "", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	kids := make([]string, 0, len(pages))
	for _, page := range pages {
		number := len(objects) + 1
		kids = append(kids, fmt.Sprintf("%d 0 R", number))
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 240 180] /CropBox [12 18 228 162] /Rotate %d /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", page.rotation, number+1),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(page.content), page.content))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages))
	return writeStructureObjects(t, objects)
}

func writeStructureObjects(t *testing.T, objects []string) string {
	return writeStructureObjectsWithInfo(t, objects, "")
}

func writeStructureObjectsWithInfo(t *testing.T, objects []string, trailer string) string {
	t.Helper()
	var data bytes.Buffer
	data.WriteString("%PDF-1.4\n")
	offsets := make([]int, 1, 1+len(objects))
	for i, object := range objects {
		offsets = append(offsets, data.Len())
		fmt.Fprintf(&data, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := data.Len()
	fmt.Fprintf(&data, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&data, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&data, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), trailer, xref)
	filename := filepath.Join(t.TempDir(), "input.pdf")
	if err := os.WriteFile(filename, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestPDFInspectionWithoutPDFInfoReadsInheritedRotationAndMetadata(t *testing.T) {
	requirePoppler(t)
	if runtime.GOOS == "windows" {
		t.Skip("隔离 PATH 的测试使用符号链接")
	}
	dir := t.TempDir()
	for _, name := range []string{"pdftotext", "pdftoppm"} {
		executable, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(executable, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	pdf := writeStructureObjectsWithInfo(t, []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 /MediaBox [0 0 240 180] /Rotate 90 >>",
		"<< /Type /Page /Parent 2 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Rotate 180 >>",
		"<< /Title <FEFF4E2D6587> /Author (Author) /Subject (Subject) /Creator (Creator) >>",
	}, "/Info 5 0 R")
	report, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{Visual: true})
	if err != nil {
		t.Fatal(err)
	}
	input := report.Inputs[0]
	if len(input.Pages) != 2 || input.Pages[0].Rotation != 90 || input.Pages[1].Rotation != 180 {
		t.Fatalf("页面继承或覆盖的旋转角度错误: %+v", input.Pages)
	}
	if len(input.Metadata) != 1 || input.Metadata[0].Title != "中文" || input.Metadata[0].Author != "Author" ||
		input.Metadata[0].Subject != "Subject" || input.Metadata[0].Creator != "Creator" {
		t.Fatalf("文档元数据错误: %+v", input.Metadata)
	}
	if _, ok := report.PDF.Tools["pdfinfo"]; ok {
		t.Fatal("报告记录了未运行的 pdfinfo")
	}
}

func TestPDFInspectionRejectsEncryptedDocuments(t *testing.T) {
	requirePoppler(t)
	input := writePDFTest(t, pdfTestPage{content: pdfTextContent("test")})
	for _, password := range []string{"", "secret"} {
		t.Run(fmt.Sprintf("user_password_%t", password != ""), func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "encrypted.pdf")
			conf := model.NewAESConfiguration(password, "owner-secret", 256)
			if err := api.EncryptFile(t.Context(), input, output, conf); err != nil {
				t.Fatal(err)
			}
			_, err := PDFFiles(t.Context(), []string{output, output}, PDFOptions{})
			if !errors.Is(err, errPDFInput) || !strings.Contains(err.Error(), "不支持加密 PDF") {
				t.Fatalf("未明确拒绝加密文档: %v", err)
			}
		})
	}
}

func TestPDFByteChangesDoNotOverridePageEquality(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100.00")})
	data, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(t.TempDir(), "repacked.pdf")
	if err := os.WriteFile(b, append(data, []byte("\n% rewritten metadata\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || report.Inputs[0].SHA256 == report.Inputs[1].SHA256 || report.PDF.Tools["pdftotext"] == "" {
		t.Fatalf("文件追溯与页面相同判定混淆: %+v", report)
	}
	for _, format := range []string{"html", "json", "text", "markdown"} {
		var output bytes.Buffer
		if err := WriteReport(&output, report, format); err != nil {
			t.Fatal(err)
		}
		if format != "json" && !strings.Contains(output.String(), "PDF 对比报告") {
			t.Fatal("PDF 报告标题错误")
		}
		if format == "html" && (strings.Contains(output.String(), "<h3>目录结构") || strings.Contains(output.String(), "内部文件与资源差异")) {
			t.Fatal("PDF 报告混入包内文件比较")
		}
	}
}

func TestPDFDecimalPointChangeSurvivesVisualToleranceAndHasLocations(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100.00")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 10000")})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true, PixelTolerance: 255})
	if err != nil {
		t.Fatal(err)
	}
	change := report.Comparisons[0].Pages[0]
	if report.Comparisons[0].Equal || !change.TextChanged || len(change.TextRegions) == 0 || change.Visual.ChangedPixels != 0 || change.Visual.BeforePNG == "" {
		t.Fatalf("文字变化被视觉容差掩盖或无法定位: %+v", change)
	}
	for _, region := range change.TextRegions {
		if region.Side != "before" || region.Bounds[2] <= region.Bounds[0] || region.Bounds[3] <= region.Bounds[1] {
			t.Fatalf("小数点应定位到基准数字词: %+v", region)
		}
	}
}

func TestPDFReviewMatchesInsertedPagesAndRegressionUsesSequence(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("alpha")}, pdfTestPage{content: pdfTextContent("beta")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("alpha")}, pdfTestPage{content: pdfTextContent("inserted")}, pdfTestPage{content: pdfTextContent("beta")})
	for _, profile := range []string{"review", "regression"} {
		report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Profile: profile})
		if err != nil {
			t.Fatal(err)
		}
		change := report.Comparisons[0]
		if change.Summary.PagesAdded != 1 || change.Equal {
			t.Fatalf("未识别新增页: %+v", change)
		}
		if profile == "review" && (change.Pages[1].After != 3 || change.Pages[1].Match.Method != "text") {
			t.Fatalf("审阅未配对插页后的原页面: %+v", change.Pages)
		}
		if profile == "regression" && (change.Pages[1].After != 2 || !change.Pages[1].TextChanged || change.Pages[1].Match.Method != "number") {
			t.Fatalf("回归没有严格检查页序: %+v", change.Pages)
		}
	}
}

func TestPDFReviewNormalizesWrappingAndRegressionKeepsLineBoundaries(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("alpha beta")})
	// 使用正常行距模拟段内换行，避免被版面分析识别为两个独立段落。
	b := writePDFTest(t, pdfTestPage{content: "BT /F1 12 Tf 24 90 Td (alpha) Tj 0 -14 Td (beta) Tj ET"})
	for _, profile := range []string{"review", "regression"} {
		report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Profile: profile})
		if err != nil {
			t.Fatal(err)
		}
		if report.Comparisons[0].Equal != (profile == "review") {
			t.Fatalf("%s 换行处理不符合模式规则: %q → %q", profile, report.Inputs[0].Pages[0].Text, report.Inputs[1].Pages[0].Text)
		}
	}
}

func TestPDFCropAndRotationMatchRasterDimensions(t *testing.T) {
	requirePoppler(t)
	for _, rotation := range []int{0, 90, 180, 270} {
		t.Run(strconv.Itoa(rotation), func(t *testing.T) {
			a := writePDFTest(t, pdfTestPage{content: pdfTextContent("rotated"), rotation: rotation})
			report, err := PDFFiles(t.Context(), []string{a, a}, PDFOptions{Visual: true, DPI: 72})
			if err != nil {
				t.Fatal(err)
			}
			page := report.Inputs[0].Pages[0]
			width, height := 216, 144
			if rotation == 90 || rotation == 270 {
				width, height = height, width
			}
			visual := report.Comparisons[0].Pages[0].Visual
			if !report.Comparisons[0].Equal || visual.Width != width || visual.Height != height || math.Abs(page.Width-float64(width)*25.4/72) > 1e-8 || page.Rotation != rotation {
				t.Fatalf("旋转或 CropBox 尺寸不一致: %+v %+v", page, visual)
			}
		})
	}
	a, b := writePDFTest(t, pdfTestPage{}), writePDFTest(t, pdfTestPage{rotation: 180})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true})
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparisons[0].Equal || !report.Comparisons[0].Pages[0].SizeChanged {
		t.Fatal("空白页旋转变化未被识别")
	}
}

func TestPDFIgnoreRegionsFilterBothTextAndPixels(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 200")})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{
		Visual: true, IgnoreRegions: []IgnoreRegion{{Width: 100, Height: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || report.Inputs[0].Pages[0].Text != "" || report.Comparisons[0].Pages[0].Visual.ChangedPixels != 0 {
		t.Fatal("忽略区域没有同时应用于文字和画面")
	}
	report, err = PDFFiles(t.Context(), []string{a, b}, PDFOptions{
		Visual: true, IgnoreRegions: []IgnoreRegion{{Page: 2, Width: 100, Height: 100}},
	})
	if err != nil || report.Comparisons[0].Equal {
		t.Fatal("仅指定其他页的忽略区域影响了当前页面", err)
	}
}

func TestPDFPagesWithoutTextStillCompareGraphics(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: "0 0 0 rg 30 30 20 20 re f"})
	b := writePDFTest(t, pdfTestPage{content: "1 0 0 rg 30 30 20 20 re f"})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true})
	if err != nil {
		t.Fatal(err)
	}
	change := report.Comparisons[0].Pages[0]
	if report.Comparisons[0].Equal || change.TextChanged || change.Visual.ChangedPixels == 0 || change.Visual.RegionCount == 0 {
		t.Fatal("没有文字层的页面未检查图形")
	}
	if len(report.Comparisons[0].CoverageWarnings) != 0 {
		t.Fatal("启用画面比较后仍提示画面未检查")
	}
	report, err = PDFFiles(t.Context(), []string{a, b}, PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || len(report.Comparisons[0].CoverageWarnings) != 3 {
		t.Fatal("文字模式未保留当前规则的判定及两侧无文字页面提示")
	}
	for _, format := range []string{"html", "json", "text", "markdown"} {
		var output bytes.Buffer
		if err := WriteReport(&output, report, format); err != nil {
			t.Fatal(err)
		}
		for _, required := range []string{"未检查画面", "第 1 页无可比较文字", "未执行 OCR"} {
			if !strings.Contains(output.String(), required) {
				t.Fatalf("%s 报告缺少比较范围说明 %q", format, required)
			}
		}
	}
}

func TestPDFCoverageWarningsOnlyIncludeSelectedPagesAndDescribeIgnoredText(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{}, pdfTestPage{content: pdfTextContent("text")})
	report, err := PDFFiles(t.Context(), []string{a, a}, PDFOptions{Pages: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Comparisons[0].CoverageWarnings) != 1 {
		t.Fatal("未选中的空白页影响了比较范围说明")
	}
	report, err = PDFFiles(t.Context(), []string{a, a}, PDFOptions{
		Pages: "2", IgnoreRegions: []IgnoreRegion{{Width: 100, Height: 100}},
	})
	if err != nil {
		t.Fatal(err)
	}
	warnings := strings.Join(report.Comparisons[0].CoverageWarnings, "\n")
	if !strings.Contains(warnings, "第 2 页无可比较文字（按当前忽略规则）") || strings.Contains(warnings, "第 1 页") {
		t.Fatal("忽略文字后的说明未保留原始选中页码", warnings)
	}
}

func TestPDFProgressUsesOriginalPathsAndPageNumbersAndSupportsCancellation(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{}, pdfTestPage{content: pdfTextContent("before")})
	b := writePDFTest(t, pdfTestPage{}, pdfTestPage{content: pdfTextContent("after")})
	var events []PDFProgress
	_, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{
		Visual: true, Pages: "2",
		OnProgress: func(event PDFProgress) { events = append(events, event) },
	})
	if err != nil {
		t.Fatal(err)
	}
	stages := map[string]bool{}
	for _, event := range events {
		stages[event.Stage] = true
		if event.Stage != "tools" && event.Path != a && event.Path != b {
			t.Fatalf("进度泄露快照路径或未保留原始路径: %+v", event)
		}
		if event.Stage == "text" || event.Stage == "render" || event.Stage == "compare" {
			if event.Page != 2 || event.Pages != 2 {
				t.Fatalf("选页后进度未保留原始页码: %+v", event)
			}
		}
	}
	for _, stage := range []string{"tools", "snapshot", "inspect", "text", "compare", "render"} {
		if !stages[stage] {
			t.Fatalf("缺少进度阶段 %s", stage)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dir := t.TempDir()
	_, err = PDFFiles(ctx, []string{a, b}, PDFOptions{
		TempDir: dir,
		OnProgress: func(event PDFProgress) {
			if event.Stage == "text" {
				cancel()
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("处理期间的取消错误不可识别: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("处理中取消后遗留快照: %v %v", entries, err)
	}
}

func TestPDFPageSelectionAndFailuresCleanSnapshots(t *testing.T) {
	requirePoppler(t)
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("before")}, pdfTestPage{content: pdfTextContent("same")})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("after")}, pdfTestPage{content: pdfTextContent("same")})
	dir := t.TempDir()
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Pages: "2", TempDir: dir})
	if err != nil || !report.Comparisons[0].Equal || report.Inputs[0].Pages[0].Text != "" {
		t.Fatal("选页范围没有限制比较内容", err)
	}
	cases := []PDFOptions{
		{MaxInputBytes: 10}, {MaxPages: 1}, {MaxTextBytes: 20},
		{Pages: "9"},
		{MaxReportBytes: 10},
		{Visual: true, MaxPagePixels: 10},
		{Visual: true, MaxTotalPixels: 10},
		{Visual: true, MaxPreviewBytes: 10},
	}
	for i, options := range cases {
		options.TempDir = dir
		if _, err := PDFFiles(t.Context(), []string{a, b}, options); err == nil {
			t.Fatalf("限制 %d 没有生效: %+v", i, options)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			t.Fatalf("失败后遗留快照: %v %v", entries, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := PDFFiles(ctx, []string{a, b}, PDFOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误不可识别: %v", err)
	}
}

func TestPDFOptionsRejectInvalidRulesBeforeOpeningInputs(t *testing.T) {
	cases := []PDFOptions{
		{Profile: "unknown"}, {DPI: math.NaN()},
		{PixelTolerance: 256}, {MaxTextBytes: -1}, {MaxPages: 10001},
		{Profile: "regression", PageMap: "1:1"},
		{IgnoreRegions: []IgnoreRegion{{X: math.Inf(1), Width: 1, Height: 1}}},
		{IgnoreRegions: []IgnoreRegion{{Width: 0, Height: 1}}},
	}
	for _, options := range cases {
		if _, err := NormalizePDFOptions(options); err == nil {
			t.Fatalf("未拒绝无效规则: %+v", options)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := PDFFiles(t.Context(), []string{"a.pdf", "b.pdf"}, PDFOptions{}); err == nil || !strings.Contains(err.Error(), "Poppler") {
		t.Fatalf("工具缺失没有给出安装说明: %v", err)
	}
}

func TestPDFReviewJoinsChineseWrappedTextAndPreservesParagraphsAndLocations(t *testing.T) {
	options, err := NormalizePDFOptions(PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s := &pdfSnapshot{options: options, words: map[int][]pdfWord{}, rotations: map[int]int{}}
	page, err := s.pageFromBBox(t.Context(), 1, pdfBBoxPage{
		Width: 200, Height: 100,
		Blocks: []pdfBBoxBlock{
			{Lines: []pdfBBoxLine{
				{Words: []pdfBBoxWord{{Text: "技术服务", XMax: 40, YMax: 10}}},
				{Words: []pdfBBoxWord{{Text: "合同金额", YMin: 12, XMax: 40, YMax: 22}, {Text: "100.00", XMin: 42, YMin: 12, XMax: 80, YMax: 22}}},
			}},
			{Lines: []pdfBBoxLine{{Words: []pdfBBoxWord{{Text: "付款条款", YMin: 30, XMax: 40, YMax: 40}}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if page.Text != "技术服务合同金额 100.00\n\n付款条款" {
		t.Fatalf("中文跨行或段落边界错误: %q", page.Text)
	}
	// 数字词的字符偏移按 Unicode 计算，不受中文 UTF-8 字节数或新增段落分隔影响。
	word := s.words[1][2]
	if got := string([]rune(page.Text)[word.start:word.end]); got != "100.00" {
		t.Fatalf("中文换行归一化后词位置偏移错误: %q", got)
	}
}
