package office_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/converter"
)

func TestOfficeBytesAndReaderKeepFormatExtension(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("模拟 LibreOffice 使用 POSIX shell")
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "soffice")
	// 记录实际交给 LibreOffice 的输入后缀，再模拟工具失败以免依赖 PDF 生成。
	script := "#!/bin/sh\nfor arg do\ncase \"$arg\" in\n*/input.*) printf '%s' \"$arg\" > \"$(dirname \"$0\")/observed\" ;;\nesac\ndone\nexit 1\n"
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{"docx", "xlsx", "pptx", "rtf"} {
		for _, to := range []string{"pdf", "ofd"} {
			for _, useReader := range []bool{false, true} {
				t.Run(from+"/"+to+map[bool]string{false: "/bytes", true: "/reader"}[useReader], func(t *testing.T) {
					data := []byte("office input")
					var input any = data
					if useReader {
						input = bytes.NewReader(data)
					}
					err := converter.Convert(t.Context(), from, to, input, io.Discard,
						converter.WithSoffice(program), converter.WithTempDir(t.TempDir()))
					if err == nil {
						t.Fatal("模拟 LibreOffice 失败未返回错误")
					}
					observed, err := os.ReadFile(filepath.Join(dir, "observed"))
					if err != nil {
						t.Fatal(err)
					}
					if !strings.HasSuffix(string(observed), "/input."+from) {
						t.Fatalf("LibreOffice 收到错误的格式后缀: %s", observed)
					}
					if err := os.Remove(filepath.Join(dir, "observed")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
