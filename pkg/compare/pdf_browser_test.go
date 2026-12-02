package compare

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestPDFReportNavigatesToStructureOnlyChanges(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	requirePoppler(t)
	makeInput := func(extra string) string {
		return writePDFTest(t, pdfTestPage{content: pdfTextContent("First")}, pdfTestPage{content: pdfTextContent("Second") + extra})
	}
	r, err := PDFFiles(t.Context(), []string{makeInput(""), makeInput(" q Q")}, PDFOptions{Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	var html bytes.Buffer
	if err := WriteReport(&html, r, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "structure.html")
	if err := os.WriteFile(path, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := openPDFIgnoreTestBrowser(t, path)
	if _, err := chromedp.Run(ctx, chromedp.Click("#next")); err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('.page.hidden')!==null && document.querySelector('.page.active .pdf-structure').open && document.querySelector('.page.active .xml-insert').textContent==='q'`))
	if err != nil || !ok {
		t.Fatalf("未打开结构差异页: %v", err)
	}
}

func TestPDFReportLocatesRotatedTextAndSupportsRegionAndPageMapNavigation(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	requirePoppler(t)
	chrome, err := exec.LookPath("google-chrome")
	if err != nil {
		chrome, err = exec.LookPath("chromium")
	}
	if err != nil {
		t.Skip("未安装 Chrome 或 Chromium")
	}
	a := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 100"), rotation: 90})
	b := writePDFTest(t, pdfTestPage{content: pdfTextContent("Amount 200"), rotation: 90})
	report, err := PDFFiles(t.Context(), []string{a, b}, PDFOptions{Visual: true})
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "report.html")
	if err := os.WriteFile(filename, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.Flag("disable-dev-shm-usage", true))
	allocator, stop := chromedp.NewExecAllocator(t.Context(), opts...)
	defer stop()
	ctx, cancel := chromedp.NewContext(allocator)
	defer cancel()
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	if _, err := chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: filename}).String())); err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Poll[bool](`(()=>{
	  if(document.title!=='PDF 对比报告'||document.querySelector('.file-list'))return false;
	  const boxes=[...document.querySelectorAll('.text-region-map rect')];
	  return boxes.length===2&&boxes.every(box=>{
	    const image=box.closest('.diff-map').querySelector('img');
	    const rect=box.getBoundingClientRect(),page=image.getBoundingClientRect();
	    return rect.width>0&&rect.height>0&&rect.left>=page.left&&rect.top>=page.top&&
	      rect.right<=page.right+1&&rect.bottom<=page.bottom+1;
	  });
	})()`))
	if err != nil || !ok {
		t.Fatalf("旋转页文字标记没有落在页面内: %v %v", ok, err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Click("#next")); err != nil {
		t.Fatal(err)
	}
	ok, err = chromedp.Run(ctx, chromedp.Poll[bool](`(()=>{
	  const view=document.querySelector('.region-view');
	  return view.open&&view.querySelector('canvas').width>0&&
	    view.querySelector('.region-position').textContent.startsWith('像素范围');
	})()`))
	if err != nil || !ok {
		t.Fatalf("PDF 差异导航没有打开局部放大: %v %v", ok, err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
	  document.querySelector('.page-map-editor').open=true;return true;
	})()`)); err != nil {
		t.Fatal(err)
	}
	ok, err = chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('.page-map-output').value==='--page-match auto --page-map "1:1"'`))
	if err != nil || !ok {
		t.Fatalf("PDF 页映射编辑器不能导出参数: %v %v", ok, err)
	}
}
