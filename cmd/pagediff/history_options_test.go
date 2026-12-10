//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/compare"
)

func TestHistoryKeepsDifferentSelectionsAndDeletesOnlyOneTask(t *testing.T) {
	dir := historyTestDir(t)
	paths := [2]string{"/baseline.pdf", "/target.pdf"}
	now := time.Now().UTC().Truncate(time.Second)
	whole := historyEntry{Paths: paths, Time: now, Options: &historyOptions{Mode: "all", DPI: 144}}
	ranges := historyEntry{Paths: paths, Time: now, Options: &historyOptions{Mode: "ranges", Pages: [2]string{"1-5", "2-6"}, DPI: 96}}
	pairs := historyEntry{Paths: paths, Time: now, Options: &historyOptions{Mode: "pairs", Pairs: "2:3", DPI: 72}}
	// 保留旧数据的缺失标记，不能将其当成已记录整篇条件的新任务。
	legacy := historyEntry{Paths: paths, Time: now}
	data, err := json.Marshal([]historyEntry{legacy})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "history.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []historyEntry{whole, ranges, pairs} {
		if err := recordHistory(entry); err != nil {
			t.Fatal(err)
		}
	}
	ranges.Time = now.Add(time.Hour)
	if err := recordHistory(ranges); err != nil {
		t.Fatal(err)
	}
	entries, err := loadHistory()
	if err != nil || len(entries) != 4 || entries[0].identity() != ranges.identity() ||
		!entries[0].Time.Equal(ranges.Time) || entries[3].Options != nil {
		t.Fatal("不同条件被覆盖、相同条件未更新时间或旧记录被错误补全", entries, err)
	}
	entries, err = removeHistory(pairs)
	if err != nil || len(entries) != 3 || entries[0].identity() != ranges.identity() ||
		entries[1].identity() != whole.identity() || entries[2].Options != nil {
		t.Fatal("删除任务移除了同一文件的其他条件", entries, err)
	}
}

