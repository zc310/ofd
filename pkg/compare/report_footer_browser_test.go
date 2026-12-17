package compare

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/chromedp/chromedp"
)

func TestHTMLGeneratorFooterIsVisibleOfflineAtNarrowWidths(t *testing.T) {
	if testing.Short() {
		t.Skip("短测试跳过浏览器交互")
	}
	textReport, err := DocumentPair(t.Context(),
		testTextFile(t, "before.txt", []byte("before\n")),
		testTextFile(t, "after.txt", []byte("after\n")), nil)
	if err != nil {
		t.Fatal(err)
	}
	documentReport := &Report{
		Baseline: 1, Inputs: []Input{{Name: "before.ofd"}, {Name: "after.ofd"}},
		Comparisons: []Comparison{{Target: 2}},
	}
	for _, test := range []struct {
		name   string
		report *Report
	}{{"文档", documentReport}, {"文本", textReport}} {
		t.Run(test.name, func(t *testing.T) {
			test.report.Options.Language = "en"
			var output bytes.Buffer
			if err := WriteHTMLReport(&output, test.report, HTMLReportOptions{
				GeneratorName: "PageDiff", GeneratorVersion: "v1.2.3",
				GeneratorURL: "https://github.com/zc310/ofd",
			}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "report.html")
			if err := os.WriteFile(path, output.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx := openPDFIgnoreTestBrowser(t, path)
			for _, width := range []int{360, 780, 1280} {
				if err := chromedp.Do(ctx, chromedp.EmulateViewport(int64(width), 900)); err != nil {
					t.Fatal(err)
				}
				ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
					const footer = document.querySelector('footer');
					const source = footer?.querySelector('.report-generator');
					const link = source?.querySelector('a');
					if (!source || !link || !source.textContent.includes('Exported by PageDiff v1.2.3') ||
						link.href !== 'https://github.com/zc310/ofd' || getComputedStyle(source).display === 'none')
						return false;
					source.scrollIntoView();
					const rect = source.getBoundingClientRect();
					return rect.width > 0 && rect.height > 0 && rect.left >= 0 &&
						rect.right <= innerWidth && document.documentElement.scrollWidth <= innerWidth;
				})()`))
				if err != nil || !ok {
					t.Fatalf("宽度 %d 的离线页脚不可见或溢出：%v %v", width, ok, err)
				}
			}
		})
	}
}
