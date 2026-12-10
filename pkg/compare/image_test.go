package compare

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	webpcodec "github.com/zc310/ofd/internal/media/webp"
)

func testImageFile(t *testing.T, name string, img image.Image) string {
	t.Helper()
	var data bytes.Buffer
	var err error
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		err = jpeg.Encode(&data, img, &jpeg.Options{Quality: 100})
	case ".webp":
		err = webpcodec.Encode(&data, img)
	default:
		err = png.Encode(&data, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImagePairFindsOriginalPixelChangesWithoutPDFTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	before := image.NewRGBA(image.Rect(0, 0, 32, 24))
	after := image.NewRGBA(before.Bounds())
	after.SetRGBA(2, 3, color.RGBA{A: 255})
	after.SetRGBA(20, 18, color.RGBA{A: 255})
	a, b := testImageFile(t, "before.PNG", before), testImageFile(t, "after.png", after)
	report, err := DocumentPair(t.Context(), a, b, &DocumentPairOptions{PDFBackend: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	c := report.Comparisons[0]
	p := c.Pages[0]
	if report.Image == nil || report.PDF != nil || report.HasPackageComparison() || report.HasTextComparison() ||
		report.Options.DPI != 0 || c.Equal || c.PagesEqual || p.TextChanged || p.SizeChanged {
		t.Fatal("图片报告误用了文档规则")
	}
	if p.Visual.ChangedPixels != 2 || p.Visual.RegionCount != 2 || p.Visual.Width != 32 || p.Visual.Height != 24 ||
		p.Visual.Bounds != [4]int{2, 3, 21, 19} {
		t.Fatalf("原始像素差异不正确：%+v", p.Visual)
	}
	if report.Inputs[0].Pages[0].PixelWidth != 32 || report.Inputs[0].Pages[0].Width != 0 ||
		report.Inputs[0].SHA256 == "" || report.Environment.Renderers["Image"] == "" {
		t.Fatal("图片报告缺少原始尺寸、快照摘要或解码器环境")
	}
}

func TestImagePairFilteringAllRegionsPreservesDifferenceVerdict(t *testing.T) {
	before := image.NewRGBA(image.Rect(0, 0, 100, 100))
	after := image.NewRGBA(before.Bounds())
	for i := range 100 {
		after.SetRGBA(i, i, color.RGBA{A: 255})
	}
	report, err := DocumentPair(t.Context(), testImageFile(t, "a.png", before), testImageFile(t, "b.png", after),
		&DocumentPairOptions{MinRegionPixels: 2, MinRegionDensity: .05})
	if err != nil {
		t.Fatal(err)
	}
	c := report.Comparisons[0]
	v := c.Pages[0].Visual
	if c.Equal || c.PagesEqual || c.Pages[0].Status != "modified" ||
		v.ChangedPixels != 100 || v.Ratio != .01 || v.Bounds != [4]int{0, 0, 100, 100} ||
		v.RegionCount != 0 || len(v.Regions) != 0 || v.IgnoredRegionPixels != 100 || v.DiffPNG == "" ||
		report.Options.MinRegionPixels != 2 || report.Options.MinRegionDensity != .05 {
		t.Fatalf("全部差异框被过滤后改变了画面结论或实际条件：%+v，%+v", c, report.Options)
	}
	for _, format := range []string{"json", "text", "markdown", "html"} {
		var output bytes.Buffer
		if err := WriteReport(&output, report, format); err != nil {
			t.Fatalf("全部差异框被过滤后不能导出 %s：%v", format, err)
		}
		if format == "html" && !strings.Contains(output.String(), "5.000%") {
			t.Fatal("HTML 未保存实际密度条件")
		}
	}
}

func TestImagePairComparesDecodedVisualsAcrossPNGAndJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetRGBA(x, y, color.RGBA{A: 255})
		}
	}
	report, err := DocumentPair(t.Context(), testImageFile(t, "a.png", img), testImageFile(t, "b.JPEG", img), nil)
	if err != nil {
		t.Fatal(err)
	}
	visual := report.Comparisons[0].Pages[0].Visual
	if !report.Comparisons[0].Equal || !report.CrossFormat || report.Inputs[1].Format != "jpeg" ||
		report.Inputs[0].SHA256 == report.Inputs[1].SHA256 || visual.BeforePNG == "" || visual.DiffPNG != "" {
		t.Fatal("编码变化影响了画面相同判定，或相同图片缺少预览")
	}
}

