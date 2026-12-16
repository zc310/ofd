package external_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/converter/import/external"
	"github.com/zc310/ofd/pkg/reader"
)

// 通过测试进程模拟外部工具，使 Windows 和 Unix 都能执行同一组测试。
func TestExternalPDFHelper(t *testing.T) {
	if len(os.Args) != 7 || os.Args[3] != "ofd-external-helper" {
		return
	}
	mode := os.Args[4]
	input, output := strings.TrimPrefix(os.Args[5], "--in="), os.Args[6]
	if !filepath.IsAbs(input) || !filepath.IsAbs(output) {
		t.Fatalf("工具应收到绝对路径: %q, %q", input, output)
	}
	switch mode {
	case "missing":
		fmt.Fprintln(os.Stderr, "模拟命令没有输出")
		return
	case "missing-large":
		_, _ = io.WriteString(os.Stderr, strings.Repeat("x", 1<<20))
		return
	case "timeout":
		time.Sleep(10 * time.Second)
		return
	case "exclusive":
		lock := filepath.Join(filepath.Dir(input), "provider.lock")
		if err := os.Mkdir(lock, 0700); err != nil {
			t.Fatal("共享后端发生并行执行:", err)
		}
		defer os.Remove(lock)
		time.Sleep(50 * time.Millisecond)
	}

	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "invalid" {
		data = []byte("%PDF-1.7\ninvalid")
	}
	if err := os.WriteFile(output, data, 0600); err != nil {
		t.Fatal(err)
	}
	if mode == "exit" {
		t.Error("模拟命令报错")
	}
}

func testConfig(t *testing.T, mode, timeout string) *external.Config {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	config, err := external.ParseConfig(strings.NewReader(fmt.Sprintf(`
providers:
  fake:
    command: %q
    args: ['-test.run=^TestExternalPDFHelper$', '--', 'ofd-external-helper', %q, '--in={input}', '{output}']
    max_concurrency: 1
    timeout: %s
routes:
  .epub: fake
  .docx: fake
`, executable, mode, timeout)))
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestExternalPDFReturnsPDFAndImportsOFD(t *testing.T) {
	config := testConfig(t, "copy", "10s")
	useConfig := converter.WithExternalPDFRoutes(config.Route)
	data := testutil.MinimalPDF([]byte("1 1 10 10 re f"), 100, 100)
	path := filepath.Join(t.TempDir(), "带空格 {output}.EPUB")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var pdf bytes.Buffer
	if err := converter.Convert(t.Context(), "", "pdf", path, &pdf, useConfig); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pdf.Bytes(), data) {
		t.Fatal("直接输出 PDF 改变了命令生成的字节")
	}

	var ofd bytes.Buffer
	if err := converter.Convert(t.Context(), "epub", "ofd", bytes.NewReader(data), &ofd, useConfig); err != nil {
		t.Fatal(err)
	}
	document, err := reader.Open(ofd.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer document.Close()
	if _, err := document.Page(0); err != nil {
		t.Fatal(err)
	}
	if err := converter.Convert(t.Context(), "", "pdf", path, io.Discard); err == nil {
		t.Fatal("未传入配置的转换识别了自定义扩展名")
	}
}

func TestExternalPDFRejectsMissingInvalidAndFailedCommandOutput(t *testing.T) {
	for _, test := range []struct{ mode, want string }{
		{"missing", "模拟命令没有输出"},
		{"missing-large", "外部命令未生成有效的 PDF"},
		{"invalid", "未生成有效的 PDF"},
		{"exit", "模拟命令报错"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			config := testConfig(t, test.mode, "10s")
			var output bytes.Buffer
			input := testutil.MinimalPDF(nil, 100, 100)
			err := converter.Convert(t.Context(), "epub", "pdf", input, &output, converter.WithExternalPDFRoutes(config.Route))
			if err == nil || !strings.Contains(err.Error(), `"fake"`) || !strings.Contains(err.Error(), test.want) || output.Len() != 0 {
				t.Fatalf("转换错误 = %v，输出长度 = %d", err, output.Len())
			}
			if test.mode == "missing-large" && len(err.Error()) > 70<<10 {
				t.Fatalf("大规模命令日志未被限制，错误长度 = %d", len(err.Error()))
			}
		})
	}
}

func TestExternalPDFRespectsInputBudgetAndCleansUpAfterTimeout(t *testing.T) {
	input := testutil.MinimalPDF(nil, 100, 100)
	config := testConfig(t, "copy", "10s")
	for _, to := range []string{"pdf", "ofd"} {
		err := converter.Convert(t.Context(), "epub", to, input, io.Discard,
			converter.WithExternalPDFRoutes(config.Route),
			converter.WithPDFImportOptions(converter.PDFImportOptions{Limits: converter.PDFImportLimits{MaxInputBytes: 4}}))
		if !errors.Is(err, converter.ErrPDFImportLimitExceeded) {
			t.Fatalf("%s 目标的超限错误 = %v", to, err)
		}
	}

	config = testConfig(t, "timeout", "100ms")
	tempDir := t.TempDir()
	err := converter.Convert(t.Context(), "epub", "ofd", input, io.Discard,
		converter.WithExternalPDFRoutes(config.Route), converter.WithTempDir(tempDir))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("超时错误 = %v", err)
	}
	entries, err := os.ReadDir(tempDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("超时后临时目录未清理: %v, %v", entries, err)
	}
}

func TestExternalPDFRoutesShareProviderConcurrency(t *testing.T) {
	config := testConfig(t, "exclusive", "10s")
	dir := t.TempDir()
	start := make(chan struct{})
	var workers sync.WaitGroup
	for _, name := range []string{"book.epub", "document.docx"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, testutil.MinimalPDF(nil, 100, 100), 0600); err != nil {
			t.Fatal(err)
		}
		workers.Go(func() {
			<-start
			err := converter.Convert(t.Context(), "", "pdf", path, io.Discard, converter.WithExternalPDFRoutes(config.Route))
			if err != nil {
				t.Error(err)
			}
		})
	}
	close(start)
	workers.Wait()
}
