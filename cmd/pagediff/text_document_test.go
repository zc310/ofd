//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/compare"
	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/font/gofont/goregular"
)

func mixedTextDesktop(t *testing.T, format string) (*Desktop, uint64) {
	t.Helper()
	dir := t.TempDir()
	text := filepath.Join(dir, "reference.txt")
	if err := os.WriteFile(text, []byte("The contract is valid.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "document."+format)
	var data []byte
	if format == "pdf" {
		data = testutil.MinimalPDF([]byte("BT /F1 12 Tf 12 50 Td (The contract) Tj 0 -18 Td (is valid.) Tj ET"), 240, 180)
	} else {
		doc := creator.Document{ID: "text-ui", PageSize: creator.PageSize{Width: 100, Height: 80},
			Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}}}
		for _, line := range []string{"The contract", "is valid."} {
			doc.Pages = append(doc.Pages, creator.Page{Items: []creator.Item{
				creator.Text{X: 5, Y: 5, Width: 90, Height: 5, Font: "Go", Size: 3, Value: line},
			}})
		}
		var err error
		data, err = creator.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	d := &Desktop{}
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	if err := d.setFiles(0, []string{text, path}); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return d, id
}

func TestTextDocumentSessionKeepsPendingRulesAndInvalidPageDraftApartFromPublishedReport(t *testing.T) {
	d, id := mixedTextDesktop(t, "ofd")
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || report.Text.Mode != "content" || !d.reportMatchesInputs() {
		t.Fatal("混合文字比较没有默认使用内容模式")
	}
	// 文档一侧的 TXT 编码没有意义，不应使旧报告失效。
	if err := d.setTextEncodings([2]string{"auto", "utf-16be"}); err != nil || !d.reportMatchesInputs() {
		t.Fatal("无关文档编码使报告失效", err)
	}
	if err := d.editTextPages("2-"); err == nil || d.reportMatchesInputs() {
		t.Fatal("无效页码草稿没有保留为待比较条件")
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("无效页码草稿静默使用了旧范围")
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("无效重比覆盖了已发布报告", err)
	}
	if err := d.setTextComparisonOptions("strict", ""); err != nil || d.reportMatchesInputs() {
		t.Fatal("切换规则没有标为待比较", err)
	}
	newID, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	strict, err := d.result(newID)
	if err != nil || strict.Comparisons[0].Equal || strict.Text.Mode != "strict" {
		t.Fatal("严格模式没有比较实际折行", err)
	}
	if err := d.setTextComparisonOptions("content", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.Swap(); err != nil {
		t.Fatal(err)
	}
	newID, err = d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	swapped, err := d.result(newID)
	if err != nil || !swapped.Comparisons[0].Equal || swapped.Text.DocumentInput != 1 {
		t.Fatal("交换两侧未正确应用编码和文档来源", err)
	}
	if err := d.save(newID, filepath.Join(t.TempDir(), "mixed.html")); err != nil {
		t.Fatal(err)
	}
}

func TestTextDocumentNativeReviewShowsPagesRulesAndRawTextInCompactThemes(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, locale := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Setenv("MYGO_LOCALE", locale)
		for _, format := range []string{"ofd", "pdf"} {
			d, id := mixedTextDesktop(t, format)
			report, err := d.result(id)
			if err != nil {
				t.Fatal(err)
			}
			for _, dark := range []bool{false, true} {
				w := newWindow()
				w.reportID, w.status = id, msg("completed")
				w.session.paths, w.session.reportPaths = d.paths, d.paths
				w.session.report, w.session.id = report, id
				w.session.pdfBackend, w.session.reportBackend = "pdfium", "pdfium"
				w.review.setReport(report, false)
				tester := ui.NewTester(w.draw, 780, 480)
				tester.SetDark(dark)
				if !tester.HasText(tr("textsEqual")) || !tester.HasText(tr("textContentMode")) ||
					!tester.HasText(tr("textDocumentPages")) || tester.HasText(tr("targetEncoding")) ||
					tester.HasText(tr("renderDPI")) || tester.HasText("Poppler") != (format == "pdf") {
					t.Fatal("混合文字视图的规则、范围或后端控件错误", tester.Texts())
				}
				body, ok := tester.Find(tr("textReview"))
				if !ok || body.H < 140 || body.Y+body.H > 480 {
					t.Fatalf("混合文字紧凑窗口没有保留可用高度：%s %+v", format, body)
				}
				pages := "1"
				if format == "ofd" {
					pages = "1,2"
				}
				if !tester.HasText(tr("sourcePages", "pages", pages)) {
					t.Fatal("正文没有来源页码", tester.Texts())
				}
				if err := tester.Click(tr("showRawText")); err != nil || !w.review.textRaw.Get() {
					t.Fatal("没有切换到原始提取文字", err)
				}
				if err := tester.Click(tr("showRawText")); err != nil || w.review.textRaw.Get() {
					t.Fatal("没有返回规范化正文", err)
				}
				if err := tester.Click(tr("textStrictMode")); err != nil {
					t.Fatal(err)
				}
				if w.session.reportMatchesInputs() || w.review.report != report || w.cancel != nil {
					t.Fatal("切换文本规则自动重比、丢失旧报告或没有标记待比较")
				}
			}
		}
	}
}

func TestTextDocumentCommandValidatesOptionsForActualInputSides(t *testing.T) {
	for _, args := range [][]string{
		{"--text-mode", "unknown", "a.txt", "b.pdf"},
		{"--text-mode", "content", "a.pdf", "b.ofd"},
		{"--text-pages", "0", "a.txt", "b.pdf"},
		{"--text-pages", "1", "a.txt", "b.txt"},
		{"--encoding-after", "utf-8", "a.txt", "b.pdf"},
		{"--text-pages", "1"},
	} {
		var out, diagnostics bytes.Buffer
		code := command(args, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
			t.Fatal("无效混合文字选项打开了窗口")
			return nil
		})
		if code != 2 || diagnostics.Len() == 0 || out.Len() != 0 {
			t.Fatal("无效混合文字选项没有返回用法错误")
		}
	}
	var out, diagnostics bytes.Buffer
	code := command([]string{"--text-mode", "strict", "--text-pages", "2-3", "--encoding-after", "gb18030", "a.pdf", "b.txt"},
		&out, &diagnostics, func(_ []string, selected compare.DocumentPairOptions) error {
			if selected.TextMode != "strict" || selected.TextPages != "2-3" || selected.TextEncodings[1] != "gb18030" {
				t.Fatal("混合文字选项没有传递")
			}
			return nil
		})
	if code != 0 || diagnostics.Len() != 0 {
		t.Fatal("有效混合文字选项启动失败")
	}
}
