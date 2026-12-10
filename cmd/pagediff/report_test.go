//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

func nativeReportFixture(t *testing.T) *compare.Report {
	t.Helper()
	preview := func(fill color.RGBA) string {
		img := image.NewRGBA(image.Rect(0, 0, 64, 96))
		for y := range 96 {
			for x := range 64 {
				img.SetRGBA(x, y, fill)
			}
		}
		var output bytes.Buffer
		if err := png.Encode(&output, img); err != nil {
			t.Fatal(err)
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(output.Bytes())
	}
	before, after := preview(color.RGBA{R: 220, A: 255}), preview(color.RGBA{B: 220, A: 255})
	oldText, newText := "旧值", "新值"
	report := &compare.Report{
		Baseline: 1,
		Options:  compare.Options{Visual: true, DPI: 144, MinRegionPixels: 1, MinRegionDensity: .05},
		Inputs: []compare.Input{
			{Name: "same.ofd", Files: []compare.File{{Path: "a.xml", Kind: "xml"}, {Path: "same.png", Kind: "image"}}},
			{Name: "same.ofd", Files: []compare.File{{Path: "b.xml", Kind: "xml"}, {Path: "same.png", Kind: "image"}}},
		},
		Comparisons: []compare.Comparison{{
			Target:  2,
			Summary: compare.Summary{FilesMoved: 1, PagesModified: 1, VisualPagesChanged: 1},
			Files: []compare.FileChange{{
				Status: "moved", Before: &compare.File{Path: "a.xml", Kind: "xml"}, After: &compare.File{Path: "b.xml", Kind: "xml"},
				XMLChanges: []compare.ValueChange{{Path: "/Root/@Value", Before: &oldText, After: &newText}},
				XMLView: &compare.XMLView{Kind: "structure", Blocks: []compare.XMLViewBlock{
					{Equal: true, Folded: true, Lines: []compare.XMLViewLine{{BeforeNumber: 1, AfterNumber: 1, Before: "<Root>", After: "<Root>"}}},
					{Lines: []compare.XMLViewLine{{BeforeNumber: 2, AfterNumber: 2, Before: oldText, After: newText}}},
				}},
				BeforePreview: before, AfterPreview: after,
			}},
			Pages: []compare.PageChange{
				{Before: 1, After: 1, Status: "unchanged"},
				{Before: 2, After: 2, Status: "modified", TextChanged: true,
					TextDiff: []compare.TextSpan{{Kind: "equal", Text: "共同文字"}, {Kind: "delete", Text: oldText}, {Kind: "insert", Text: newText}},
					Visual: &compare.VisualChange{
						Width: 64, Height: 96, ChangedPixels: 30, TotalPixels: 64 * 96, Ratio: 30.0 / (64 * 96),
						BeforePNG: before, AfterPNG: after, DiffPNG: before,
						RegionCount: 2, Regions: []compare.VisualRegion{{Bounds: [4]int{4, 4, 12, 12}}, {Bounds: [4]int{40, 70, 50, 80}}},
					},
				},
				{Before: 3, After: 3, Status: "unchanged", PDFStructure: &compare.PDFStructurePage{
					Fields: []compare.ValueChange{{Path: "/MediaBox", Before: &oldText, After: &newText}},
					Programs: []compare.PDFProgramDiff{{Path: "/Contents", Blocks: []compare.XMLViewBlock{
						{Lines: []compare.XMLViewLine{{BeforeNumber: 1, AfterNumber: 1, Before: "q", After: "Q"}}},
					}}},
				}},
			},
		}},
	}
	for side := range report.Inputs {
		for i := 1; i <= 3; i++ {
			report.Inputs[side].Pages = append(report.Inputs[side].Pages, compare.Page{
				Number: i, Width: 64 * 25.4 / 144, Height: 96 * 25.4 / 144, Text: "共同文字", Selected: true,
			})
		}
	}
	report.Inputs[0].Pages[1].Text = "共同文字旧值"
	report.Inputs[1].Pages[1].Text = "共同文字新值"
	return report
}

func reportTester(v *nativeReport, width, height int) *ui.Tester {
	return ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { v.draw() })
	}, float32(width), float32(height))
}

