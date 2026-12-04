package compare

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/chromedp/chromedp"
)

func TestEnglishHTMLTranslatesReportWithoutChangingDocumentText(t *testing.T) {
	text := "中文原文 <script>用户内容</script>"
	report := &Report{
		Baseline: 1, Options: Options{Language: "en"},
		Inputs: []Input{
			{Name: "基准.ofd", Pages: []Page{{Number: 1, Selected: true, Text: text}}},
			{Name: "目标.ofd", Pages: []Page{{Number: 1, Selected: true, Text: text}}},
		},
		Comparisons: []Comparison{{Target: 2, Pages: []PageChange{{Before: 1, After: 1, Status: "modified", Match: PageMatchInfo{Method: "sequence"}}}}},
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	for _, value := range []string{`lang="en"`, "OFD comparison report", "Next difference", "Changed pages only", "Sequence fallback", "基准.ofd", "中文原文 &lt;script&gt;用户内容&lt;/script&gt;"} {
		if !strings.Contains(html, value) {
			t.Errorf("英文报告缺少 %q", value)
		}
	}
	if strings.Contains(html, "<script>用户内容") || strings.Contains(html, "下一处差异") {
		t.Fatal("英文报告存在未转义原文或遗漏翻译")
	}
	// 清空用户内容后，模板与脚本不应残留中文界面文案。
	report.Inputs[0].Name, report.Inputs[1].Name = "before.ofd", "after.ofd"
	report.Inputs[0].Pages[0].Text, report.Inputs[1].Pages[0].Text = "", ""
	output.Reset()
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	// 源码中的中文注释不属于用户界面。
	source := regexp.MustCompile(`(?m)//[^\n]*|/\*[\s\S]*?\*/`).ReplaceAllString(output.String(), "")
	for line := range strings.SplitSeq(source, "\n") {
		for _, r := range line {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("英文 HTML 残留中文文案：%s", line)
			}
		}
	}
}

func TestTraditionalChineseHTMLKeepsLanguageAndOriginalText(t *testing.T) {
	text := "中文原文 <script>用户内容</script>"
	a, b := testOFD(t, text), testOFD(t, text)
	report, err := Files(t.Context(), []string{a, b}, Options{Language: "zh-TW"})
	if err != nil {
		t.Fatal(err)
	}
	if report.Options.Language != "zh-Hant" {
		t.Fatal("比较时繁体语言被默认值覆盖", report.Options.Language)
	}
	report.Inputs[0].Name = "用户的文档.ofd"
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`lang="zh-Hant"`, "OFD 對比報告", "下一處差異", "內部檔案",
		"用户的文档.ofd", "中文原文 &lt;script&gt;用户内容&lt;/script&gt;", "參數已複製，重新執行對比後生效。"} {
		if !strings.Contains(output.String(), value) {
			t.Errorf("繁体报告缺少 %q", value)
		}
	}
	if strings.Contains(output.String(), "<script>用户内容") || strings.Contains(output.String(), "下一处差异") ||
		report.Inputs[0].Pages[0].Text != text {
		t.Fatal("繁体报告未正确翻译、转义或改动了原文")
	}
}

