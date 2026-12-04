//go:build (linux && !android) || darwin || windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStartupSelectsPDFiumWhenEitherPopplerToolIsMissing(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	for _, tools := range [][]string{nil, {"pdftotext"}, {"pdftoppm"}, {"pdftotext", "pdftoppm"}} {
		t.Run(strings.Join(tools, "+"), func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			for _, tool := range tools {
				if runtime.GOOS == "windows" {
					tool += ".exe"
				}
				// 文件只供路径发现；内容不可执行，检测不得尝试运行工具。
				if err := os.WriteFile(filepath.Join(dir, tool), []byte("路径检测占位文件"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			w := &window{status: msg("welcome")}
			w.detectPDFBackend()
			if len(tools) == 2 {
				if w.session.PDFBackend() != "poppler" || w.backendNotice != nil {
					t.Fatal("工具齐全时没有保留 Poppler，或显示了缺失提示")
				}
				return
			}
			if w.session.PDFBackend() != "pdfium" || w.backendNotice == nil {
				t.Fatal("缺少 Poppler 工具时没有选择 PDFium 并提示")
			}
			for _, tool := range []string{"pdftotext", "pdftoppm"} {
				found := strings.Contains(w.backendNotice(), tool)
				if found != !strings.Contains(strings.Join(tools, ","), tool) {
					t.Fatalf("提示中的缺失工具不正确：%s", w.backendNotice())
				}
			}
			if w.session.busy || w.cancel != nil {
				t.Fatal("启动检测触发了比较")
			}
		})
	}
}

func TestStartupBackendNoticeSurvivesStatusChangesAndClearsOnManualSelection(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	w := &window{status: msg("welcome")}
	w.detectPDFBackend()
	w.inputsReady()
	tester := ui.NewTester(w.draw, 780, 480)
	if !tester.HasText("已自动选择内嵌 PDFium") {
		t.Fatal("更改输入提示后丢失了自动选择提示", tester.Texts())
	}
	w.status = msg("preparing")
	t.Setenv("MYGO_LOCALE", "en")
	tester.Frame()
	if !tester.HasText("automatically selected embedded PDFium") || !tester.HasText("Preparing") {
		t.Fatal("比较准备状态覆盖了提示，或提示未随语言更新", tester.Texts())
	}
	if err := tester.Click("Poppler"); err != nil {
		t.Fatal(err)
	}
	if w.session.PDFBackend() != "poppler" || w.backendNotice != nil || w.cancel != nil {
		t.Fatal("手动选择没有清除提示、触发了比较或被自动切回")
	}
}
