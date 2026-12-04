package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/internal/version"
	"github.com/zc310/ofd/pkg/compare"
)

func pdfInput(t *testing.T, text string) string {
	t.Helper()
	for _, tool := range []string{"pdftotext", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("缺少 %s: %v", tool, err)
		}
	}
	return minimalPDFInput(t, text)
}

func minimalPDFInput(t *testing.T, text string) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "input.pdf")
	content := []byte("BT /F1 12 Tf 12 45 Td (" + text + ") Tj ET")
	if err := os.WriteFile(filename, testutil.MinimalPDF(content, 160, 90), 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestPDFCLIHelpAndVersionUseStdout(t *testing.T) {
	for _, arg := range []string{"--help", "-h", "--version", "-v"} {
		var out, diagnostics bytes.Buffer
		if code := run([]string{arg}, &out, &diagnostics); code != 0 || out.Len() == 0 || diagnostics.Len() != 0 {
			t.Fatalf("%s: %d %s %s", arg, code, &out, &diagnostics)
		}
		if (arg == "--version" || arg == "-v") && strings.TrimSpace(out.String()) != version.Version {
			t.Fatal("没有使用统一版本号")
		}
	}
}

func TestPDFCLIStructureOnlyDifferenceControlsRegressionExit(t *testing.T) {
	a := pdfInput(t, "Hello")
	b := filepath.Join(t.TempDir(), "target.pdf")
	if err := os.WriteFile(b, testutil.MinimalPDF([]byte("BT /F1 12 Tf 12 45 Td (Hello) Tj ET q Q"), 160, 90), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		flags []string
		code  int
	}{
		{nil, 0}, {[]string{"--structure"}, 1}, {[]string{"--structure", "--fail-on-difference=false"}, 0},
	} {
		var out, diagnostics bytes.Buffer
		args := append([]string{"--profile", "regression", "--format", "json"}, test.flags...)
		if code := run(append(args, a, b), &out, &diagnostics); code != test.code || diagnostics.Len() != 0 {
			t.Fatalf("%v: %d %s", args, code, &diagnostics)
		}
		var r compare.Report
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		c := r.Comparisons[0]
		if !c.Equal || !c.PagesEqual || c.Pages[0].Visual.ChangedPixels != 0 {
			t.Fatal("页面判定受结构影响")
		}
		if len(test.flags) > 0 && (c.AllChecksEqual == nil || *c.AllChecksEqual || c.Pages[0].PDFStructure.Equal) {
			t.Fatal("缺少结构回归结果")
		}
	}
}

func TestPDFCLIReviewAndRegressionExitCodesAndJSON(t *testing.T) {
	a, b := pdfInput(t, "Amount 100"), pdfInput(t, "Amount 200")
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"--profile", "review", a, b}, 0},
		{[]string{"--profile", "regression", a, b}, 1},
		{[]string{"--profile", "regression", "--fail-on-difference=false", a, b}, 0},
		{[]string{"--fail-on-difference", a, b}, 1},
		{[]string{"--profile", "regression", a, a}, 0},
	}
	for _, test := range cases {
		var out, diagnostics bytes.Buffer
		args := append([]string{"--format", "json", "--visual=false"}, test.args...)
		if code := run(args, &out, &diagnostics); code != test.code || diagnostics.Len() != 0 {
			t.Fatalf("%v: %d %s", args, code, &diagnostics)
		}
		var report compare.Report
		if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.PDF == nil {
			t.Fatal("JSON 被诊断污染或缺少 PDF 规则", err)
		}
	}
}

func TestPDFCLIPDFiumBackendRunsWithoutPoppler(t *testing.T) {
	a, b := minimalPDFInput(t, "Amount 100"), minimalPDFInput(t, "Amount 200")
	// 隔离 PATH 后 PDFium 仍应完成文字提取和渲染；仅 Fontconfig 等可选环境信息不可用。
	t.Setenv("PATH", t.TempDir())
	var out, diagnostics bytes.Buffer
	if code := run([]string{"--pdf-backend", "pdfium", "--progress", "--format", "json", a, b}, &out, &diagnostics); code != 0 {
		t.Fatalf("PDFium 比较失败: %d %s", code, &diagnostics)
	}
	var report compare.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.PDF == nil || report.PDF.Backend != "pdfium" || report.PDF.Tools["pdfium"] == "" {
		t.Fatalf("报告没有记录 PDFium 后端: %+v", report.PDF)
	}
	if report.Environment == nil || !strings.Contains(report.Environment.Renderers["PDF"], "PDFium") {
		t.Fatalf("环境报告没有记录 PDFium: %+v", report.Environment)
	}
	if !strings.Contains(diagnostics.String(), "初始化 PDFium") || !strings.Contains(diagnostics.String(), "渲染页面") {
		t.Fatalf("PDFium 进度文案不完整: %s", &diagnostics)
	}
	if strings.Contains(out.String(), "pdf-compare:") {
		t.Fatal("进度写入了标准输出")
	}
}

