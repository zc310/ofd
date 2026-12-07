//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

// checkDiagnostics 确认视图没有未跟踪的信号读取、依赖不变的副作用或在绑定中写信号。
func checkDiagnostics(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if reads := tester.Untracked(); len(reads) > 0 {
		t.Errorf("未跟踪的信号读取：%v", reads)
	}
	if effects := tester.StaticEffects(); len(effects) > 0 {
		t.Errorf("依赖永远不变的副作用：%v", effects)
	}
	if writes := tester.OwnedWrites(); len(writes) > 0 {
		t.Errorf("绑定或视图主体中写信号：%v", writes)
	}
}

func TestCommandValidatesMixedPageAndDPIBeforeLaunching(t *testing.T) {
	for _, args := range [][]string{
		{"--page", "0", "a.png", "b.pdf"}, {"--page", "10001", "a.ofd", "b.jpg"},
		{"--page", "abc", "a.png", "b.pdf"}, {"--dpi", "0", "a.png", "b.pdf"},
		{"--dpi", "301", "a.png", "b.pdf"}, {"--dpi", "NaN", "a.png", "b.pdf"},
		{"--dpi", "+Inf", "a.png", "b.ofd"}, {"--page", "2"},
		{"--page", "2", "a.pdf", "b.pdf"}, {"--dpi", "72", "a.png", "b.jpg"},
		{"--page", "2", "a.png", "b.txt"},
		{"--unknown"}, {"a.png"}, {"a.png", "b.pdf", "c.ofd"},
	} {
		var out, diagnostics bytes.Buffer
		called := false
		code := command(args, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
			called = true
			return nil
		})
		if code != 2 || called || out.Len() != 0 || diagnostics.Len() == 0 {
			t.Fatalf("无效参数没有在启动前报告用法错误：%v，退出码 %d", args, code)
		}
	}
}

func TestCommandPassesMixedOptionsAndKeepsHelpAndVersionHeadless(t *testing.T) {
	var out, diagnostics bytes.Buffer
	code := command([]string{"--page", "3", "--dpi", "96", "--", "-image.WEBP", "document.ofd"},
		&out, &diagnostics, func(paths []string, selected compare.DocumentPairOptions) error {
			if len(paths) != 2 || paths[0] != "-image.WEBP" || selected.DocumentPage != 3 || selected.DPI != 96 {
				t.Fatal("命令行没有传递文档页码、DPI 或 -- 后的文件路径")
			}
			return nil
		})
	if code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatal("有效命令行启动失败")
	}
	for _, args := range [][]string{{"--help"}, {"-h"}, {"--version"}, {"-v"}} {
		out.Reset()
		diagnostics.Reset()
		code = command(args, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
			t.Fatal("帮助或版本打开了窗口")
			return nil
		})
		if code != 0 || out.Len() == 0 || diagnostics.Len() != 0 {
			t.Fatalf("帮助或版本的输出和退出码不正确：%v", args)
		}
	}
	out.Reset()
	diagnostics.Reset()
	code = command(nil, &out, &diagnostics, func([]string, compare.DocumentPairOptions) error {
		return errors.New("启动失败")
	})
	if code != 1 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "启动失败") {
		t.Fatal("启动错误没有返回 1 或写入标准错误")
	}
}
