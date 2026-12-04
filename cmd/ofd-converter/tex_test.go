package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func TestTeXCLIUsesDocumentOutputAndGlobalPage(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.ofd")
	data, err := creator.Marshal(creator.Document{ID: "tex-cli", Pages: []creator.Page{{}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		args  []string
		count int
	}{
		{"extension", nil, 2},
		{"selected", []string{"-format", "tex", "--page", "2"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(dir, tc.name+".tex")
			args := append(append([]string{}, tc.args...), input, output)
			opts, err := parseArgs(args)
			if err != nil {
				t.Fatal(err)
			}
			opts.ctx = t.Context()
			if err := run(opts); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil || !bytes.HasPrefix(got, []byte("\\documentclass{article}\n")) ||
				bytes.Count(got, []byte("\\shipout\\hbox{")) != tc.count {
				t.Fatalf("TeX CLI 输出错误：%v\n%s", err, got)
			}
		})
	}
}
