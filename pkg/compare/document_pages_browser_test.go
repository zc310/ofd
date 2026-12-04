package compare

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestDocumentSelectionHTMLShowsScopeAndNavigatesOriginalPagePairs(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	a, b := testOFD(t, "not selected", "same", "before"), testOFD(t, "same", "after", "not selected")
	report, err := DocumentPair(t.Context(), a, b, &DocumentPairOptions{
		DPI: 72, PageSelection: &DocumentPageSelection{Mode: "pairs", Pairs: "2:1,3:2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "selected.html")
	if err := os.WriteFile(path, html.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := openPDFIgnoreTestBrowser(t, path)
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(()=>{
	  const scope = document.querySelector('.document-page-selection');
	  const pages = Array.from(document.querySelectorAll('.page'));
	  return scope.textContent.includes('2:1,3:2') &&
	    scope.textContent.includes('Compares only text') &&
	    pages.length === 2 && pages[0].dataset.pair === '2-1' &&
	    pages[1].dataset.pair === '3-2' &&
	    !document.querySelector('.page-map-editor') &&
	    !document.querySelector('.pdf-ignore-editor');
	})()`))
	if err != nil || !ok {
		t.Fatal("局部 HTML 缺少范围或包含未选页及不适用的参数编辑器", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Click("#next")); err != nil {
		t.Fatal(err)
	}
	ok, err = chromedp.Run(ctx, chromedp.Poll[bool](`document.querySelector('.page.active')?.dataset.pair === '3-2'`))
	if err != nil || !ok {
		t.Fatal("局部报告差异导航没有保留原始页对", err)
	}
}
