package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPDFEmbedExternalFontsFlag(t *testing.T) {
	for _, tc := range []struct {
		flag string
		want bool
	}{
		{"", false},
		{"--pdf-embed-external-fonts", true},
		{"-pdf-embed-external-fonts", true},
		{"--pdf-embed-external-fonts=false", false},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			args := []string{"input.ofd", "output.pdf"}
			if tc.flag != "" {
				args = append([]string{tc.flag}, args...)
			}
			opts, err := parseArgs(args)
			if err != nil || opts.pdfEmbedExternalFonts != tc.want {
				t.Fatalf("回退字体选项 = %+v，错误 = %v", opts, err)
			}
		})
	}
}

func TestPDFEmbedExternalFontsFlagReachesSingleAndBatchOutput(t *testing.T) {
	const fixture = "../../testdata/ofdrw/999.ofd"
	input, err := os.ReadFile(fixture)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少样例 %s", fixture)
	}
	if err != nil {
		t.Fatal(err)
	}
	tool, err := exec.LookPath("pdffonts")
	if err != nil {
		t.Skip("缺少 pdffonts")
	}
	for _, batch := range []bool{false, true} {
		for _, embed := range []bool{false, true} {
			t.Run(fmt.Sprintf("batch=%t/embed=%t", batch, embed), func(t *testing.T) {
				root := t.TempDir()
				inputPath := filepath.Join(root, "input.ofd")
				if err := os.WriteFile(inputPath, input, 0o600); err != nil {
					t.Fatal(err)
				}
				outputPath := filepath.Join(root, "output.pdf")
				args := []string{"--format=pdf", "--page=1", fmt.Sprintf("--pdf-embed-external-fonts=%t", embed)}
				if batch {
					dir := filepath.Join(root, "out")
					args = append(args, "--input-dir", root, "--output-dir", dir)
					outputPath = filepath.Join(dir, "input.pdf")
				} else {
					args = append(args, inputPath, outputPath)
				}
				opts, err := parseArgs(args)
				if err != nil {
					t.Fatal(err)
				}
				if err := run(opts); err != nil {
					t.Fatal(err)
				}
				output, err := exec.CommandContext(t.Context(), tool, outputPath).Output()
				if err != nil {
					t.Fatal(err)
				}
				lines := bytes.Split(output, []byte{'\n'})
				count := 0
				for _, line := range lines[2:] {
					fields := strings.Fields(string(line))
					if len(fields) == 0 {
						continue
					}
					if len(fields) < 8 {
						t.Fatalf("无法解析 pdffonts 输出: %s", line)
					}
					if (fields[len(fields)-5] == "yes") != embed {
						t.Fatalf("回退字体内嵌状态不符合选项: %s", line)
					}
					count++
				}
				if count == 0 {
					t.Fatal("PDF 缺少字体")
				}
			})
		}
	}
}
