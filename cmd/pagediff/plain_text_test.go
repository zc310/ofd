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
)

func textDesktop(t *testing.T) (*Desktop, uint64) {
	t.Helper()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "before.TXT"), filepath.Join(dir, "after.txt")}
	for i, text := range []string{"开头\n旧金额100\n" + strings.Repeat("共同文字\n", 20) + "旧结尾\n",
		"开头\n新金额200\n" + strings.Repeat("共同文字\n", 20) + "新结尾\n"} {
		if err := os.WriteFile(paths[i], []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := &Desktop{}
	if err := d.setFiles(0, paths); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return d, id
}

func TestPlainTextSessionKeepsPendingEncodingAndPreviousResultSeparate(t *testing.T) {
	d, id := textDesktop(t)
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	if !d.reportMatchesInputs() || reportVerdict(report) != tr("textsDifferent") {
		t.Fatal("文本报告结论或输入关联不正确")
	}
	if err := d.setPDFBackend("pdfium"); err != nil || !d.reportMatchesInputs() {
		t.Fatal("无关 PDF 后端使文本报告失效", err)
	}
	if err := d.setTextEncodings([2]string{"utf-16be", "auto"}); err != nil {
		t.Fatal(err)
	}
	if d.reportMatchesInputs() {
		t.Fatal("编码改变后仍显示当前结果")
	}
	if err := os.WriteFile(d.paths[0], []byte{1}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("不匹配的编码没有失败")
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("失败重比覆盖旧报告", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatal("取消错误不可识别", err)
	}
	if err := d.save(id, filepath.Join(t.TempDir(), "previous.html")); err != nil {
		t.Fatal("失败后无法导出旧文本报告", err)
	}
	if err := d.save(id, d.paths[0]); !errors.Is(err, errOverwrite) {
		t.Fatal("文本报告允许覆盖输入", err)
	}
	if err := d.Swap(); err != nil || d.TextEncodings() != [2]string{"auto", "utf-16be"} {
		t.Fatal("交换文件没有同时交换来源编码", err)
	}
	if err := d.clearFiles(); err != nil || d.TextEncodings() != [2]string{"auto", "auto"} {
		t.Fatal("新一组没有清空编码", err)
	}
}

func TestPlainTextNativeReviewSupportsThemesFoldingAndNavigationAtMinimumSize(t *testing.T) {
	d, id := textDesktop(t)
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		w := newWindow()
		w.reportID, w.status = id, msg("completed")
		w.session.paths, w.session.reportPaths = d.paths, d.paths
		w.session.report, w.session.id = report, id
		w.review.setReport(report, false)
		tester := ui.NewTester(w.draw, 780, 480)
		tester.SetDark(dark)
		if !tester.HasText(tr("textsDifferent")) || !tester.HasText(tr("baselineEncoding")) ||
			tester.HasText("Poppler") || tester.HasText(tr("documentPage")) || tester.HasText(tr("renderDPI")) ||
			tester.HasText(tr("internalFiles")) {
			t.Fatal("文本视图缺少结论或出现无关控件", tester.Texts())
		}
		body, ok := tester.Find(tr("textReview"))
		if !ok || body.H < 140 || body.Y+body.H > 480 {
			t.Fatalf("紧凑窗口没有保留可用的文本区域：%+v", body)
		}
		if err := tester.Click(tr("nextDifference")); err != nil {
			t.Fatal(err)
		}
		first := w.review.textBlock.Get()
		if first < 0 {
			t.Fatal("下一处差异没有定位文本块")
		}
		if err := tester.Click(tr("nextDifference")); err != nil || w.review.textBlock.Get() == first {
			t.Fatal("未定位到第二处差异", err)
		}
		if err := tester.Click(tr("previousDifference")); err != nil || w.review.textBlock.Get() != first {
			t.Fatal("上一处差异定位错误", err)
		}
		folded := len(w.review.textRows)
		if err := tester.Click(tr("expandEqualText")); err != nil || len(w.review.textRows) <= folded {
			t.Fatal("展开相同行未还原全文", err)
		}
		w.review.setReport(report, true)
		if !w.review.textExpanded.Get() || w.review.textBlock.Get() != first {
			t.Fatal("同组重比没有保留文本审阅位置")
		}
	}
}

func TestPlainTextCommandValidatesAndPassesEncodingBeforeLaunch(t *testing.T) {
	for _, args := range [][]string{
		{"--encoding-before", "unknown", "a.txt", "b.txt"},
		{"--encoding-before", "gb18030", "a.pdf", "b.txt"},
		{"--encoding-after", "utf-8"}, {"--dpi", "72", "a.txt", "b.txt"},
	} {
		var out, diagnostics bytes.Buffer
		code := command(args, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
			t.Fatal("无效文本参数启动了窗口")
			return nil
		})
		if code != 2 || diagnostics.Len() == 0 || out.Len() != 0 {
			t.Fatal("无效文本参数没有返回用法错误")
		}
	}
	var out, diagnostics bytes.Buffer
	code := command([]string{"--encoding-before", "GB18030", "a.TXT", "b.txt"}, &out, &diagnostics,
		func(paths []string, options compare.DocumentPairOptions) error {
			if paths[0] != "a.TXT" || options.TextEncodings != [2]string{"gb18030", "auto"} {
				t.Fatal("文本参数传递错误")
			}
			return nil
		})
	if code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatal("有效文本参数启动失败")
	}
}
