package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/reader"
)

func TestExternalPDFCLIHelper(t *testing.T) {
	if len(os.Args) != 6 || os.Args[3] != "ofd-cli-helper" {
		return
	}
	input, output := os.Args[4], os.Args[5]
	lock := filepath.Join(filepath.Dir(input), "external-worker.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		t.Fatal("同时执行的外部命令超过限额:", err)
	}
	defer os.Remove(lock)
	time.Sleep(50 * time.Millisecond)

	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, data, 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "外部命令日志")
}

func writeExternalCLIConfig(t *testing.T, dir string) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`
providers:
  book: &convert
    command: %q
    args: ['-test.run=^TestExternalPDFCLIHelper$', '--', 'ofd-cli-helper', '{input}', '{output}']
  word: *convert
routes:
  .epub: book
  .docx: word
`, executable)
	path := filepath.Join(dir, "converters.yaml")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runExternalCLI(t *testing.T, args ...string) error {
	t.Helper()
	opts, err := parseArgs(args)
	if err != nil {
		t.Fatal(err)
	}
	opts.ctx = t.Context()
	return run(opts)
}

func TestExternalPDFCLISupportsNewAndOverriddenFormats(t *testing.T) {
	root := t.TempDir()
	config := writeExternalCLIConfig(t, root)
	inputDir := filepath.Join(root, "输入 文件")
	if err := os.Mkdir(inputDir, 0700); err != nil {
		t.Fatal(err)
	}
	data := testutil.MinimalPDF([]byte("10 10 5 5 re f"), 100, 100)
	for _, name := range []string{"book.EPUB", "document.docx", "original.pdf", "resource.bin"} {
		if err := os.WriteFile(filepath.Join(inputDir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	pdf := filepath.Join(root, "外部结果.pdf")
	if err := runExternalCLI(t, "-config", config, "--from", "epub", filepath.Join(inputDir, "resource.bin"), pdf); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(pdf); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("命令的 PDF 未被原样交付: %v", err)
	}

	outputDir := filepath.Join(root, "out")
	if err := runExternalCLI(t, "--config", config, "--format", "ofd", "--input-dir", inputDir, "--output-dir", outputDir,
		"--workers", "3", "--external-workers", "1"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"book.ofd", "document.ofd", "original.ofd"} {
		document, err := reader.Open(filepath.Join(outputDir, name))
		if err != nil {
			t.Fatalf("打开 %s: %v", name, err)
		}
		_, err = document.Page(0)
		document.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(outputDir, "resource.ofd")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("批量转换不应收集资源文件: %v", err)
	}
}

func TestExternalPDFCLIStrictImportPreservesExistingOutput(t *testing.T) {
	root := t.TempDir()
	config := writeExternalCLIConfig(t, root)
	input, output := filepath.Join(root, "book.epub"), filepath.Join(root, "book.ofd")
	if err := os.WriteFile(input, testutil.MinimalPDF([]byte("/Missing Do"), 100, 100), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	opts, err := parseArgs([]string{"--config", config, "--pdf-strict", input, output})
	if err != nil {
		t.Fatal(err)
	}
	var diagnostics bytes.Buffer
	opts.ctx, opts.diagnosticsWriter = t.Context(), &diagnostics
	if err := run(opts); !errors.Is(err, converter.ErrPDFImportUnsupported) {
		t.Fatalf("PDF 严格导入错误 = %v", err)
	}
	if !strings.Contains(diagnostics.String(), "resource.missing") {
		t.Fatalf("缺少 PDF 导入诊断: %q", diagnostics.String())
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "existing" {
		t.Fatalf("转换失败覆盖已有文件: %q, %v", got, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 3 {
		t.Fatalf("转换失败后仍有临时输出: %v, %v", entries, err)
	}
}

func TestExternalPDFCLIInvalidConfigIsUsageError(t *testing.T) {
	dir := t.TempDir()
	err := runExternalCLI(t, "--config", filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "book.epub"))
	if !errors.Is(err, ErrUsage) {
		t.Fatalf("无效配置应返回参数错误: %v", err)
	}
}
