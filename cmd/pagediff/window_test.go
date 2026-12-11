//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

func windowWithPreviousPair(t *testing.T) (*window, [4]string) {
	t.Helper()
	dir := t.TempDir()
	var paths [4]string
	for i, name := range []string{"原基准.ofd", "原对比.ofd", "新基准.ofd", "新对比.ofd"} {
		paths[i] = filepath.Join(dir, name)
		// 只选择文件，不应读取文档内容或启动比较。
		if err := os.WriteFile(paths[i], []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	report := nativeReportFixture(t)
	report.Comparisons[0].PDFStructure = &compare.PDFStructureResult{ChangedPages: 1}
	report.Inputs[0].Name, report.Inputs[1].Name = "原基准.ofd", "原对比.ofd"
	pair := [2]string{paths[0], paths[1]}
	w := newWindow()
	w.session = Desktop{paths: pair, reportPaths: pair, report: report, id: 1}
	w.reportID, w.status = 1, msg("completed")
	w.review.setReport(report, false)
	return w, paths
}

func TestMainToolbarAccessibleInCompactWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		w, _ := windowWithPreviousPair(t)
		tester := ui.NewTester(w.draw, 780, 480)
		tester.SetDark(dark)
		tester.UseScreenReader()
		found := false
		for _, node := range tester.Access().Nodes {
			if node.Role == ui.RoleToolbar && node.Label == tr("appTitle") {
				found = true
			}
		}
		if !found {
			t.Fatalf("深色主题 %t：页头缺少具名工具栏", dark)
		}
		if err := tester.Click(tr("newComparison")); err != nil {
			t.Fatalf("深色主题 %t：无法使用新一组：%v", dark, err)
		}
		if w.reportID != 0 {
			t.Fatalf("深色主题 %t：新一组没有清空报告", dark)
		}
	}
}

func TestWindowWaitsForStartWhenReplacingEachFileOfPreviousPair(t *testing.T) {
	w, paths := windowWithPreviousPair(t)
	tester := ui.NewTester(w.draw, 780, 480)
	if !tester.HasText("重新比较") {
		t.Fatal("原文件组没有提供重新比较入口")
	}
	previous := w.review.report
	for i := range 2 {
		w.selectFiles(i, []string{paths[i+2]})
		tester.Frame()
		if w.cancel != nil || w.session.busy {
			t.Fatal("只替换一侧文件就启动了比较")
		}
		if w.reportID != 1 || w.review.report != previous {
			t.Fatal("准备另一组文件时丢失了上次报告")
		}
		if !tester.HasText("开始比较") || !tester.HasText("当前显示上次比较结果") {
			t.Fatal("没有提示等待手动比较，或没有标明上次报告")
		}
	}
	if w.session.paths != [2]string{paths[2], paths[3]} || w.session.reportMatchesInputs() {
		t.Fatal("没有准备好新文件组，或误认为旧报告对应新文件")
	}
	if current, err := w.session.result(1); err != nil || current != previous {
		t.Fatal("更换文件后不能读取显示中的上次报告", err)
	}
}

func TestWindowSwapAndNewGroupWaitForExplicitComparison(t *testing.T) {
	w, paths := windowWithPreviousPair(t)
	tester := ui.NewTester(w.draw, 780, 480)
	if err := tester.Click("交换"); err != nil {
		t.Fatal(err)
	}
	if w.cancel != nil || w.session.busy || w.session.paths != [2]string{paths[1], paths[0]} {
		t.Fatal("交换文件时自动比较，或没有交换待比较的两侧")
	}
	if w.reportID != 1 || !tester.HasText("当前显示上次比较结果") {
		t.Fatal("交换文件后没有保留并标明上次报告")
	}
	if err := tester.Click("新一组"); err != nil {
		t.Fatal(err)
	}
	if w.session.Names() != [2]string{} || w.reportID != 0 || w.review.report != nil {
		t.Fatal("新一组没有清空文件选择和报告")
	}
	if _, err := w.session.result(1); !errors.Is(err, errNoReport) {
		t.Fatal("新一组仍能取到清空前的报告", err)
	}
	w.selectFiles(0, []string{paths[2], paths[3]})
	tester.Frame()
	if w.cancel != nil || w.session.busy || !tester.HasText("开始比较") {
		t.Fatal("一次选择两份文件没有等待手动开始比较")
	}
	if tester.HasText("当前显示上次比较结果") {
		t.Fatal("新一组清空后仍显示旧报告提示")
	}
	checkDiagnostics(t, tester)
}

func TestNewGroupReturnsAfterComparison(t *testing.T) {
	w, _ := windowWithPreviousPair(t)
	tester := ui.NewTester(w.draw, 780, 480)
	if err := tester.Click("新一组"); err != nil {
		t.Fatal(err)
	}
	// 比较中页头可能因窗口尺寸变化重建，结束后必须恢复新一组入口。
	w.cancel = func() {}
	w.changed()
	tester.Resize(840, 870)
	tester.Frame()
	w.cancel = nil
	w.changed()
	tester.Frame()
	if !tester.HasText("新一组") {
		t.Fatal("比较结束后新一组入口没有恢复", tester.Texts())
	}
	if err := tester.Click("新一组"); err != nil {
		t.Fatal("比较结束后无法点击新一组", err)
	}
}

func TestPendingPairExportKeepsPreviousReportAndProtectsBothInputPairs(t *testing.T) {
	w, paths := windowWithPreviousPair(t)
	var expected bytes.Buffer
	if err := compare.WriteReport(&expected, w.review.report, "html"); err != nil {
		t.Fatal(err)
	}
	w.selectFiles(0, paths[2:])
	for _, path := range paths {
		if err := w.session.save(1, path); !errors.Is(err, errOverwrite) {
			t.Fatalf("导出上次报告没有保护输入 %s：%v", path, err)
		}
	}
	output := filepath.Join(t.TempDir(), "previous.html")
	if err := w.session.save(1, output); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, expected.Bytes()) {
		t.Fatal("导出的上次报告混入了待比较文件的数据")
	}
}

func TestWindowInvalidSelectionLeavesPreviousPairAndReport(t *testing.T) {
	w, paths := windowWithPreviousPair(t)
	w.selectFiles(0, []string{filepath.Join(t.TempDir(), "missing.ofd")})
	if w.session.paths != [2]string{paths[0], paths[1]} || !w.session.reportMatchesInputs() {
		t.Fatal("选择无效文件改动了原文件组或报告关联")
	}
	if w.reportID != 1 || w.cancel != nil {
		t.Fatal("选择无效文件清除了报告或启动了比较")
	}
}

func TestWindowPDFBackendSwitchWaitsForComparisonAndMarksPreviousResult(t *testing.T) {
	w, _ := windowWithPreviousPair(t)
	w.session.report.PDF = &compare.PDFSettings{Backend: "poppler"}
	for i := range w.session.report.Inputs {
		w.session.report.Inputs[i].Format = "pdf"
	}
	w.session.reportBackend = "poppler"
	tester := ui.NewTester(w.draw, 840, 870)
	if !tester.HasText("PDF 后端") {
		t.Fatal("页头缺少 PDF 后端选择")
	}
	if err := tester.Click("PDFium"); err != nil {
		t.Fatal(err)
	}
	if w.session.PDFBackend() != "pdfium" || w.session.busy || w.cancel != nil {
		t.Fatal("切换后端没有保存选择，或自动启动了比较")
	}
	if !tester.HasText("当前显示上次比较结果") || w.review.report.PDF.Backend != "poppler" {
		t.Fatal("切换后端改写了报告，或没有标记上次结果")
	}
}
