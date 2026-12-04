package compare

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestPlainTextOfflineReportNavigatesFoldsAndCopiesExactSnapshot(t *testing.T) {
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
	before := "\n<script>window.userScriptRan=true</script>\n旧金额100\n" + strings.Repeat("共同文字\n", 20) + "旧结尾\n"
	after := "\n<script>window.userScriptRan=true</script>\n新金额200\n" + strings.Repeat("共同文字\n", 20) + "新结尾"
	report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(before)),
		testTextFile(t, "b.txt", []byte(after)), nil)
	if err != nil {
		t.Fatal(err)
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "text.html")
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
	err = chromedp.Do(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: path}).String()), chromedp.EmulateViewport(780, 480))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
		if (window.userScriptRan || document.title!=='Text comparison report' ||
		    document.querySelectorAll('.text-block.changed').length!==2 ||
		    document.querySelector('.text-fold').open ||
		    !document.querySelector('.delete') || !document.querySelector('.insert') ||
		    document.querySelector('.page-map-editor, .ignore-editor, .visual-panel, .file-list')) return false;
		document.getElementById('next').click();
		if (document.getElementById('position').textContent!=='1 / 2') return false;
		document.getElementById('next').click();
		if (document.getElementById('position').textContent!=='2 / 2') return false;
		document.getElementById('previous').click();
		if (document.getElementById('position').textContent!=='1 / 2') return false;
		document.getElementById('expand').click();
		if (!document.querySelector('.text-fold').open) return false;
		document.getElementById('expand').click();
		return !document.querySelector('.text-fold').open &&
		    document.documentElement.scrollWidth===780 &&
		    document.getElementById('before-0').textContent.startsWith('\n<script>');
	})()`))
	if err != nil || !ok {
		t.Fatalf("文本离线导航、折叠、转义或紧凑布局失败：%v %v", ok, err)
	}
	copied, err := chromedp.Run(ctx, chromedp.Evaluate[string](`(async()=>{
		Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.copiedText=text;}}});
		document.querySelector('[data-copy="before-0"]').click();
		await Promise.resolve();
		return window.copiedText;
	})()`, chromedp.EvalAwaitPromise))
	if err != nil || copied != before {
		t.Fatalf("复制未保留快照全文（含首尾换行）：%v", err)
	}
	copied, err = chromedp.Run(ctx, chromedp.Evaluate[string](`(async()=>{
		navigator.clipboard.writeText=async()=>{throw new Error('denied');};
		document.querySelector('[data-copy="after-0"]').click();
		await Promise.resolve(); await Promise.resolve();
		return document.querySelector('textarea').value;
	})()`, chromedp.EvalAwaitPromise))
	if err != nil || copied != after {
		t.Fatalf("离线剪贴板受限时未提供完整手动复制内容：%v", err)
	}
}
