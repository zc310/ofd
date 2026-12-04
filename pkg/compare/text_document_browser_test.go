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

func TestTextDocumentOfflineReportPreservesPagesRawTextAndContentRules(t *testing.T) {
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
	doc := testTextDocumentOFD(t, "not selected", "The contract", "is valid for 200 days.")
	text := testTextFile(t, "reference.txt", []byte("The contract is valid for 100 days.\n"))
	report, err := DocumentPair(t.Context(), text, doc, &DocumentPairOptions{TextPages: "2-3"})
	if err != nil {
		t.Fatal(err)
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mixed-text.html")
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
	if err := chromedp.Do(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: path}).String()), chromedp.EmulateViewport(780, 480)); err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
		if (!document.querySelector('header p').textContent.startsWith('Content comparison') ||
		    !document.body.textContent.includes('Document pages compared: 2-3') ||
		    !document.body.textContent.includes('Compare extracted text only') ||
		    document.querySelectorAll('.text-block.changed').length!==1 ||
		    document.querySelector('.line.after .number').textContent!=='Page 2,3' ||
		    document.querySelector('.visual-panel, .page-map-editor, .ignore-editor, .file-list')) return false;
		document.getElementById('next').click();
		document.querySelector('.raw-text').open=true;
		return document.getElementById('position').textContent==='1 / 1' &&
		    document.querySelectorAll('.raw-text pre')[1].textContent==='The contract\nis valid for 200 days.' &&
		    document.querySelector('.line.after code').textContent==='The contract is valid for 200 days.' &&
		    document.documentElement.scrollWidth===780;
	})()`))
	if err != nil || !ok {
		t.Fatalf("混合文字报告的页码来源、规则、导航或原文查看失败：%v %v", ok, err)
	}
	copied, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(async()=>{
		Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.copied=text;}}});
		document.querySelector('[data-copy="after-0"]').click();
		await Promise.resolve();
		return window.copied;
	})()`, chromedp.EvalAwaitPromise))
	if err != nil || copied != "The contract\nis valid for 200 days." {
		t.Fatal("混合文字复制没有保留原始提取折行", err)
	}
}
