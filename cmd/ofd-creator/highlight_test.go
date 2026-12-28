package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFlowCLIDefaultsToCodeHighlight(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "code.yaml"), filepath.Join(dir, "code.ofd")
	source := "version: 1\ndocument:\n  id: code\nflow:\n  blocks:\n    - type: code\n      code_lang: go\n      text: return 42\n"
	if err := os.WriteFile(input, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-i", input, "-o", output}, &stdout, &stderr); code != 0 {
		t.Fatalf("创建失败: %d %s", code, stderr.String())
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
