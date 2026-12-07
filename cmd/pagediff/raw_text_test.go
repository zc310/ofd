//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

func rawTextFixture(lines int) *compare.Report {
	report := &compare.Report{Baseline: 1, Text: &compare.TextSettings{Mode: "strict"},
		Inputs: []compare.Input{{Name: "before.txt", Format: "txt", Text: &compare.TextSource{Encoding: "utf-8"}},
			{Name: "after.txt", Format: "txt", Text: &compare.TextSource{Encoding: "utf-8"}}},
		Comparisons: []compare.Comparison{{Target: 2, Equal: true, PagesEqual: true, Text: &compare.TextResult{}}}}
	rows := make([]compare.TextRow, 0, lines)
	for i := range lines {
		text := fmt.Sprintf("原文第 %03d 行\n", i+1)
		if i == 2 {
			text = strings.Repeat("这是一行需要随栏宽自动换行的原文。", 24) + "\n"
		}
		for side := range report.Inputs {
			report.Inputs[side].Text.Lines = append(report.Inputs[side].Text.Lines, compare.TextLine{Number: i + 1, Text: text})
		}
		rows = append(rows, compare.TextRow{Before: i + 1, After: i + 1})
	}
	report.Comparisons[0].Text.Blocks = []compare.TextBlock{{Equal: true, Rows: rows}}
	return report
}

func TestRawTextPanesStayInsideSmallWindowAndScrollIndependently(t *testing.T) {
	for _, dark := range []bool{false, true} {
		w := newWindow()
		w.reportID, w.status = 1, msg("completed")
		w.session.paths = [2]string{"before.txt", "after.txt"}
		w.review.setReport(rawTextFixture(120), false)
		tester := ui.NewTester(w.draw, 780, 480)
		tester.SetDark(dark)
		if err := tester.Click(tr("showRawText")); err != nil {
			t.Fatal(err)
		}
		for _, size := range [][2]int{{780, 480}, {1180, 860}, {780, 480}} {
			tester.Resize(float32(size[0]), float32(size[1]))
			var boxes [2]ui.Rect
			for side, role := range []string{tr("baseline"), tr("target")} {
				box, ok := tester.Find(tr("rawTextPane", "side", role))
				if !ok || box.H < 140 || box.Y < 0 || box.Y+box.H > float32(size[1]) ||
					box.X < 0 || box.X+box.W > float32(size[0]) {
					t.Fatalf("%s 原始文字未被限制在 %d×%d 窗口内：%+v", role, size[0], size[1], box)
				}
				boxes[side] = box
				w.review.textRawLists[side].ScrollTo(0, s.Start)
			}
			tester.Frame()
			right, _ := w.review.textRawLists[1].Visible()
			tester.Scroll(ui.Point{X: boxes[0].X + boxes[0].W/2, Y: boxes[0].Y + boxes[0].H/2}, 0, 400)
			left, _ := w.review.textRawLists[0].Visible()
			rightAfter, _ := w.review.textRawLists[1].Visible()
			if left == 0 || rightAfter != right {
				t.Fatalf("原文双栏没有独立滚动：左=%d，右=%d → %d", left, right, rightAfter)
			}
			for side := range boxes {
				w.review.textRawLists[side].ScrollToEnd()
			}
			tester.Frame()
			for side := range boxes {
				if !w.review.textRawLists[side].AtEnd() {
					t.Fatalf("原文第 %d 栏无法查看末尾", side+1)
				}
			}
		}
	}
}

func TestRawTextScrollbarsRemainVisibleAndCanBeDragged(t *testing.T) {
	var view nativeReport
	view.setReport(rawTextFixture(120), false)
	thumb := s.RGB(237, 34, 178)
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme := *c.Theme()
		theme.Scrollbar = thumb
		c.SetTheme(&theme)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { view.drawRawText() })
	}, 780, 240)
	tester.MoveTo(ui.Point{})
	tester.Frame()
	for side, role := range []string{tr("baseline"), tr("target")} {
		box, ok := tester.Find(tr("rawTextPane", "side", role))
		if !ok {
			t.Fatal("缺少原始文字栏")
		}
		image := tester.Image()
		x, y := -1, -1
		for py := int(box.Y); py < int(box.Y+box.H) && y < 0; py++ {
			for px := int(box.X+box.W) - 18; px < int(box.X+box.W); px++ {
				pixel := image.RGBAAt(px, py)
				if pixel.R == 237 && pixel.G == 34 && pixel.B == 178 {
					x, y = px, py
					break
				}
			}
		}
		if x < 0 {
			t.Fatalf("第 %d 栏溢出时没有显示可拖动滚动条", side+1)
		}
		tester.Press(ui.Point{X: float32(x), Y: float32(y)}, 0)
		tester.MoveTo(ui.Point{X: float32(x), Y: box.Y + box.H - 4})
		tester.Release(ui.Point{X: float32(x), Y: box.Y + box.H - 4})
		first, _ := view.textRawLists[side].Visible()
		if first == 0 {
			t.Fatalf("第 %d 栏拖动滚动条没有滚动原文", side+1)
		}
		tester.MoveTo(ui.Point{})
		tester.Frame()
	}
}
