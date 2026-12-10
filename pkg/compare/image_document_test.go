package compare

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func testImageDocumentOFD(t *testing.T) string {
	t.Helper()
	data, err := creator.Marshal(creator.Document{ID: "image-document",
		PageSize: creator.PageSize{Width: 25.4, Height: 25.4}, Pages: []creator.Page{{}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "two-pages.ofd")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImageDocumentComparesSelectedOFDPageInBothDirections(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ofd := testImageDocumentOFD(t)
	png := testImageFile(t, "page.png", image.NewRGBA(image.Rect(0, 0, 72, 72)))
	for _, pair := range [][2]string{{png, ofd}, {ofd, png}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{DocumentPage: 2, DPI: 72})
		if err != nil {
			t.Fatal(err)
		}
		document := report.Image.DocumentInput - 1
		page := report.Comparisons[0].Pages[0]
		if report.Image.DocumentPage != 2 || report.PDF != nil || !report.CrossFormat ||
			!report.Comparisons[0].Equal || report.HasTextComparison() || report.HasPackageComparison() ||
			page.TextChanged || page.Moved || page.SizeChanged || page.Visual.BeforePNG == "" {
			t.Fatalf("混合比较误用了文档文字、结构或页序规则：%+v", page)
		}
		input := report.Inputs[document]
		if input.Pages[0].Selected || !input.Pages[1].Selected || input.Pages[1].PixelWidth != 72 ||
			input.Pages[1].Text != "" || len(input.Files) != 0 ||
			(document == 0 && (page.Before != 2 || page.After != 1)) ||
			(document == 1 && (page.Before != 1 || page.After != 2)) {
			t.Fatal("混合报告没有保留原始页码、所选页或实际像素尺寸")
		}
		for _, format := range []string{"text", "markdown", "json", "html"} {
			var output bytes.Buffer
			if err := WriteReport(&output, report, format); err != nil {
				t.Fatal(err)
			}
		}
	}
	report, err := DocumentPair(t.Context(), png, ofd, &DocumentPairOptions{DPI: 144})
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparisons[0].Equal || !report.Comparisons[0].Pages[0].SizeChanged ||
		report.Inputs[1].Pages[0].PixelWidth != 144 || report.Inputs[0].Pages[0].PixelWidth != 72 {
		t.Fatal("渲染 DPI 没有影响文档，或缩放了图片")
	}
}

func TestImageDocumentRegionFiltersPreserveRawPixelsInBothDirections(t *testing.T) {
	ofd := testImageDocumentOFD(t)
	img := image.NewRGBA(image.Rect(0, 0, 72, 72))
	for i := range 72 {
		img.SetRGBA(i, i, color.RGBA{A: 255})
	}
	png := testImageFile(t, "sparse.png", img)
	for _, pair := range [][2]string{{png, ofd}, {ofd, png}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{
			DPI: 72, DocumentPage: 2, MinRegionPixels: 2, MinRegionDensity: .05,
		})
		if err != nil {
			t.Fatal(err)
		}
		c := report.Comparisons[0]
		v := c.Pages[0].Visual
		if c.Equal || c.PagesEqual || v.ChangedPixels != 72 || v.IgnoredRegionPixels != 72 ||
			v.RegionCount != 0 || len(v.Regions) != 0 ||
			report.Options.MinRegionPixels != 2 || report.Options.MinRegionDensity != .05 {
			t.Fatalf("图片与文档的区域过滤丢失条件或改变了原始差异：%+v，%+v", c, report.Options)
		}
	}
}

func TestImageDocumentPDFUsesRenderOnlyAndPreservesRotatedCropSize(t *testing.T) {
	render, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("未安装 pdftoppm")
	}
	// Unix 用隔离 PATH 证明不依赖 pdftotext；Windows 保留工具的 DLL 搜索环境，
	// 并通过报告中的实际工具清单验证没有调用文字工具。
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		if err := os.Symlink(render, filepath.Join(dir, "pdftoppm")); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
	}
	pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Unselected text")},
		pdfTestPage{rotation: 90})
	png := testImageFile(t, "crop.png", image.NewRGBA(image.Rect(0, 0, 144, 216)))
	for _, pair := range [][2]string{{png, pdf}, {pdf, png}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{DocumentPage: 2, DPI: 72})
		if err != nil {
			t.Fatal(err)
		}
		if !report.Comparisons[0].Equal || report.PDF == nil || report.PDF.Backend != "poppler" ||
			report.PDF.Tools["pdftotext"] != "" || report.PDF.TextNormalization != "not_applicable" {
			t.Fatal("混合 PDF 比较进行了文字提取或丢失了实际后端")
		}
		doc := report.Inputs[report.Image.DocumentInput-1].Pages[1]
		if doc.Rotation != 90 || doc.PixelWidth != 144 || doc.PixelHeight != 216 || doc.Text != "" {
			t.Fatalf("旋转后的 CropBox 或实际像素尺寸不正确：%+v", doc)
		}
		assertImageDocumentHTML(t, report)
	}
	report, err := DocumentPair(t.Context(), png, pdf, &DocumentPairOptions{DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparisons[0].Equal || report.Comparisons[0].Pages[0].TextChanged ||
		report.Inputs[1].Pages[0].Text != "" || report.Comparisons[0].Pages[0].Visual.ChangedPixels == 0 {
		t.Fatal("混合比较把文档文字作为检查项，或漏掉了变化画面")
	}
	assertImageDocumentHTML(t, report)
}

func TestImageDocumentPDFiumNeedsNoExternalTools(t *testing.T) {
	pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Not extracted")}, pdfTestPage{})
	picture := testImageFile(t, "crop.WEBP", image.NewRGBA(image.Rect(0, 0, 216, 144)))
	t.Setenv("PATH", t.TempDir())
	for _, pair := range [][2]string{{pdf, picture}, {picture, pdf}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1],
			&DocumentPairOptions{DocumentPage: 2, DPI: 72, PDFBackend: "pdfium"})
		if err != nil {
			t.Fatal(err)
		}
		if !report.Comparisons[0].Equal || report.PDF.Backend != "pdfium" ||
			report.Environment.Renderers["PDF"] == "" || report.Environment.Renderers["OFD"] != "" {
			t.Fatal("PDFium 混合比较缺少画面结果或记录了错误渲染器")
		}
		assertImageDocumentHTML(t, report)
	}
}