func TestPDFCLIWritesHTMLAndJSONFromSameComparison(t *testing.T) {
	a, b := pdfInput(t, "Amount 100"), pdfInput(t, "Amount 200")
	dir := t.TempDir()
	html, jsonFile := filepath.Join(dir, "report.html"), filepath.Join(dir, "report.json")
	var out, diagnostics bytes.Buffer
	if code := run([]string{"-o", html, "--json-output", jsonFile, a, b}, &out, &diagnostics); code != 0 || out.Len() != 0 || diagnostics.Len() != 0 {
		t.Fatalf("%d %s %s", code, &out, &diagnostics)
	}
	data, err := os.ReadFile(html)
	if err != nil || !bytes.Contains(data, []byte("PDF 对比报告")) || !bytes.Contains(data, []byte(`class="text-region-map before"`)) {
		t.Fatal("HTML 缺少标题或文字位置", err)
	}
	data, err = os.ReadFile(jsonFile)
	if err != nil {
		t.Fatal(err)
	}
	var report compare.Report
	if err := json.Unmarshal(data, &report); err != nil || report.Comparisons[0].Equal {
		t.Fatal("额外 JSON 缺少差异", err)
	}
	out.Reset()
	if code := run([]string{"--ignore-region", "0:0,0,100,100", "--fail-on-difference", a, b}, &out, &diagnostics); code != 0 {
		t.Fatalf("忽略规则没有传入引擎: %d %s", code, &diagnostics)
	}
}

func TestPDFCLIUsageErrorsPrecedeInputAccessAndRuntimeFailures(t *testing.T) {
	cases := [][]string{
		{}, {"one.pdf"}, {"--unknown"},
		{"--profile", "unknown", "a.pdf", "b.pdf"},
		{"--pdf-backend", "native", "a.pdf", "b.pdf"},
		{"--dpi", "NaN", "a.pdf", "b.pdf"},
		{"--timeout", "-1s", "a.pdf", "b.pdf"},
		{"--timeout", "bad", "a.pdf", "b.pdf"},
		{"--pages", "0", "a.pdf", "b.pdf"},
		{"--ignore-region", "1:0,NaN,10,10", "a.pdf", "b.pdf"},
		{"--ignore-region", "bad", "a.pdf", "b.pdf"},
		{"--page-map", "1:1", "--profile", "regression", "a.pdf", "b.pdf"},
		{"--format", "pdf", "a.pdf", "b.pdf"},
		{"--json-output", "-", "a.pdf", "b.pdf"},
		{"-o", "same.json", "--json-output", "same.json", "a.pdf", "b.pdf"},
	}
	for _, args := range cases {
		var out, diagnostics bytes.Buffer
		if code := run(args, &out, &diagnostics); code != 2 || out.Len() != 0 || diagnostics.Len() == 0 {
			t.Fatalf("%v: %d %s %s", args, code, &out, &diagnostics)
		}
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"missing.pdf", "other.pdf"}, &out, &diagnostics); code != 3 || out.Len() != 0 {
		t.Fatalf("运行错误未返回 3: %d %s", code, &diagnostics)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if code := runContext(ctx, []string{"a.pdf", "b.pdf"}, &out, &diagnostics); code != 3 {
		t.Fatalf("取消未返回 3: %d", code)
	}
}

func TestPDFCLIProgressOnlyUsesStderrAndKeepsJSONReadable(t *testing.T) {
	a, b := pdfInput(t, "before"), pdfInput(t, "after")
	var out, diagnostics bytes.Buffer
	if code := run([]string{"--progress", "--timeout", "30s", "--format", "json", a, b}, &out, &diagnostics); code != 0 {
		t.Fatalf("进度比较失败: %d %s", code, &diagnostics)
	}
	var report compare.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Comparisons[0].Equal {
		t.Fatal("进度污染了 JSON 或影响差异判定", err)
	}
	for _, stage := range []string{"检查 Poppler", "读取输入", "检查文档", "提取文字", "比较页面", "渲染页面", "写入报告", "完成", "第 1/1 页"} {
		if !strings.Contains(diagnostics.String(), stage) {
			t.Fatalf("标准错误缺少阶段或页码 %q: %s", stage, &diagnostics)
		}
	}
}

type cancelReportWriter struct {
	cancel context.CancelFunc
	writes int
}

func (w *cancelReportWriter) Write(data []byte) (int, error) {
	w.writes++
	w.cancel()
	return len(data), nil
}

func TestPDFCLIHonorsCancellationDuringReportOutput(t *testing.T) {
	input := pdfInput(t, "report output")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := &cancelReportWriter{cancel: cancel}
	var diagnostics bytes.Buffer
	if code := runContext(ctx, []string{"--visual=false", "--format", "json", input, input}, out, &diagnostics); code != 3 || out.writes != 1 || !strings.Contains(diagnostics.String(), context.Canceled.Error()) {
		t.Fatalf("报告写入期间未停止响应取消: %d，写入 %d 次，%s", code, out.writes, &diagnostics)
	}
}

