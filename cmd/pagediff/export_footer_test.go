//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	messages "github.com/zc310/ofd/internal/localization/compare"
	"github.com/zc310/ofd/internal/version"
)

func TestExportFooterIdentifiesPageDiffInAllReportTypesAndLanguages(t *testing.T) {
	tests := []struct {
		name       string
		newDesktop func(*testing.T) (*Desktop, uint64)
		note       string
	}{
		{"文档", func(t *testing.T) (*Desktop, uint64) {
			t.Helper()
			w, _ := windowWithPreviousPair(t)
			return &w.session, w.reportID
		}, "ofdFooter"},
		{"图片", imageDesktop, "imageComparisonNote"},
		{"文本", textDesktop, ""},
	}
	languages := []struct {
		tag    string
		prefix string
		suffix string
	}{
		{"zh-Hans", "由 ", " 导出"},
		{"zh-Hant", "由 ", " 匯出"},
		{"en", "Exported by ", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			d, id := test.newDesktop(t)
			report, err := d.result(id)
			if err != nil {
				t.Fatal(err)
			}
			original, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			for _, language := range languages {
				t.Run(language.tag, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "report.html")
					if err := d.saveLanguage(id, path, language.tag); err != nil {
						t.Fatal(err)
					}
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					before, footer, found := strings.Cut(string(data), "<footer>")
					footer, _, closed := strings.Cut(footer, "</footer>")
					want := language.prefix + "PageDiff v" + version.Version + language.suffix
					if !found || !closed || !strings.Contains(footer, want) ||
						!strings.Contains(footer, `<a href="https://github.com/zc310/ofd">https://github.com/zc310/ofd</a>`) ||
						strings.Contains(before, `class="report-generator"`) {
						t.Fatalf("页脚缺少导出来源或项目链接：%s", footer)
					}
					if test.note != "" && !strings.Contains(footer, messages.Text(language.tag, test.note)) {
						t.Fatal("页脚丢失已有的比较范围说明")
					}
				})
			}
			after, err := json.Marshal(report)
			if err != nil || !bytes.Equal(original, after) {
				t.Fatal("导出来源或语言修改了已发布报告", err)
			}
		})
	}
}