func TestImagePairCompositesTransparencyOnWhiteForComparisonAndPreview(t *testing.T) {
	before := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	before.SetNRGBA(0, 0, color.NRGBA{R: 255})
	before.SetNRGBA(1, 0, color.NRGBA{R: 255, A: 128})
	after := image.NewNRGBA(before.Bounds())
	after.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	after.SetNRGBA(1, 0, color.NRGBA{R: 255, G: 127, B: 127, A: 255})
	report, err := DocumentPair(t.Context(), testImageFile(t, "alpha.png", before), testImageFile(t, "white.png", after), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal {
		t.Fatal("透明像素没有按白底合成后比较")
	}
	uri := report.Comparisons[0].Pages[0].Visual.BeforePNG
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(img.At(0, 0)); got != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Fatalf("预览没有保存白底画面：%v", got)
	}
}

func TestImagePairCountsSizeChangesWithoutResizing(t *testing.T) {
	report, err := DocumentPair(t.Context(),
		testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 2, 2))),
		testImageFile(t, "b.png", image.NewRGBA(image.Rect(0, 0, 3, 2))), nil)
	if err != nil {
		t.Fatal(err)
	}
	p := report.Comparisons[0].Pages[0]
	if report.Comparisons[0].Equal || !p.SizeChanged || p.Visual.ChangedPixels != 2 || p.Visual.TotalPixels != 6 {
		t.Fatalf("尺寸差异被缩放或遗漏：%+v", p)
	}
}

func TestImagePairUsesSnapshotsAndCleansUpAfterSuccessFailureAndCancellation(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	a := testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 2, 2)))
	b := testImageFile(t, "b.png", image.NewRGBA(image.Rect(0, 0, 2, 2)))
	progress := func(p PDFProgress) {
		if p.Stage == "compare" {
			if err := os.WriteFile(b, []byte("原件已被覆盖"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	report, err := DocumentPair(t.Context(), a, b, &DocumentPairOptions{OnProgress: progress})
	if err != nil || !report.Comparisons[0].Equal {
		t.Fatalf("比较重新读取了原件：%v", err)
	}
	if _, err := DocumentPair(t.Context(), a, b, nil); err == nil {
		t.Fatal("没有报告损坏的图片")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err = DocumentPair(ctx, a, a, &DocumentPairOptions{OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误不可识别：%v", err)
	}
	entries, err := os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("图片快照未清理：%v %v", entries, err)
	}
}

func TestImagePairEnforcesBudgetsAndRejectsUnsupportedEncodings(t *testing.T) {
	a := testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 2, 2)))
	for _, options := range []Options{
		{MaxPagePixels: 3}, {MaxTotalPixels: 7}, {MaxPreviewBytes: 1}, {MaxReportBytes: 1},
	} {
		if _, err := imagePair(t.Context(), []string{a, a}, options); err == nil {
			t.Fatalf("没有执行资源预算：%+v", options)
		}
	}
	var data bytes.Buffer
	if err := gif.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := DocumentPair(t.Context(), a, a, nil); !errors.Is(err, errImageInput) {
		t.Fatalf("扩展名为 PNG 的其他格式没有拒绝：%v", err)
	}
}

func TestImageReportExportsOnlyApplicableChecks(t *testing.T) {
	a := testImageFile(t, "a.png", image.NewRGBA(image.Rect(0, 0, 4, 3)))
	b := testImageFile(t, "b.png", image.NewRGBA(image.Rect(0, 0, 5, 3)))
	report, err := DocumentPair(t.Context(), a, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"zh-Hans", "zh-Hant", "en"} {
		report.Options.Language = language
		for _, format := range []string{"html", "text", "markdown", "json"} {
			var output bytes.Buffer
			if err := WriteReport(&output, report, format); err != nil {
				t.Fatal(err)
			}
			if format != "html" {
				continue
			}
			html := output.String()
			for _, unwanted := range []string{`class="text-diff"`, `data-view="text"`, `class="page-map-editor"`,
				`class="ignore-editor"`, `class="file-list"`, `class="pdf-structure"`, `0 DPI`} {
				if strings.Contains(html, unwanted) {
					t.Errorf("图片 HTML 出现不适用的内容：%s", unwanted)
				}
			}
			if !strings.Contains(html, "4 × 3 px") || !strings.Contains(html, "data:image/png;base64,") {
				t.Fatal("图片 HTML 缺少原始尺寸或预览")
			}
		}
	}
}