func TestPDFCLITimeoutStopsRunningToolCleansSnapshotAndKeepsExistingReport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("外部工具阻塞模拟需要 POSIX shell")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skipf("缺少阻塞模拟工具 sleep: %v", err)
	}
	dir := t.TempDir()
	input, reportFile := filepath.Join(dir, "input.pdf"), filepath.Join(dir, "report.html")
	if err := os.WriteFile(input, testutil.MinimalPDF(nil, 160, 90), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reportFile, []byte("existing report"), 0600); err != nil {
		t.Fatal(err)
	}
	tools, snapshots := filepath.Join(dir, "tools"), filepath.Join(dir, "snapshots")
	for _, path := range []string{tools, snapshots} {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	started := filepath.Join(dir, "started")
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }
	script := "#!/bin/sh\nif [ \"$1\" = -v ]; then printf 'test Poppler\\n'; exit 0; fi\n" +
		"printf started > " + quote(started) + "\nexec " + quote(sleep) + " 30\n"
	for _, tool := range []string{"pdftotext"} {
		if err := os.WriteFile(filepath.Join(tools, tool), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools)
	t.Setenv("TMPDIR", snapshots)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out, diagnostics bytes.Buffer
	begin := time.Now()
	code := runContext(ctx, []string{"--visual=false", "--timeout", "500ms", "-o", reportFile, input, input}, &out, &diagnostics)
	if code != 3 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "处理超时") || time.Since(begin) >= 3*time.Second {
		t.Fatalf("运行中的工具未及时超时退出: %d %s", code, &diagnostics)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatalf("测试未进入阻塞的文档检查阶段: %v", err)
	}
	data, err := os.ReadFile(reportFile)
	if err != nil || string(data) != "existing report" {
		t.Fatalf("超时覆盖了已有报告: %q %v", data, err)
	}
	entries, err := os.ReadDir(snapshots)
	if err != nil || len(entries) != 0 {
		t.Fatalf("超时后遗留快照: %v %v", entries, err)
	}
}

func TestPDFCLIReportsCannotOverwriteInputsOrLinks(t *testing.T) {
	input := pdfInput(t, "protected")
	dir := t.TempDir()
	hardlink, symlink := filepath.Join(dir, "hardlink.pdf"), filepath.Join(dir, "symlink.pdf")
	if err := os.Link(input, hardlink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(input, symlink); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{input, hardlink, symlink} {
		for _, flag := range []string{"--output", "--json-output"} {
			var out, diagnostics bytes.Buffer
			if code := run([]string{flag, output, input, input}, &out, &diagnostics); code != 2 {
				t.Fatalf("覆盖输入未拒绝: %s %s: %d %s", flag, output, code, &diagnostics)
			}
		}
	}
}

func TestPDFCLIRejectsReportsSharingNewDestinationThroughSymlinkedDirectory(t *testing.T) {
	dir := t.TempDir()
	reports := filepath.Join(dir, "reports")
	alias := filepath.Join(dir, "reports-link")
	if err := os.Mkdir(reports, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(reports, alias); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	code := run([]string{
		"--output", filepath.Join(reports, "report.out"),
		"--json-output", filepath.Join(alias, "report.out"),
		"a.pdf", "b.pdf",
	}, &out, &diagnostics)
	if code != 2 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "主报告和额外 JSON 必须使用不同路径") {
		t.Fatalf("目录符号链接掩盖的报告路径冲突未在读取输入前拒绝: %d %s %s", code, &out, &diagnostics)
	}
	entries, err := os.ReadDir(reports)
	if err != nil || len(entries) != 0 {
		t.Fatalf("路径冲突生成了报告文件: %v %v", entries, err)
	}
}

func TestPDFCLIReportWriteFailureKeepsExistingReportAndRemovesTemporaryFile(t *testing.T) {
	a, b := pdfInput(t, "before"), pdfInput(t, "after")
	// 这个测试只验证报告替换；字体目录大小不应使它提前耗尽数据预算。
	tools := t.TempDir()
	for _, name := range []string{"pdftotext"} {
		program, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(program, filepath.Join(tools, filepath.Base(program))); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools)
	dir := t.TempDir()
	filename := filepath.Join(dir, "report.html")
	original := []byte("existing report")
	if err := os.WriteFile(filename, original, 0600); err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	if code := run([]string{"--visual=false", "--max-report-bytes", "10000", "-o", filename, a, b}, &out, &diagnostics); code != 3 || out.Len() != 0 {
		t.Fatalf("报告输出预算失败未返回运行错误: %d %s", code, &diagnostics)
	}
	if !strings.Contains(diagnostics.String(), "报告输出") {
		t.Fatalf("测试未进入报告写入阶段: %s", &diagnostics)
	}
	data, err := os.ReadFile(filename)
	if err != nil || !bytes.Equal(data, original) {
		t.Fatal("写入失败覆盖了已有报告", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("写入失败遗留临时报告", err)
	}
}