func assertImageDocumentHTML(t *testing.T, report *Report) {
	t.Helper()
	for _, language := range []string{"en", "zh-Hans", "zh-Hant"} {
		report.Options.Language = language
		var output bytes.Buffer
		if err := WriteReport(&output, report, "html"); err != nil {
			t.Fatal(err)
		}
		html := output.String()
		if strings.Count(html, `class="pdf-verdict"`) != 1 || !strings.Contains(html, `class="image-document-settings"`) ||
			!strings.Contains(html, "72 DPI") || strings.Contains(html, "0 × 0 px") {
			t.Fatal("混合 HTML 没有唯一画面结论、实际尺寸或所用条件")
		}
		for _, unexpected := range []string{`class="text-diff"`, `data-view="text"`, `class="file-list"`,
			`class="page-map-editor"`, `class="ignore-editor"`, `class="pdf-structure"`, `class="text-region-map`} {
			if strings.Contains(html, unexpected) {
				t.Errorf("混合报告包含未执行的检查：%s", unexpected)
			}
		}
	}
}

func TestImageDocumentRejectsInvalidSettingsOrMissingPageAndKeepsCancellation(t *testing.T) {
	for _, selected := range []DocumentPairOptions{
		{DocumentPage: -1}, {DocumentPage: 10001}, {DPI: 9}, {DPI: 301}, {DPI: math.NaN()}, {DPI: math.Inf(1)},
	} {
		_, err := DocumentPair(t.Context(), "a.png", "b.ofd", &selected)
		if !errors.Is(err, errImageDocumentOptions) {
			t.Fatalf("参数错误没有在读取文件前返回：%+v %v", selected, err)
		}
	}
	ofd := testImageDocumentOFD(t)
	png := testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 72, 72)))
	if _, err := DocumentPair(t.Context(), png, ofd, &DocumentPairOptions{DocumentPage: 3}); err == nil {
		t.Fatal("超出页数时没有报错")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := DocumentPair(ctx, ofd, png, &DocumentPairOptions{DPI: 72, OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误不可识别：%v", err)
	}
}

func TestImageDocumentUsesSnapshotsAndReleasesBothInputs(t *testing.T) {
	ofd := testImageDocumentOFD(t)
	png := testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 72, 72)))
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	report, err := DocumentPair(t.Context(), ofd, png, &DocumentPairOptions{DPI: 72, OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			for _, path := range []string{ofd, png} {
				if err := os.WriteFile(path, []byte("原件已更新"), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}})
	if err != nil || !report.Comparisons[0].Equal {
		t.Fatalf("混合比较重新读取了原件：%v", err)
	}
	// 文档快照已打开、另一侧图片失败时也应释放文档与字体资源。
	if _, err := DocumentPair(t.Context(), testImageDocumentOFD(t), png, nil); err == nil {
		t.Fatal("混合比较没有拒绝损坏的图片")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("混合比较遗留了快照：%v %v", entries, err)
	}
}
