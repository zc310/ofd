//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	messages "github.com/zc310/ofd/internal/localization/compare"
)

func TestRegionSettingsKeepPublishedReportAndRestoreActualHistoryConditions(t *testing.T) {
	d, id := imageDesktop(t)
	report := d.report
	if report.Options.MinRegionPixels != 1 || report.Options.MinRegionDensity != .05 {
		t.Fatal("PageDiff 没有使用默认区域展示条件", report.Options)
	}
	settings := regionDisplayOptions{minPixels: 512, minDensity: .05}
	if err := d.setRegionOptions(settings); err != nil || d.reportMatchesInputs() || d.report != report {
		t.Fatal("编辑区域条件没有保留旧报告并标记为上次结果", err)
	}
	entry, err := d.completedHistory(id, time.Now())
	if err != nil || entry.Options.MinRegionPixels != 1 || entry.Options.MinRegionDensity != .05 {
		t.Fatal("历史条件混入了待比较参数", entry.Options, err)
	}
	path := filepath.Join(t.TempDir(), "previous.html")
	if err := d.save(id, path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	expected := messages.Text(report.Options.Language, "regionDisplaySettings", "pixels", 1, "density", "5.000%")
	if err != nil || !bytes.Contains(data, []byte(expected)) {
		t.Fatal("导出没有使用成功报告的区域条件", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) || d.report != report {
		t.Fatal("取消的区域重比覆盖了旧报告", err)
	}
	next, err := d.compare(t.Context(), nil)
	if err != nil || next == id || !d.reportMatchesInputs() ||
		d.report.Options.MinRegionPixels != 512 || d.report.Comparisons[0].Equal ||
		d.report.Comparisons[0].Pages[0].Visual.RegionCount != 0 {
		t.Fatal("显式重比没有应用过滤条件或改变了差异结论", err)
	}
	entry, err = d.completedHistory(next, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	restored := &Desktop{}
	if err := restored.restoreHistory(entry); err != nil || restored.regionOptions() != settings {
		t.Fatal("历史没有恢复区域展示条件", err)
	}
	// 0% 必须作为显式条件保存，不能在恢复时变回默认 5%。
	if err := d.setRegionOptions(regionDisplayOptions{minPixels: 1}); err != nil {
		t.Fatal(err)
	}
	next, err = d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := d.completedHistory(next, time.Now())
	if err != nil || disabled.identity() == entry.identity() {
		t.Fatal("不同过滤条件的历史任务没有分别保留", err)
	}
	data, err = json.Marshal(disabled)
	if err != nil {
		t.Fatal(err)
	}
	var decoded historyEntry
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := restored.restoreHistory(decoded); err != nil || restored.regionOptions().minDensity != 0 {
		t.Fatal("历史没有保留关闭密度过滤的条件", err)
	}
	d.busy = true
	if err := d.setRegionOptions(settings); !errors.Is(err, errBusy) {
		t.Fatal("比较中仍能修改过滤条件", err)
	}
	d.busy = false
	if err := d.clearFiles(); err != nil || d.regionOptions() != (regionDisplayOptions{minPixels: 1, minDensity: .05}) {
		t.Fatal("新一组没有恢复默认过滤条件", err)
	}
}

func TestRegionSettingsAvailableForImagesAndDocumentsInCompactLanguages(t *testing.T) {
	for _, locale := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Setenv("MYGO_LOCALE", locale)
		for _, dark := range []bool{false, true} {
			for _, documents := range []bool{false, true} {
				w := documentSettingsWindow(t)
				if !documents {
					d, id := imageDesktop(t)
					// Desktop 含锁，不复制其值；只恢复文件与成功条件。
					entry, err := d.completedHistory(id, time.Now())
					if err != nil {
						t.Fatal(err)
					}
					if err := w.session.restoreHistory(entry); err != nil {
						t.Fatal(err)
					}
				}
				report := w.review.report
				tester := ui.NewTester(w.draw, 780, 480)
				tester.SetDark(dark)
				if err := tester.Click(tr("documentSettings")); err != nil {
					t.Fatal("画面比较缺少设置入口", locale, documents, err)
				}
				for range 6 {
					if box, ok := tester.Find(tr("minRegionDensity")); ok && box.Y > 0 && box.Y+box.H < 390 {
						break
					}
					tester.Scroll(ui.Point{X: 600, Y: 280}, 0, 180)
					tester.Frame()
				}
				label, ok := tester.Find(tr("minRegionPixels"))
				if !ok || label.Y < 24 || label.Y+label.H > 400 {
					t.Fatal("紧凑设置无法滚动到区域像素数", locale, documents, label)
				}
				tester.ClickAt(ui.Point{X: label.X + 195, Y: label.Y + label.H/2})
				tester.Key(ui.Cmd, ui.KeyA)
				tester.Type("512")
				if w.session.regionOptions().minPixels != 512 {
					t.Fatal("最小像素数未更新", w.session.regionOptions(), tester.Texts())
				}
				label, ok = tester.Find(tr("minRegionDensity"))
				if !ok {
					t.Fatal("设置缺少最小密度")
				}
				tester.ClickAt(ui.Point{X: label.X + 195, Y: label.Y + label.H/2})
				tester.Key(ui.Cmd, ui.KeyA)
				tester.Type("0")
				if w.session.regionOptions().minDensity != 0 || w.cancel != nil || w.review.report != report {
					t.Fatal("修改密度未保存或自动重比、替换了旧报告", w.session.regionOptions())
				}
				if !strings.Contains(strings.Join(tester.Texts(), "\n"), tr("regionDisplayHelp")) {
					t.Fatal("缺少只过滤展示的说明")
				}
				tester.Key(0, ui.KeyEscape)
				tester.Frame()
				if w.showDocumentSettings.Get() || w.showHistorySettings.Get() || w.review.report != report {
					t.Fatal("关闭设置未保留旧报告")
				}
			}
		}
	}
}
