//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
	"github.com/zc310/ofd/pkg/creator"
)

func documentSettingsWindow(t *testing.T) *window {
	t.Helper()
	data, err := creator.Marshal(creator.Document{ID: "page-settings",
		PageSize: creator.PageSize{Width: 25.4, Height: 25.4}, Pages: []creator.Page{{}, {}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "baseline.ofd"), filepath.Join(dir, "target.ofd")}
	for _, path := range paths {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	w := newWindow()
	w.status = msg("completed")
	if err := w.session.setFiles(0, paths); err != nil {
		t.Fatal(err)
	}
	if err := w.session.editDocumentOptions(documentComparisonOptions{mode: "pairs", pairs: "2:1", dpi: 72}); err != nil {
		t.Fatal(err)
	}
	w.reportID, err = w.session.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := w.session.result(w.reportID)
	if err != nil {
		t.Fatal(err)
	}
	w.review.setReport(report, false)
	w.review.choosePage(0)
	return w
}

func TestDocumentSettingsSessionRetainsReportForInvalidFailedAndCanceledChanges(t *testing.T) {
	w := documentSettingsWindow(t)
	d, report := &w.session, w.review.report
	id := w.reportID
	options := d.documentOptions()
	if !d.reportMatchesInputs() || report.PageSelection.Pairs != "2:1" || report.Options.DPI != 72 {
		t.Fatal("没有关联成功比较的选页条件")
	}
	options.mode, options.pages = "ranges", [2]string{"1-", "1"}
	if err := d.editDocumentOptions(options); err == nil || d.reportMatchesInputs() {
		t.Fatal("没有保存无效范围为待比较草稿", err)
	}
	if _, err := d.compare(t.Context(), nil); err == nil || d.busy {
		t.Fatal("无效草稿被接受或留下忙碌状态", err)
	}
	options.pages = [2]string{"9", "1"}
	if err := d.editDocumentOptions(options); err != nil {
		t.Fatal(err)
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("不存在的页码被接受")
	}
	options.pages = [2]string{"1", "2"}
	options.dpi = 96
	if err := d.editDocumentOptions(options); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("取消的比较没有保留取消错误", err)
	}
	if current, err := d.result(id); err != nil || current != report || report.Options.DPI != 72 {
		t.Fatal("失败或取消覆盖了旧报告", err)
	}
	output := filepath.Join(t.TempDir(), "previous.html")
	if err := d.save(id, output); err != nil {
		t.Fatal("修改设置后不能导出旧报告", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || !bytes.Contains(data, []byte("2:1")) {
		t.Fatal("导出混入待比较条件", err)
	}
	newID, err := d.compare(t.Context(), nil)
	if err != nil || newID == id || !d.reportMatchesInputs() {
		t.Fatal("新条件没有在显式比较后发布", err)
	}
	if err := d.Swap(); err != nil || d.documentOptions().pages != [2]string{"2", "1"} {
		t.Fatal("交换两侧未交换页范围", err)
	}
	if err := d.editDocumentOptions(documentComparisonOptions{mode: "pairs", pairs: "1:2,3:1", dpi: 96}); err != nil {
		t.Fatal(err)
	}
	if err := d.Swap(); err != nil || d.documentOptions().pairs != "2:1,1:3" {
		t.Fatal("交换两侧未反转页对", err)
	}
	d.busy = true
	if err := d.editDocumentOptions(documentComparisonOptions{}); !errors.Is(err, errBusy) {
		t.Fatal("比较中仍能修改选页条件", err)
	}
	d.busy = false
	if err := d.clearFiles(); err != nil || d.documentOptions() != (documentComparisonOptions{mode: "all", dpi: 144}) {
		t.Fatal("新一组没有重置选页和 DPI", err)
	}
}

func TestDocumentSettingsModalKeepsCompactReviewAndPendingChangesInBothLanguages(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Setenv("MYGO_LOCALE", locale)
		for _, dark := range []bool{false, true} {
			w := documentSettingsWindow(t)
			report := w.review.report
			tester := ui.NewTester(w.draw, 780, 480)
			tester.SetDark(dark)
			swap, swapOK := tester.Find(tr("swap"))
			settings, settingsOK := tester.Find(tr("documentSettings"))
			if !swapOK || !settingsOK || settings.X != swap.X || settings.W != swap.W ||
				settings.Y < swap.Y+swap.H {
				t.Fatal("比较设置没有与交换按钮上下对齐", locale, swap, settings)
			}
			canvas, ok := tester.Find(tr("pagePicture"))
			if !ok || canvas.H < 140 || canvas.Y+canvas.H > 480 {
				t.Fatal("新增设置入口挤占了紧凑画面", canvas)
			}
			if err := tester.Click(tr("documentSettings")); err != nil || !w.showDocumentSettings.Get() {
				t.Fatal("没有打开比较设置", err)
			}
			w.pagePreviewCounts = [2]int{3, 3}
			w.changed()
			tester.Frame()
			if !tester.HasText(tr("documentSelectionNote")) || !tester.HasText("2 ↔ 1") {
				t.Fatal("设置弹层缺少范围说明或实际配对预览", tester.Texts())
			}
			for range 10 {
				if preview, ok := tester.Find(tr("documentPairPreview")); ok && preview.Y >= 24 && preview.Y+preview.H <= 400 {
					break
				}
				tester.Scroll(ui.Point{X: 600, Y: 280}, 0, 80)
				tester.Frame()
			}
			preview, ok := tester.Find(tr("documentPairPreview"))
			if !ok || preview.Y < 24 || preview.Y+preview.H > 400 {
				t.Fatal("紧凑设置无法滚动到配对预览", locale, preview)
			}
			tester.Scroll(ui.Point{X: 600, Y: 280}, 0, -2000)
			tester.Frame()
			if err := tester.Click(tr("documentRanges")); err != nil {
				t.Fatal(err)
			}
			label, ok := tester.Find(tr("documentBeforePages"))
			if !ok {
				t.Fatal("没有基准页范围输入框")
			}
			tester.ClickAt(ui.Point{X: label.X + label.W + 30, Y: label.Y + label.H/2})
			tester.Key(ui.Cmd, ui.KeyA)
			tester.Type("1-")
			if w.session.documentOptions().pages[0] != "1-" || w.cancel != nil || w.session.busy {
				t.Fatal("范围草稿未保存或编辑时自动比较", w.session.documentOptions())
			}
			tester.Key(0, ui.KeyEscape)
			tester.Frame()
			if w.showDocumentSettings.Get() || w.review.report != report || w.session.reportMatchesInputs() ||
				!tester.HasText(tr("previousResult", "message", "")) {
				t.Fatal("关闭设置丢失旧报告或未标明待比较", tester.Texts())
			}
			w.cancel = func() {}
			w.changed()
			if err := tester.Click(tr("documentSettings")); err == nil && w.showDocumentSettings.Get() {
				t.Fatal("比较中仍能打开可编辑设置")
			}
		}
	}
}

func TestDocumentPagePairRowsCanBeAddedEditedAndDeleted(t *testing.T) {
	w := documentSettingsWindow(t)
	w.showDocumentSettings.Set(true)
	w.pagePreviewCounts = [2]int{3, 3}
	tester := ui.NewTester(w.draw, 840, 870)
	if err := tester.Click(tr("documentAddPair")); err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct{ label, value string }{
		{tr("documentPairBefore", "row", 2), "3"}, {tr("documentPairAfter", "row", 2), "2"},
	} {
		if err := tester.Click(field.label); err != nil {
			t.Fatal(err)
		}
		tester.Type(field.value)
	}
	if w.session.documentOptions().pairs != "2:1,3:2" || !tester.HasText("2 ↔ 1　3 ↔ 2") {
		t.Fatal("页对输入或预览没有保存原始对应关系", w.session.documentOptions(), tester.Texts())
	}
	if err := tester.Click(tr("documentPairDelete", "row", 1)); err != nil {
		t.Fatal(err)
	}
	if w.session.documentOptions().pairs != "3:2" {
		t.Fatal("没有删除指定页对", w.session.documentOptions())
	}
	label, ok := tester.Find(tr("renderDPI"))
	if !ok {
		t.Fatal("没有文档 DPI 输入框")
	}
	tester.ClickAt(ui.Point{X: label.X + label.W + 50, Y: label.Y + label.H/2})
	tester.Key(ui.Cmd, ui.KeyA)
	tester.Type("96")
	if w.session.documentOptions().dpi != 96 || w.cancel != nil {
		t.Fatal("修改文档 DPI 没有更新待比较条件", w.session.documentOptions())
	}
	if err := tester.Click(tr("close")); err != nil || w.showDocumentSettings.Get() {
		t.Fatal("关闭按钮未关闭设置", err)
	}
}

func TestDocumentSelectionCommandValidatesAndPassesOptionsBeforeLaunch(t *testing.T) {
	for _, args := range [][]string{
		{"--pages-before", "0", "a.pdf", "b.pdf"},
		{"--pages-after", "10001", "a.ofd", "b.pdf"},
		{"--page-pairs", "", "a.pdf", "b.ofd"},
		{"--page-pairs", "1:2,1:3", "a.ofd", "b.ofd"},
		{"--page-pairs", "1:2", "--pages-before", "1", "a.pdf", "b.pdf"},
		{"--pages-before", "1", "a.png", "b.pdf"},
		{"--pages-after", "1", "a.txt", "b.pdf"},
		{"--pages-before", "1"}, {"--dpi", "72", "a.txt", "b.pdf"},
	} {
		var out, diagnostics bytes.Buffer
		code := command(args, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
			t.Fatal("无效参数打开了窗口", args)
			return nil
		})
		if code != 2 || out.Len() != 0 || diagnostics.Len() == 0 {
			t.Fatal("无效选页参数未返回用法错误", args, code)
		}
	}
	for _, args := range [][]string{
		{"--pages-before", "2-3", "--pages-after", "4-5", "--dpi", "96", "a.pdf", "b.ofd"},
		{"--page-pairs", "2:4,3:5", "--dpi", "96", "a.ofd", "b.pdf"},
		{"--dpi", "96", "a.pdf", "b.pdf"},
	} {
		var out, diagnostics bytes.Buffer
		code := command(args, &out, &diagnostics, func(_ []string, options compare.DocumentPairOptions) error {
			if options.DPI != 96 || (strings.Contains(strings.Join(args, " "), "--pages") && options.PageSelection == nil) {
				t.Fatal("没有传递文档页范围或 DPI", options)
			}
			if len(args) > 3 && args[0] == "--page-pairs" &&
				(options.PageSelection.Mode != "pairs" || options.PageSelection.Pairs != "2:4,3:5") {
				t.Fatal("没有传递严格页对", options)
			}
			return nil
		})
		if code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
			t.Fatal("有效选页参数启动失败", args, code, diagnostics.String())
		}
	}
}