func TestTraditionalChineseOfflineHTMLLocalizesInteractiveMessages(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	report := &Report{
		Baseline: 1, Options: Options{Language: "zh-HK"},
		Inputs: []Input{
			{Name: "before.ofd", Files: []File{{Path: "a.xml", SHA256: "old"}}, Pages: []Page{{Number: 1, Selected: true}}},
			{Name: "after.ofd", Files: []File{{Path: "a.xml", SHA256: "new"}}, Pages: []Page{{Number: 1, Selected: true}}},
		},
		Comparisons: []Comparison{{Target: 2, Pages: []PageChange{{Before: 1, After: 1, Status: "modified"}}}},
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "traditional.html")
	if err := os.WriteFile(path, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := openPDFIgnoreTestBrowser(t, path)
	_, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		const assert = (ok, text) => { if (!ok) throw Error(text); };
		assert(document.documentElement.lang === 'zh-Hant', '報告語言');
		assert(document.querySelector('.file-count').textContent === '顯示 1 / 1 個檔案', '檔案數量');
		const editor = document.querySelector('.page-map-editor');
		editor.open = true;
		editor.dispatchEvent(new Event('toggle'));
		assert(editor.querySelector('.page-map-count').textContent === '1 / 1 頁已指定對應', '配對數量');
		const input = editor.querySelector('.page-map-after');
		input.value = '999';
		input.dispatchEvent(new Event('input', {bubbles: true}));
		assert(editor.querySelector('.page-map-row-error').textContent === '該目標頁不在本報告的選頁範圍內', '配對錯誤');
		editor.querySelector('.page-map-clear').click();
		assert(editor.querySelector('.page-map-message').textContent.includes('未指定對應，重新執行時全部自動配對。'), '清空提示');
		const hostile = '<img src=x onerror=alert(1)>$&';
		assert(reportMessage('jsCropFailed', {error: hostile}) === '局部圖像載入失敗：' + hostile, '原始診斷');
		return true;
	})()`))
	if err != nil {
		t.Fatal(err)
	}
}

func TestEnglishHTMLExplainsMissingVisualCoverageWithoutChangingDiagnostics(t *testing.T) {
	baseline := Input{Name: "before.pdf", Pages: []Page{{Number: 1, Selected: true}}}
	target := Input{Name: "after.pdf", Pages: []Page{{Number: 2, Selected: true}}}
	warnings := pdfCoverageWarnings(baseline, target, PDFOptions{Structure: true})
	report := &Report{
		Baseline: 1, Options: Options{Language: "en"},
		PDF:         &PDFSettings{Profile: "regression", Structure: true},
		Inputs:      []Input{baseline, target},
		Comparisons: []Comparison{{Target: 2, CoverageWarnings: warnings}},
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"Visuals were not checked", "Baseline", "Target", "no comparable text", "no OCR was performed"} {
		if !strings.Contains(output.String(), value) {
			t.Errorf("英文报告缺少覆盖范围说明 %q", value)
		}
	}
	if strings.Contains(output.String(), "无可比较文字") || report.Comparisons[0].CoverageWarnings[0] != warnings[0] {
		t.Fatal("覆盖范围提示未翻译或原始诊断被修改")
	}
}

func TestEnglishOfflineHTMLLocalizesInteractiveMessages(t *testing.T) {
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
	report := &Report{
		Baseline: 1, Options: Options{Language: "en"},
		Inputs: []Input{
			{Name: "before.ofd", Files: []File{{Path: "a.xml", SHA256: "old"}}, Pages: []Page{{Number: 1, Selected: true}}},
			{Name: "after.ofd", Files: []File{{Path: "a.xml", SHA256: "new"}}, Pages: []Page{{Number: 1, Selected: true}}},
		},
		Comparisons: []Comparison{{Target: 2, Pages: []PageChange{{Before: 1, After: 1, Status: "modified"}}}},
	}
	var output bytes.Buffer
	if err := WriteReport(&output, report, "html"); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "english.html")
	if err := os.WriteFile(filename, output.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	options := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome), chromedp.NoSandbox, chromedp.Flag("disable-dev-shm-usage", true))
	allocator, stop := chromedp.NewExecAllocator(t.Context(), options...)
	defer stop()
	ctx, cancel := chromedp.NewContext(allocator)
	defer cancel()
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	if _, err := chromedp.Run(ctx, chromedp.Navigate((&url.URL{Scheme: "file", Path: filename}).String())); err != nil {
		t.Fatal(err)
	}
	_, err = chromedp.Run(ctx,
		chromedp.Evaluate[bool](`(() => {
			const assert = (ok, text) => { if (!ok) throw Error(text); };
			assert(document.documentElement.lang === 'en', 'report language');
			assert(document.querySelector('.file-count').textContent === 'Showing 1 / 1 files', 'file count');
			const editor = document.querySelector('.page-map-editor');
			editor.open = true;
			editor.dispatchEvent(new Event('toggle'));
			assert(editor.querySelector('.page-map-count').textContent === 'Mapped pages: 1 / 1', 'mapping count');
			const input = editor.querySelector('.page-map-after');
			input.value = '999';
			input.dispatchEvent(new Event('input', {bubbles: true}));
			assert(editor.querySelector('.page-map-row-error').textContent.includes('outside'), 'mapping error');
			editor.querySelector('.page-map-clear').click();
			assert(editor.querySelector('.page-map-message').textContent.includes('No mappings specified'), 'clear message');
			const hostile = '<img src=x onerror=alert(1)>$&';
			assert(reportMessage('jsCropFailed', {error: hostile}) === 'Could not load region images: ' + hostile, 'literal argument');
			return true;
		})()`),
	)
	if err != nil {
		t.Fatal(err)
	}
}
