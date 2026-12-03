//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
)

func TestExportMatchesDisplayedReportAndCannotReplaceLinkedInput(t *testing.T) {
	for _, tool := range []string{"pdfinfo", "pdftotext", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("缺少 %s", tool)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "input.pdf")
	if err := os.WriteFile(path, testutil.MinimalPDF([]byte("BT /F1 12 Tf (Hello) Tj ET"), 160, 90), 0600); err != nil {
		t.Fatal(err)
	}
	var d Desktop
	if err := d.setFiles(0, []string{path, path}); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	d.serveReport(response, httptest.NewRequestWithContext(t.Context(), "GET", "/view?id="+strconv.FormatUint(id, 10), nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "1 页内容一致") || !strings.Contains(response.Body.String(), "data:image/png;base64,") || strings.Contains(response.Body.String(), dir) {
		t.Fatal("窗口报告缺少预览、结论，或包含输入路径")
	}
	output := filepath.Join(dir, "review.html")
	if err := d.save(id, output); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(data, response.Body.Bytes()) {
		t.Fatal("导出内容与当前窗口不一致", err)
	}
	linked := filepath.Join(dir, "linked.html")
	if err := os.Link(path, linked); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(d.save(id, linked), errOverwrite) {
		t.Fatal("报告覆盖了输入链接")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("重比取消：%v", err)
	}
	if err := d.save(id, output); err != nil {
		t.Fatalf("取消重比后导出上次报告：%v", err)
	}
	if err := d.Swap(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(d.save(id, output), errNoReport) {
		t.Fatal("交换输入后仍能导出旧报告")
	}
}