func TestNativeReportNavigatesRegionsAndStructureOnlyPages(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	tester := reportTester(&view, 1000, 700)
	for step, want := range []struct{ page, region int }{{1, 0}, {1, 1}, {2, -1}, {1, 0}} {
		if err := tester.Click("下一处差异"); err != nil {
			t.Fatal(err)
		}
		if view.page.Get() != want.page || view.picture.region.Get() != want.region {
			t.Fatalf("第 %d 步定位错误：页 %d 区域 %d", step, view.page.Get(), view.picture.region.Get())
		}
	}
	if err := tester.Click("文字"); err != nil {
		t.Fatal(err)
	}
	if view.tab.Get() != 1 || view.page.Get() < 0 {
		t.Fatal("没有切换到文字视图")
	}
	page := &view.comparison().Pages[view.page.Get()]
	if before, after := view.pageText(page, 0), view.pageText(page, 1); before != "共同文字旧值" || after != "共同文字新值" {
		t.Fatalf("两侧文字没有分别显示原始比较结果：%q / %q", before, after)
	}
	if !strings.Contains(strings.Join(tester.Texts(), "\n"), "共同文字") {
		t.Fatal("文字视图没有显示页面文字")
	}
	tester.Resize(780, 480)
	tester.SetDark(true)
	if err := tester.Click("下一处差异"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("结构"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(tester.Texts(), "\n"), "/MediaBox") {
		t.Fatal("结构变化页缺少字段差异")
	}
}

func TestNativeDifferenceNavigationIncludesFirstAndLastPagesFromOverview(t *testing.T) {
	for _, direction := range []int{1, -1} {
		report := nativeReportFixture(t)
		report.Comparisons[0].Pages[0].TextChanged = true
		var view nativeReport
		view.setReport(report, false)
		view.step(direction)
		want := 0
		if direction < 0 {
			want = len(report.Comparisons[0].Pages) - 1
		}
		if view.page.Get() != want {
			t.Fatalf("从概况导航方向 %d：定位页 %d，预期 %d", direction, view.page.Get(), want)
		}
	}
}

func TestNativeWindowKeepsReviewContentVisibleWhenResized(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "浅色"
		if dark {
			name = "深色"
		}
		t.Run(name, func(t *testing.T) {
			w := newWindow()
			w.reportID, w.status = 1, msg("completed")
			w.session.paths = [2]string{"基准稿.ofd", "修订稿.ofd"}
			w.review.setReport(nativeReportFixture(t), false)
			w.review.choosePage(1)
			tester := ui.NewTester(w.draw, 1180, 860)
			tester.SetDark(dark)
			visible := func(label string, minHeight float32, height int) ui.Rect {
				t.Helper()
				box, ok := tester.Find(label)
				if !ok || box.W < 100 || box.H < minHeight || box.Y < 0 || box.Y+box.H > float32(height) {
					t.Fatalf("%s 在窗口高度 %d 下不可完整审阅：%+v", label, height, box)
				}
				return box
			}
			for _, size := range [][2]int{{780, 480}, {1180, 860}, {1920, 1080}} {
				tester.Resize(float32(size[0]), float32(size[1]))
				canvas := visible("页面画面", 140, size[1])
				if canvas.X > 24 || canvas.W < float32(size[0])-48 {
					t.Fatalf("画面没有随窗口宽度 %d 扩展：%+v", size[0], canvas)
				}
				if err := tester.Click("文字"); err != nil {
					t.Fatal(err)
				}
				left := visible("基准版文字对照", 140, size[1])
				right := visible("对比版文字对照", 140, size[1])
				if left.X > 24 || right.X+right.W < float32(size[0])-24 || right.X < left.X+left.W {
					t.Fatalf("文字双栏没有随窗口宽度 %d 扩展：%+v / %+v", size[0], left, right)
				}
				if err := tester.Click("下一处差异"); err != nil {
					t.Fatal(err)
				}
				if err := tester.Click("结构"); err != nil {
					t.Fatal(err)
				}
				// Find 会包含被裁剪的标签，滚动后再检查字段的实际可见区域。
				box, ok := tester.Find("/MediaBox")
				if !ok || box.H < 12 || box.Y < 0 || box.Y+box.H > float32(size[1]) {
					body, found := tester.Find("报告正文")
					if !found {
						t.Fatal("结构页缺少滚动正文")
					}
					x, y := body.X+body.W/2, body.Y+body.H/2
					tester.MoveTo(ui.Point{X: x, Y: y})
					tester.Scroll(ui.Point{X: x, Y: y}, 0, 220)
					box, ok = tester.Find("/MediaBox")
				}
				if !ok || box.H < 12 || box.Y+box.H > float32(size[1]) {
					t.Fatalf("结构字段在 %d×%d 窗口无法滚动查看：%+v", size[0], size[1], box)
				}
				w.review.choosePage(1)
				w.review.tab.Set(0)
				tester.Frame()
			}
			// 重比过程中仍展示旧报告，取消按钮也不能挤掉画面。
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			w.cancel = cancel
			tester.Resize(780, 480)
			visible("页面画面", 140, 480)
			if err := tester.Click("取消比较"); err != nil {
				t.Fatal(err)
			}
			if ctx.Err() == nil {
				t.Fatal("紧凑页头没有响应取消比较")
			}
			checkDiagnostics(t, tester)
		})
	}
}

