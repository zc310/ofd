package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarkdownCLIDefaultsToCodeHighlight(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "code.md"), filepath.Join(dir, "code.ofd")
	if err := os.WriteFile(input, []byte("```go\nreturn 42\n```\n"), 0600); err != nil {
		t.Fatal(err)
	}
	opts, err := parseArgs([]string{input, output})
	if err != nil {
		t.Fatal(err)
	}
	if err := run(opts); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, file := range z.File {
		if !strings.HasSuffix(file.Name, "/Content.xml") {
			continue
		}
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `Value="207 34 46"`) {
			return
		}
	}
	t.Fatal("CLI 未对 Go 关键字使用 GitHub 主题颜色")
}
