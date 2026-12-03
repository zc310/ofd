package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/validator"
)

func TestThemeOptionUsesInferredDocumentFormat(t *testing.T) {
	input := filepath.Join(t.TempDir(), "input.ofd")
	if err := os.WriteFile(input, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"fluent2", "material", "material2", "material3", "carbon", "bootstrap5"} {
		opts, err := parseArgs([]string{"--theme", theme, "-o", "report.pdf", input}, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		if err := validateOptions(opts); err != nil || opts.theme != theme || opts.format != "pdf" {
			t.Fatalf("主题参数或格式推断错误: options=%+v err=%v", opts, err)
		}
	}
}

func TestInvalidThemeIsRejectedBeforeValidationAndPreservesOutput(t *testing.T) {
	output := filepath.Join(t.TempDir(), "report.out")
	if err := os.WriteFile(output, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ format, theme, message string }{
		{"pdf", "unknown", "不支持的报告主题"},
		{"json", "material", "--theme 只能"},
	} {
		var stdout, stderr bytes.Buffer
		code := run([]string{"--format", test.format, "--theme", test.theme, "-o", output, "missing.ofd"}, &stdout, &stderr)
		if code != exitUsage || stdout.Len() != 0 || !strings.Contains(stderr.String(), test.message) {
			t.Fatalf("无效主题未提前返回参数错误: code=%d stdout=%s stderr=%s", code, &stdout, &stderr)
		}
		data, err := os.ReadFile(output)
		if err != nil || string(data) != "existing" {
			t.Fatalf("参数错误覆盖了已有报告: data=%q err=%v", data, err)
		}
	}
}

func TestWriteReportForwardsThemeForBothDocumentFormats(t *testing.T) {
	for _, format := range []string{"ofd", "pdf"} {
		err := writeReport(&options{format: format, theme: "unknown", font: "missing.ttf"}, validator.Report{}, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "不支持的报告主题") {
			t.Fatalf("%s 未传递主题选项: %v", format, err)
		}
	}
}
