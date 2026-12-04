//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/compare"
)

func TestExportMatchesDisplayedReportAndCannotReplaceLinkedInput(t *testing.T) {
	for _, tool := range []string{"pdftotext", "pdftoppm"} {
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
	report, err := d.result(id)
	if err != nil {
		t.Fatal(err)
	}
	if !d.reportMatchesInputs() {
		t.Fatal("成功报告没有关联本次输入文件")
	}
	if reportVerdict(report) != "1 页内容一致" || report.Comparisons[0].Pages[0].Visual.BeforePNG == "" || report.Inputs[0].Name != "input.pdf" {
		t.Fatal("原生报告缺少预览、结论，或包含输入路径")
	}
	var expected bytes.Buffer
	if err := compare.WriteReport(&expected, report, "html"); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "review.html")
	if err := d.save(id, output); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(output)
	if err != nil || !bytes.Equal(data, expected.Bytes()) || strings.Contains(string(data), dir) {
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
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("取消重比后丢失原生报告", err)
	}
	// HTML 延迟到导出时生成，写入失败必须保留已有产物。
	limit := report.Options.MaxReportBytes
	report.Options.MaxReportBytes = 1
	if err := d.save(id, output); err == nil {
		t.Fatal("导出没有执行报告预算检查")
	}
	if current, err := os.ReadFile(output); err != nil || !bytes.Equal(current, data) {
		t.Fatal("导出失败覆盖了已有报告", err)
	}
	report.Options.MaxReportBytes = limit
	pending := filepath.Join(dir, "pending.pdf")
	if err := os.WriteFile(pending, testutil.MinimalPDF([]byte("BT /F1 12 Tf (Changed) Tj ET"), 160, 90), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.setFiles(0, []string{pending}); err != nil {
		t.Fatal(err)
	}
	if d.reportMatchesInputs() {
		t.Fatal("更换一侧文件后把上次报告误认为当前比较结果")
	}
	if _, err := d.compare(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("新文件组取消比较：%v", err)
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("新文件组取消比较后丢失上次报告", err)
	}
	if err := d.save(id, linked); !errors.Is(err, errOverwrite) {
		t.Fatal("更换待比较文件后没有保护上次比较的输入链接", err)
	}
	if err := d.Swap(); err != nil {
		t.Fatal(err)
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("交换待比较文件后丢失上次报告", err)
	}
	if err := d.save(id, output); err != nil {
		t.Fatalf("交换待比较文件后不能导出上次报告：%v", err)
	}
	if err := d.clearFiles(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(d.save(id, output), errNoReport) {
		t.Fatal("开始新一组后仍能导出旧报告")
	}
	if _, err := d.result(id); !errors.Is(err, errNoReport) {
		t.Fatal("开始新一组后仍能读取旧报告")
	}
}

func TestPDFiumSelectionKeepsDisplayedReportUntilRecomparison(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	path := filepath.Join(t.TempDir(), "input.pdf")
	if err := os.WriteFile(path, testutil.MinimalPDF([]byte("BT /F1 12 Tf 12 45 Td (Hello) Tj ET"), 160, 90), 0600); err != nil {
		t.Fatal(err)
	}
	var d Desktop
	if err := d.setPDFBackend("pdfium"); err != nil {
		t.Fatal(err)
	}
	if err := d.setFiles(0, []string{path, path}); err != nil {
		t.Fatal(err)
	}
	id, err := d.compare(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	report, err := d.result(id)
	if err != nil || report.PDF.Backend != "pdfium" || !d.reportMatchesInputs() {
		t.Fatalf("所选 PDFium 后端没有进入当前报告: %v", err)
	}
	if err := d.setPDFBackend("poppler"); err != nil {
		t.Fatal(err)
	}
	if d.reportMatchesInputs() {
		t.Fatal("切换后端后旧报告仍被标为当前结果")
	}
	if current, err := d.result(id); err != nil || current != report || current.PDF.Backend != "pdfium" {
		t.Fatal("切换后端改写或丢失显示中的报告", err)
	}
	if _, err := d.compare(t.Context(), nil); err == nil {
		t.Fatal("显式 Poppler 缺失时没有失败")
	}
	if current, err := d.result(id); err != nil || current != report {
		t.Fatal("新后端失败后丢失上次报告", err)
	}
}
