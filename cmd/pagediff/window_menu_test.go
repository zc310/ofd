//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWindowIconOpensMenuDuringComparisonAndOnHistoryPage(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS 页头图标仅用于展示")
	}
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	for _, dark := range []bool{false, true} {
		for _, size := range [][2]int{{780, 480}, {840, 870}} {
			t.Run(fmt.Sprintf("dark=%t/%dx%d", dark, size[0], size[1]), func(t *testing.T) {
				w, _ := windowWithPreviousPair(t)
				var err error
				w.icon, err = ui.ParseSVG(appIconSVG)
				if err != nil {
					t.Fatal(err)
				}
				var anchors []ui.Rect
				w.openWindowMenu = func(bounds ui.Rect, keyboard bool) {
					if keyboard {
						t.Error("鼠标点击被识别为键盘激活")
					}
					anchors = append(anchors, bounds)
				}
				w.cancel = func() {}
				report, status := w.review.report, w.status()
				tester := ui.NewTester(w.draw, float32(size[0]), float32(size[1]))
				tester.SetDark(dark)
				tester.SetTitleBar(ui.TitleBar{Height: 32, Right: 138})
				for _, history := range []bool{false, true} {
					w.showHistory.Set(history)
					tester.Frame()
					if err := tester.Click("窗口菜单"); err != nil {
						t.Fatal("比较中或历史页上无法打开窗口菜单", err)
					}
					if len(anchors) == 0 {
						t.Fatal("点击图标没有打开菜单")
					}
					anchor := anchors[len(anchors)-1]
					if anchor.W != 36 || anchor.H != 36 || anchor.X < 0 ||
						anchor.Y < 0 || anchor.X+anchor.W > float32(size[0]-138) ||
						anchor.Y+anchor.H > 100 {
						t.Fatal("图标点击区域未保持在页头或侵占窗口按钮", anchor)
					}
					if w.showHistory.Get() != history || w.review.report != report ||
						w.reportID != 1 || w.cancel == nil || w.status() != status {
						t.Fatal("打开窗口菜单改变了页面、比较任务或报告")
					}
				}
				if len(anchors) != 2 {
					t.Fatal("单击图标没有恰好打开一次菜单", len(anchors))
				}
			})
		}
	}
}

func TestWindowMenuIconSupportsKeyboardAndFollowsLanguage(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS 页头图标仅用于展示")
	}
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	w := newWindow()
	var activations []bool
	w.openWindowMenu = func(_ ui.Rect, keyboard bool) { activations = append(activations, keyboard) }
	tester := ui.NewTester(w.draw, 780, 480)
	// 图标位于标题栏拖动区域内，但必须是独立的可聚焦按钮。
	tester.Key(0, ui.KeyTab)
	if !tester.Focused("窗口菜单") {
		t.Fatal("无法通过键盘聚焦窗口菜单")
	}
	tester.Key(0, ui.KeyEnter)
	tester.Key(0, ui.KeySpace)
	if len(activations) != 2 || !activations[0] || !activations[1] {
		t.Fatal("Enter 或空格未以键盘方式打开窗口菜单", activations)
	}
	tester.SetLocale("en")
	if err := tester.Click("Window menu"); err != nil {
		t.Fatal("图标标签没有跟随语言切换", err)
	}
	if len(activations) != 3 || activations[2] {
		t.Fatal("切换语言后无法通过鼠标打开窗口菜单", activations)
	}
	tester.Key(0, ui.KeyEnter)
	if len(activations) != 4 || !activations[3] {
		t.Fatal("鼠标点击后无法重新使用键盘打开窗口菜单", activations)
	}
}