func TestHistoryCapturesPublishedSelectionAndRestoresWithoutCurrentDrafts(t *testing.T) {
	w := documentSettingsWindow(t)
	d := &w.session
	original, err := d.completedHistory(w.reportID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if original.Options.Mode != "pairs" || original.Options.Pairs != "2:1" || original.Options.DPI != 72 ||
		original.Options.PDFBackend != "" || original.Options.TextEncodings != [2]string{} {
		t.Fatal("没有只保存成功比较实际使用的条件", original.Options)
	}
	if err := d.editDocumentOptions(documentComparisonOptions{mode: "ranges", pages: [2]string{"9-", "2"}, dpi: 144}); err == nil {
		t.Fatal("无效草稿被接受")
	}
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	again, err := d.completedHistory(w.reportID, time.Now())
	if err != nil || again.identity() != original.identity() {
		t.Fatal("历史条件混入了待比较草稿或无关后端", again.Options, err)
	}
	report := d.report
	if err := d.restoreHistory(original); err != nil || d.report != report ||
		d.documentOptions() != (documentComparisonOptions{mode: "pairs", pairs: "2:1", dpi: 72}) || !d.reportMatchesInputs() {
		t.Fatal("恢复页对没有保留旧报告或沿用了当前草稿", err)
	}
	if id, err := d.compare(t.Context(), nil); err != nil || id == w.reportID ||
		d.report.PageSelection.Pairs != "2:1" || len(d.report.Comparisons[0].Pages) != 1 {
		t.Fatal("重新比较没有按原来的局部条件运行", err)
	}
	if err := d.editDocumentOptions(documentComparisonOptions{mode: "ranges", pages: [2]string{"2,1", "3,2"}, dpi: 96}); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := d.completedHistory(id, time.Now())
	if err != nil || entry.Options.Pages != [2]string{"1-2", "2-3"} || entry.Options.DPI != 96 {
		t.Fatal("历史没有保存规范化后的实际范围", entry.Options, err)
	}
	if err := d.restoreHistory(entry); err != nil || !d.reportMatchesInputs() {
		t.Fatal("恢复相同的规范化范围使旧结果被标为过期", err)
	}
	// 文件更新后缺页必须报错，不得改为整篇；取消也不能发布或记录新结果。
	entry.Options.Pages[0] = "4"
	if err := d.restoreHistory(entry); err != nil {
		t.Fatal(err)
	}
	report = d.report
	if _, err := d.compare(t.Context(), nil); !errors.Is(err, compare.ErrDocumentSelection) || d.report != report {
		t.Fatal("缺页被静默扩大范围或覆盖了旧报告", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) || d.report != report {
		t.Fatal("取消的历史重比覆盖旧报告或丢失取消错误", err)
	}
}

func TestHistoryRestoresTextBackendEncodingRulesAndPageScope(t *testing.T) {
	for _, format := range []string{"ofd", "pdf"} {
		t.Run(format, func(t *testing.T) {
			d, _ := mixedTextDesktop(t, format)
			defaults, err := d.completedHistory(d.id, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if err := d.restoreHistory(defaults); err != nil || !d.reportMatchesInputs() {
				t.Fatal("恢复相同的默认规则使旧结果被标为过期", err)
			}
			if err := d.setTextEncodings([2]string{"utf-8", "utf-16be"}); err != nil {
				t.Fatal(err)
			}
			if err := d.setTextComparisonOptions("strict", "1"); err != nil {
				t.Fatal(err)
			}
			id, err := d.compare(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := d.completedHistory(id, time.Now())
			if err != nil || entry.Options.TextMode != "strict" || entry.Options.TextPages != "1" ||
				entry.Options.TextEncodings != [2]string{"utf-8", ""} || entry.Options.DPI != 0 {
				t.Fatal("文字任务没有保存实际编码、规则和范围", entry.Options, err)
			}
			if (entry.Options.PDFBackend == "pdfium") != (format == "pdf") {
				t.Fatal("文字任务后端不适用或没有保存", entry.Options)
			}
			restored := &Desktop{pdfBackend: "poppler", textComparison: textComparisonOptions{mode: "content", pages: "9"}}
			if err := restored.restoreHistory(entry); err != nil {
				t.Fatal(err)
			}
			if restored.TextComparisonOptions() != (textComparisonOptions{mode: "strict", pages: "1"}) ||
				restored.TextEncodings() != [2]string{"utf-8", "auto"} {
				t.Fatal("恢复文字任务沿用了当前选项")
			}
			if _, err := restored.compare(t.Context(), nil); err != nil ||
				restored.report.Text.Mode != "strict" || restored.report.Text.DocumentPages != "1" {
				t.Fatal("文字任务未按原条件重比", err)
			}
		})
	}
}

func TestHistoryRestoreFailureKeepsSessionAndLegacyClearsUnrelatedSettings(t *testing.T) {
	w := documentSettingsWindow(t)
	d := &w.session
	entry, err := d.completedHistory(w.reportID, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before, report := d.paths, d.report
	missing := entry
	missing.Paths[0] = filepath.Join(t.TempDir(), "missing.ofd")
	if err := d.restoreHistory(missing); !errors.Is(err, os.ErrNotExist) ||
		d.paths != before || d.report != report || d.documentOptions().pairs != "2:1" {
		t.Fatal("文件缺失时改动了原会话", err)
	}
	invalid := entry
	invalid.Options = &historyOptions{Mode: "pairs", Pairs: "1:2,1:3", DPI: 72}
	if err := d.restoreHistory(invalid); err == nil || d.paths != before || d.report != report {
		t.Fatal("无效历史条件改动了会话", err)
	}
	d.busy = true
	if err := d.restoreHistory(entry); !errors.Is(err, errBusy) {
		t.Fatal("比较中仍能恢复任务", err)
	}
	d.busy = false
	legacy := entry
	legacy.Options = nil
	if err := d.restoreHistory(legacy); err != nil ||
		d.documentOptions() != (documentComparisonOptions{mode: "all", dpi: 144}) ||
		d.TextEncodings() != [2]string{"auto", "auto"} || d.TextComparisonOptions() != (textComparisonOptions{}) ||
		d.report != report {
		t.Fatal("旧记录沿用了当前局部条件或丢失旧报告", err)
	}
}

func TestHistoryAdjustAndLegacyReviewWaitForStartInAllCompactLanguages(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Setenv("MYGO_LOCALE", locale)
		for _, dark := range []bool{false, true} {
			for _, legacy := range []bool{false, true} {
				w := documentSettingsWindow(t)
				entry, err := w.session.completedHistory(w.reportID, time.Now())
				if err != nil {
					t.Fatal(err)
				}
				if legacy {
					entry.Options = nil
				}
				report := w.review.report
				w.showHistory.Set(true)
				w.historyEntries = []historyEntry{entry}
				tester := ui.NewTester(w.draw, 780, 480)
				tester.SetDark(dark)
				if !tester.HasText(entry.summary()) {
					t.Fatal("任务列表缺少条件摘要", locale, tester.Texts())
				}
				action := tr("historyAdjust")
				if legacy {
					action = tr("historyReview")
					if _, ok := tester.Find(tr("historyRepeat")); ok {
						t.Fatal("旧记录不应提供直接重新比较")
					}
				}
				if err := tester.Click(action); err != nil {
					t.Fatal(err)
				}
				if w.showHistory.Get() || !w.showDocumentSettings.Get() || !w.reviewHistory || w.cancel != nil ||
					w.session.busy || w.review.report != report || w.reportID == 0 {
					t.Fatal("调整历史任务时自动开始或丢失旧报告")
				}
				if legacy && !tester.HasText(tr("historyLegacyNote")) {
					t.Fatal("旧记录没有提示确认默认条件", tester.Texts())
				}
				start, ok := tester.Find(tr("compare"))
				if !ok || start.Y < 0 || start.Y+start.H > 480 {
					t.Fatal("紧凑设置中无法显式开始", locale, start)
				}
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
				if w.showDocumentSettings.Get() || w.reviewHistory || w.cancel != nil || w.review.report != report {
					t.Fatal("关闭历史设置自动比较或未清理状态")
				}
			}
		}
	}
}

func TestHistoryImageTasksRestoreOnlyApplicableSettings(t *testing.T) {
	d, id := imageDesktop(t)
	entry, err := d.completedHistory(id, time.Now())
	if err != nil || *entry.Options != (historyOptions{MinRegionPixels: 1, MinRegionDensity: .05}) {
		t.Fatal("原始图片任务保存了无关的文档条件", entry.Options, err)
	}
	document := filepath.Join(t.TempDir(), "page.pdf")
	if err := os.WriteFile(document, testutil.MinimalPDF(nil, 72, 72), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	if err := d.setFiles(1, []string{document}); err != nil {
		t.Fatal(err)
	}
	if err := d.setImageDocumentOptions(1, 72); err != nil {
		t.Fatal(err)
	}
	id, err = d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	entry, err = d.completedHistory(id, time.Now())
	if err != nil || entry.Options.DocumentPage != 1 || entry.Options.DPI != 72 || entry.Options.PDFBackend != "pdfium" {
		t.Fatal("图片与文档任务缺少页码、DPI 或后端", entry.Options, err)
	}
	restored := &Desktop{}
	if err := restored.restoreHistory(entry); err != nil ||
		restored.imageDocumentOptions() != (imageDocumentOptions{page: 1, dpi: 72}) || restored.PDFBackend() != "pdfium" {
		t.Fatal("没有恢复图片与文档的比较条件", err)
	}
	if _, err := restored.compare(t.Context(), nil); err != nil || restored.report.Options.DPI != 72 {
		t.Fatal("图片与文档任务未按原条件重比", err)
	}
}

func TestHistoryTextSettingsReviewKeepsPreviousReportAndWaitsForStart(t *testing.T) {
	d, id := mixedTextDesktop(t, "ofd")
	entry, err := d.completedHistory(id, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, locale := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Setenv("MYGO_LOCALE", locale)
		for _, dark := range []bool{false, true} {
			w, _ := windowWithPreviousPair(t)
			report := w.review.report
			w.openHistory(entry, true)
			tester := ui.NewTester(w.draw, 780, 480)
			tester.SetDark(dark)
			if !w.showHistorySettings.Get() || w.cancel != nil || w.review.report != report ||
				!tester.HasText(tr("textMode")) || !tester.HasText(tr("textDocumentPages")) {
				t.Fatal("文字任务调整没有打开条件确认或丢失旧报告", locale, tester.Texts())
			}
			if err := tester.Click(tr("close")); err != nil {
				t.Fatal(err)
			}
			if w.showHistorySettings.Get() || w.reviewHistory || w.cancel != nil || w.review.report != report {
				t.Fatal("关闭文字设置自动比较或未清理状态")
			}
		}
	}
}
