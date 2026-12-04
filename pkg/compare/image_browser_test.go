package compare

import (
	"bytes"
	"context"
	"image"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestImageOfflineReportNavigatesCropsAndOverlaysWithoutDocumentViews(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		chrome, err = exec.LookPath("chromium")
	}
	if err != nil {
		t.Skip("未安装 Chrome 或 Chromium")
	}
	report, err := DocumentPair(t.Context(),
		testImageFile(t, "before.webp", image.NewRGBA(image.Rect(0, 0, 16, 16))),
		testImageFile(t, "after.png", image.NewRGBA(image.Rect(0, 0, 24, 16))), nil)
	if err != nil {
		t.Fatal(err)
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "image.html")
	if err := os.WriteFile(path, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.Flag("disable-dev-shm-usage", true))
	alloc, stop := chromedp.NewExecAllocator(t.Context(), opts...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	_, err = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: path}).String()))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
		const page=document.querySelector('.page');
		if (!page || page.classList.contains('hidden') ||
		    page.querySelector('[data-view="text"], .text-diff, .pdf-structure') ||
		    document.querySelector('.page-map-editor, .ignore-editor, .file-list')) return false;
		document.getElementById('next').click();
		document.querySelector('.overlay-view').open=true;
		return document.title==='Image comparison report';
	})()`))
	if err != nil || !ok {
		t.Fatalf("图片离线报告缺少初始画面或包含文档视图：%v %v", ok, err)
	}
	ok, err = chromedp.Run(ctx, chromedp.Poll[bool](`(()=>{
		const page=document.querySelector('.page');
		const crop=page.querySelector('.region-view canvas');
		const overlay=page.querySelector('.overlay');
		const images=overlay.querySelectorAll('img');
		return crop.width>0 && crop.height>0 &&
		    page.querySelector('.region-position').textContent==='Pixel bounds [16, 0, 24, 16]' &&
		    overlay.style.aspectRatio==='24 / 16' &&
		    parseFloat(images[0].style.width)>66 && parseFloat(images[0].style.width)<67 &&
		    images[1].style.width==='100%' &&
		    page.querySelector('.visual-panel').hidden===false;
	})()`))
	if err != nil || !ok {
		t.Fatalf("图片差异导航、裁图或原始比例叠加失败：%v %v", ok, err)
	}
	// 即使变化区域被展示过滤，差异导航也应保留图片画面。
	ok, err = chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
		document.querySelectorAll('.region-button').forEach(button=>button.remove());
		document.getElementById('previous').click();
		return !document.querySelector('.visual-panel').hidden;
	})()`))
	if err != nil || !ok {
		t.Fatalf("没有展示区域时导航隐藏了图片画面：%v %v", ok, err)
	}
}

func TestImageDocumentOfflineReportPreservesPageDPIAndVisualNavigation(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		chrome, err = exec.LookPath("chromium")
	}
	if err != nil {
		t.Skip("未安装 Chrome 或 Chromium")
	}
	pdf := writePDFTest(t, pdfTestPage{}, pdfTestPage{})
	picture := testImageFile(t, "page.png", image.NewRGBA(image.Rect(0, 0, 16, 16)))
	report, err := DocumentPair(t.Context(), pdf, picture,
		&DocumentPairOptions{PDFBackend: "pdfium", DocumentPage: 2, DPI: 72})
	if err != nil {
		t.Fatal(err)
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mixed.html")
	if err := os.WriteFile(path, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.Flag("disable-dev-shm-usage", true))
	alloc, stop := chromedp.NewExecAllocator(t.Context(), opts...)
	defer stop()
	ctx, cancel := chromedp.NewContext(alloc)
	defer cancel()
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	_, err = chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: path}).String()))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
		const settings=document.querySelector('.image-document-settings');
		if (!settings.textContent.includes('Document page: 2') || !settings.textContent.includes('72 DPI') ||
		    document.querySelectorAll('.pdf-verdict').length!==1 ||
		    document.querySelector('.pdf-verdict h2').textContent!=='Image differences found' ||
		    document.querySelector('.text-diff, .pdf-structure, .text-region-map, .ignore-editor, .file-list')) return false;
		document.getElementById('next').click();
		document.querySelector('.overlay-view').open=true;
		return document.title==='Image and document visual comparison report';
	})()`))
	if err != nil || !ok {
		t.Fatalf("混合 HTML 的比较条件、结论或检查范围不正确：%v %v", ok, err)
	}
	ok, err = chromedp.Run(ctx, chromedp.Poll[bool](`(()=>{
		const overlay=document.querySelector('.overlay');
		const crop=document.querySelector('.region-view canvas');
		const images=overlay.querySelectorAll('img');
		return crop.width>0 && crop.height>0 && overlay.style.aspectRatio==='216 / 144' &&
		    images[0].naturalWidth===216 && images[1].naturalWidth===16 &&
		    !document.querySelector('.visual-panel').hidden &&
		    document.querySelector('.image-inputs').textContent.includes('216 × 144 px');
	})()`))
	if err != nil || !ok {
		t.Fatalf("混合 HTML 的局部导航或原始像素叠加失败：%v %v", ok, err)
	}
}