func TestNativeScrollableReportsExpandWithWindowWidth(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	tester := reportTester(&view, 1180, 860)
	for _, section := range []int{reportOverview, reportFiles, reportPages} {
		view.switchSection(section)
		if section == reportPages {
			view.choosePage(2)
			view.tab.Set(2)
		}
		tester.Frame()
		for _, width := range []int{1920, 780, 1180, 1920} {
			tester.Resize(float32(width), 860)
			content, ok := tester.Find("报告内容")
			if !ok || content.X > 24 || content.W < float32(width)-48 || content.X+content.W > float32(width) {
				t.Fatalf("分区 %d 没有适配窗口宽度 %d：%+v", section, width, content)
			}
		}
	}
}

func TestNativePageFilterChoosesVisiblePageAndHandlesNoDifferences(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	view.choosePage(0)
	tester := reportTester(&view, 780, 480)
	if err := tester.Click("只看变化页面"); err != nil {
		t.Fatal(err)
	}
	if view.page.Get() != 1 || !tester.HasText("第 1 / 2 个变化页") {
		t.Fatal("筛选变化页后，当前页面与页选择框不一致")
	}
	report := nativeReportFixture(t)
	for i := range report.Comparisons[0].Pages {
		report.Comparisons[0].Pages[i] = compare.PageChange{Before: i + 1, After: i + 1, Status: "unchanged"}
	}
	view.setReport(report, false)
	view.choosePage(0)
	tester.Frame()
	if err := tester.Click("只看变化页面"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("没有变化页面") || tester.HasText("第 1 / 0") {
		t.Fatal("没有差异时显示了无效的变化页位置")
	}
}

func TestNativeOverviewShowsScopeDirectoriesAndOpensFirstDifference(t *testing.T) {
	report := nativeReportFixture(t)
	report.Options.Pages = "1-3"
	report.Inputs[0].Directories = []string{"Doc_0", "Doc_0/Content"}
	var view nativeReport
	view.setReport(report, false)
	tester := reportTester(&view, 1000, 900)
	if texts := strings.Join(tester.Texts(), "\n"); !strings.Contains(texts, "页面范围") || !strings.Contains(texts, "1-3") {
		t.Fatal("概况没有显示页面范围")
	}
	if err := tester.Click("目录结构"); err != nil {
		t.Fatal(err)
	}
	if texts := strings.Join(tester.Texts(), "\n"); !strings.Contains(texts, "Doc_0/Content") {
		t.Fatal("目录结构没有显示基准目录")
	}
	if err := tester.Click("查看第一处差异"); err != nil {
		t.Fatal(err)
	}
	if view.section.Get() != reportPages || view.page.Get() != 1 {
		t.Fatalf("没有打开第一处差异：section=%d page=%d", view.section.Get(), view.page.Get())
	}
}

func TestNativeReportPreservesPagePairWhenDifferenceIsFixed(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	view.choosePage(1)
	view.tab.Set(1)
	updated := nativeReportFixture(t)
	updated.Comparisons[0].Pages[1] = compare.PageChange{Before: 2, After: 2, Status: "unchanged"}
	view.setReport(updated, true)
	if view.page.Get() != 1 || view.tab.Get() != 1 {
		t.Fatal("修复差异后没有保留原页对和视图")
	}
	updated = nativeReportFixture(t)
	updated.Comparisons[0].Pages = updated.Comparisons[0].Pages[:1]
	view.setReport(updated, true)
	if view.page.Get() != -1 {
		t.Fatal("页对消失后没有返回概况")
	}
	view.setReport(nativeReportFixture(t), false)
	if view.page.Get() != -1 || view.tab.Get() != 0 {
		t.Fatal("更换文件没有重置审阅位置")
	}
}

func TestNativePictureSharesPanAndZoomAndDropsOldPageImages(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	view.choosePage(1)
	tester := reportTester(&view, 1000, 700)
	if view.picture.images[0].bitmap == nil || view.picture.images[1].bitmap == nil || view.picture.images[2].loaded {
		t.Fatal("并排查看应只解码当前页的两侧图片")
	}
	area, ok := tester.Find("页面画面")
	if !ok || area.W < 200 || area.H < 100 {
		t.Fatalf("原生画面没有占用可用区域：%+v", area)
	}
	canvas := func() []byte {
		img := tester.Image()
		var out []byte
		for py := int(area.Y); py < int(area.Y+area.H); py++ {
			out = append(out, img.Pix[py*img.Stride+int(area.X)*4:py*img.Stride+int(area.X+area.W)*4]...)
		}
		return out
	}
	x, y := area.X+area.W/4, area.Y+area.H/2
	before := canvas()
	tester.Pinch(ui.Point{X: x, Y: y}, 2)
	if view.picture.zoom.Get() != 2 {
		t.Fatalf("捏合没有缩放画面：%g", view.picture.zoom.Get())
	}
	if bytes.Equal(before, canvas()) {
		t.Fatal("捏合缩放后画面没有重绘")
	}
	before = canvas()
	if err := tester.Click("下一区域"); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, canvas()) {
		t.Fatal("变化区域导航后画面没有重绘")
	}
	oldCenter := view.picture.center.Get().X
	tester.Scroll(ui.Point{X: x, Y: y}, 20, 0)
	if view.picture.center.Get().X == oldCenter {
		t.Fatal("触控板没有平移画面")
	}
	// 两侧使用相同变换，滚动与缩放不会让配对图片错位。
	left := picturePane(area, true, 0)
	right := picturePane(area, true, 1)
	visual := view.comparison().Pages[1].Visual
	ls, lx, ly := view.picture.transform(visual, left)
	rs, rx, ry := view.picture.transform(visual, right)
	if ls != rs || ly != ry || (rx-lx)-(right.X-left.X) > .01 {
		t.Fatal("两侧缩放或平移不同步")
	}
	view.choosePage(2)
	tester.Frame()
	if view.picture.images[0].bitmap != nil || view.picture.images[1].bitmap != nil {
		t.Fatal("换页后仍持有上一页解码图片")
	}
}

