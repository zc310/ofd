//go:build (linux && !android) || darwin || windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	messages "github.com/zc310/ofd/internal/localization/compare"
)

func TestLanguageChangePreservesReportPositionModeAndFilters(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	w, _ := windowWithPreviousPair(t)
	w.review.choosePage(1)
	w.review.picture.init()
	w.review.picture.mode = 1
	w.review.picture.zoom = 2.5
	w.review.picture.region = 1
	w.review.changedOnly = true
	w.review.fileStatus = "moved"
	w.review.fileQuery = "a.xml"
	w.inputsReady()
	report := w.review.report
	tester := ui.NewTester(w.draw, 1180, 860)
	if !tester.HasText("重新比较") {
		t.Fatal("初始中文界面缺少重新比较按钮")
	}
	t.Setenv("MYGO_LOCALE", "en")
	tester.Frame()
	if !tester.HasText("Compare again") || !tester.HasText("Next difference") ||
		!tester.HasText("Files are ready. Click “Compare again”.") {
		t.Fatal("语言变化后界面或状态提示未更新", tester.Texts())
	}
	if w.review.report != report || w.reportID != 1 || w.cancel != nil ||
		w.review.page != 1 || w.review.picture.mode != 1 || w.review.picture.zoom != 2.5 ||
		w.review.picture.region != 1 || !w.review.changedOnly || w.review.fileStatus != "moved" ||
		w.review.fileQuery != "a.xml" {
		t.Fatal("切换语言改动了比较数据或审阅状态")
	}
	w.review.section = reportFiles
	tester.Frame()
	if len(w.review.filteredFiles()) != 1 || !tester.HasText("Moved") {
		t.Fatal("英文模式的内部文件筛选失效")
	}
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	tester.Frame()
	if len(w.review.filteredFiles()) != 1 || !tester.HasText("移动") {
		t.Fatal("切回中文后文件筛选丢失")
	}
}

func TestExportLanguageUsesSharedMessagesWithoutMutatingReport(t *testing.T) {
	w, _ := windowWithPreviousPair(t)
	originalLanguage := w.review.report.Options.Language
	for _, language := range []string{"en", "zh-Hans", "en"} {
		path := filepath.Join(t.TempDir(), "report.html")
		if err := w.session.saveLanguage(1, path, language); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"nextDifference", "changedOnly", "xmlFields", "modifiedFiles", "pdfStructure"} {
			if !strings.Contains(string(data), messages.Text(language, id)) {
				t.Errorf("%s 导出缺少共用消息 %s", language, id)
			}
		}
		if w.review.report.Options.Language != originalLanguage {
			t.Fatal("导出语言写回了已发布报告")
		}
	}
}
