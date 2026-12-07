//go:build (linux && !android) || darwin || windows

package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/version"
)

func TestAboutModalOpensAndClosesWithoutNativeWindowOrChangingReport(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	w, _ := windowWithPreviousPair(t)
	var err error
	w.icon, err = ui.ParseSVG(appIconSVG)
	if err != nil {
		t.Fatal(err)
	}
	w.review.choosePage(1)
	w.review.picture.init()
	w.review.picture.zoom.Set(2.5)
	report := w.review.report
	tester := ui.NewTester(w.draw, 780, 480)
	for _, dismiss := range []string{"button", "escape", "backdrop"} {
		if err := tester.Click("关于"); err != nil {
			t.Fatal(err)
		}
		if !w.showAbout.Get() || !tester.HasText("关于 PageDiff") ||
			!tester.HasText(tr("version", "version", version.Version)) ||
			!tester.HasText("https://github.com/zc310/ofd") {
			t.Fatal("关于弹层缺少标题、版本或项目链接", tester.Texts())
		}
		switch dismiss {
		case "button":
			if err := tester.Click("关闭"); err != nil {
				t.Fatal(err)
			}
		case "escape":
			tester.Key(0, ui.KeyEscape)
		case "backdrop":
			tester.ClickAt(ui.Point{X: 1, Y: 1})
		}
		tester.Frame()
		if w.showAbout.Get() || tester.HasText("关于 PageDiff") {
			t.Fatalf("%s 未关闭关于弹层", dismiss)
		}
		if w.win != nil || w.review.report != report || w.reportID != 1 ||
			w.review.page.Get() != 1 || w.review.picture.zoom.Get() != 2.5 {
			t.Fatal("打开或关闭关于弹层创建了原生窗口，或改动了报告审阅状态")
		}
	}
}

func TestAboutModalFollowsLanguageAndKeepsHistoryUnderneath(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	w := newWindow()
	w.showHistory.Set(true)
	w.about()
	tester := ui.NewTester(w.draw, 840, 870)
	if !tester.HasText("关于 PageDiff") {
		t.Fatal("历史页上未显示关于弹层")
	}
	tester.SetLocale("en")
	if !tester.HasText("About PageDiff") || !tester.HasText("Close") {
		t.Fatal("关于弹层没有跟随语言变化")
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if w.showAbout.Get() || !w.showHistory.Get() {
		t.Fatal("Esc 未关闭关于弹层，或同时离开了底层历史页")
	}
}