func TestNativeOverlaySliderAdjustsTargetOpacity(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	view.choosePage(1)
	tester := reportTester(&view, 1000, 700)
	view.picture.mode.Set(1)
	tester.Frame()
	if view.picture.overlay.Get() != 50 {
		t.Fatalf("叠加模式默认不透明度应为 50%%，实际 %g", view.picture.overlay.Get())
	}
	slider, ok := tester.Find(tr("overlayBlend"))
	if !ok || slider.W < 80 || slider.H < 12 {
		t.Fatalf("叠加模式缺少可用的不透明度滑杆：%+v", slider)
	}
	area, ok := tester.Find("页面画面")
	if !ok {
		t.Fatal("叠加模式缺少页面画面")
	}
	canvas := func() []byte {
		img := tester.Image()
		var out []byte
		for py := int(area.Y); py < int(area.Y+area.H); py++ {
			out = append(out, img.Pix[py*img.Stride+int(area.X)*4:py*img.Stride+int(area.X+area.W)*4]...)
		}
		return out
	}
	before := canvas()
	tester.ClickAt(ui.Point{X: slider.X + slider.W*.8, Y: slider.Y + slider.H/2})
	tester.Frame()
	if opacity := view.picture.overlay.Get(); opacity < 60 || opacity > 95 {
		t.Fatalf("拖动滑杆没有调整对比版不透明度：%g", opacity)
	}
	if bytes.Equal(before, canvas()) {
		t.Fatal("调整叠加不透明度后画面没有重绘")
	}
	view.picture.mode.Set(0)
	tester.Frame()
	if _, ok := tester.Find(tr("overlayBlend")); ok {
		t.Fatal("离开叠加模式后仍显示不透明度滑杆")
	}
}

func TestNativeFilesShowMovedXMLAndResourcePreviews(t *testing.T) {
	var view nativeReport
	view.setReport(nativeReportFixture(t), false)
	tester := reportTester(&view, 1000, 700)
	if err := tester.Click("内部文件"); err != nil {
		t.Fatal(err)
	}
	if len(view.fileRows) != 2 || view.fileRows[0].status != "moved" {
		t.Fatal("移动文件没有按前后路径配对")
	}
	if err := tester.Click("移动 · a.xml → b.xml"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(tester.Texts(), "\n"), "/Root/@Value") {
		t.Fatal("XML 字段差异没有显示")
	}
	if err := tester.Click("资源图片预览"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("返回文件清单"); err != nil {
		t.Fatal(err)
	}
	if view.file.Get() != -1 {
		t.Fatal("返回文件清单后仍选中文件")
	}
}

func TestStructureTextsPreservesEmptyLinesAndOmitsMissingSides(t *testing.T) {
	blocks := []compare.XMLViewBlock{{Lines: []compare.XMLViewLine{
		{BeforeNumber: 1, AfterNumber: 1, Before: "<root>", After: "<root>"},
		{BeforeNumber: 2, Before: "old"},
		{AfterNumber: 2, After: "new"},
		{BeforeNumber: 3, AfterNumber: 3},
	}}}
	before, after := structureTexts(blocks)
	if before != "<root>\nold\n\n" || after != "<root>\nnew\n\n" {
		t.Fatalf("结构对照还原错误：%q / %q", before, after)
	}
}
