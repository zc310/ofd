package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func TestPSCLIUsesDocumentOutputAndGlobalPage(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "input.ofd")
	data, err := creator.Marshal(creator.Document{ID: "ps-cli", Pages: []creator.Page{{}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want []byte
	}{
		{"extension", nil, []byte("%%Pages: 2\n")},
		{"selected", []string{"-format", "ps", "--page", "2"}, []byte("%%Pages: 1\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := filepath.Join(dir, tc.name+".ps")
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
			if err != nil || !bytes.HasPrefix(got, []byte("%!PS-Adobe-3.0\n")) || !bytes.Contains(got, tc.want) {
				t.Fatalf("PS CLI 输出错误：%v\n%s", err, got)
			}
		})
	}
}
