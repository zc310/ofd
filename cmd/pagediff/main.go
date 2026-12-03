//go:build (linux && !android) || darwin || windows

// PageDiff 在原生窗口中比较 OFD 和 PDF 并导出离线报告。
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zc310/ofd/internal/version"
)

func main() {
	os.Exit(command(os.Args[1:], os.Stdout, os.Stderr, launch))
}

func command(args []string, out, diagnostics io.Writer, start func([]string) error) int {
	const usage = "用法：pagediff [--] [基准文件 对比文件]　|　--help　|　--version（支持 OFD 和 PDF）"
	if len(args) == 1 {
		switch args[0] {
		case "--help", "-h":
			fmt.Fprintln(out, usage)
			return 0
		case "--version", "-v":
			fmt.Fprintln(out, "PageDiff v"+version.Version)
			return 0
		}
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	} else {
		for _, arg := range args {
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintln(diagnostics, usage)
				return 2
			}
		}
	}
	if len(args) != 0 && len(args) != 2 {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if err := start(args); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
