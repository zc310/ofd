package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/zc310/ofd/pkg/converter"
	pdfimport "github.com/zc310/ofd/pkg/converter/import/pdf"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/reader"
	"golang.org/x/image/font/gofont/goregular"
)

func mergeCLIInputs(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	var paths [2]string
	for i, text := range []string{"First", "Second"} {
		data, err := creator.Marshal(creator.Document{
			ID: text, Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}},
			Pages: []creator.Page{{Items: []creator.Item{
				creator.Text{X: 10, Y: 10, Width: 100, Height: 10, Font: "Go", Size: 4, Value: text},
			}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		extension := ".ofd"
		if i == 1 {
			var pdf bytes.Buffer
			if err := converter.Convert(t.Context(), "ofd", "pdf", data, &pdf); err != nil {
				t.Fatal(err)
			}
			data, extension = pdf.Bytes(), ".pdf"
		}
		paths[i] = filepath.Join(dir, text+extension)
		if err := os.WriteFile(paths[i], data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths[0], paths[1]
}

func TestMergeCLICombinesOFDAndPDFByOutputFormat(t *testing.T) {
	ofd, pdf := mergeCLIInputs(t)
	for _, format := range []string{"pdf", "ofd"} {
		for _, test := range []struct {
			name   string
			inputs []string
			texts  []string
		}{
			{"ofd", []string{ofd, ofd}, []string{"First", "First"}},
			{"pdf", []string{pdf, pdf}, []string{"Second", "Second"}},
			{"mixed", []string{pdf, ofd, pdf}, []string{"Second", "First", "Second"}},
		} {
			t.Run(format+"/"+test.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "merged."+strings.ToUpper(format))
				args := append([]string{"merge", "-o", path, "--validate"}, test.inputs...)
				var stdout, stderr bytes.Buffer
				if code := run(args, &stdout, &stderr); code != exitOK {
					t.Fatalf("合并退出码 %d: %s", code, &stderr)
				}
				if stdout.Len() != 0 {
					t.Fatalf("文件输出污染标准输出: %q", &stdout)
				}
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				checkMergeCLIText(t, data, format, test.texts)
			})
		}
	}
}

func checkMergeCLIText(t *testing.T, data []byte, format string, expected []string) {
	t.Helper()
	if format == "pdf" {
		if err := api.Validate(t.Context(), bytes.NewReader(data), model.NewStatelessConfiguration(), nil); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := pdfimport.Convert(t.Context(), data, &output, pdfimport.Options{}); err != nil {
			t.Fatal(err)
		}
		data = output.Bytes()
	}
	doc, err := reader.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = doc.Close() }()
	if doc.PageCount() != len(expected) {
		t.Fatalf("页数 %d，期望 %d", doc.PageCount(), len(expected))
	}
	for i, text := range expected {
		runs, err := doc.Text(i)
		if err != nil {
			t.Fatal(err)
		}
		var got strings.Builder
		for _, run := range runs {
			got.WriteString(run.Text)
		}
		if got.String() != text {
			t.Fatalf("第 %d 页文字 %q，期望 %q", i+1, got.String(), text)
		}
	}
}

func TestMergeCLIExplicitFormatAndBinaryStdout(t *testing.T) {
	ofd, pdf := mergeCLIInputs(t)
	for _, test := range []struct {
		format string
		flags  []string
	}{
		{"pdf", []string{"--format", "PDF"}},
		{"ofd", []string{"--format", "ofd"}},
		{"ofd", nil},
	} {
		t.Run(test.format+strings.Join(test.flags, ""), func(t *testing.T) {
			args := append([]string{"merge", "-o", "-", "--validate"}, test.flags...)
			args = append(args, ofd, pdf)
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != exitOK {
				t.Fatalf("标准输出退出码 %d: %s", code, &stderr)
			}
			checkMergeCLIText(t, stdout.Bytes(), test.format, []string{"First", "Second"})
		})
	}
	output := filepath.Join(t.TempDir(), "explicit.ofd")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"merge", "--format", "pdf", "-o", output, ofd, pdf}, &stdout, &stderr); code != exitOK {
		t.Fatalf("显式格式退出码 %d: %s", code, &stderr)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	checkMergeCLIText(t, data, "pdf", []string{"First", "Second"})
	output = filepath.Join(t.TempDir(), "explicit.pdf")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"merge", "--format", "ofd", "--signatures", "drop", "-o", output, ofd, ofd}, &stdout, &stderr); code != exitOK {
		t.Fatalf("显式 OFD 格式退出码 %d: %s", code, &stderr)
	}
	data, err = os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	checkMergeCLIText(t, data, "ofd", []string{"First", "First"})
}

func TestMergeCLIMixedOFDCanBeResigned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("使用 cat 作为外部签名命令")
	}
	ofd, pdf := mergeCLIInputs(t)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"merge", "-o", "-", ofd, pdf, "--sign-cmd", "cat", "--verify-signatures"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("混合输入重签退出码 %d: %s", code, &stderr)
	}
	if !strings.Contains(stderr.String(), "摘要匹配") {
		t.Fatalf("混合输入结果未完成重签及摘要验证: %s", &stderr)
	}
}

func TestMergeCLIRejectsIncompatibleOptionsBeforePublishing(t *testing.T) {
	ofd, pdf := mergeCLIInputs(t)
	for _, test := range []struct {
		format string
		flags  []string
	}{
		{"pdf", []string{"--pages", "1"}},
		{"pdf", []string{"--compose", "s1:1"}},
		{"pdf", []string{"--signatures", "preserve"}},
		{"pdf", []string{"--orphans", "error"}},
		{"pdf", []string{"--compression", "auto"}},
		{"pdf", []string{"--deterministic"}},
		{"pdf", []string{"--verify-signatures"}},
		{"pdf", []string{"--sign-cmd", "unused"}},
		{"pdf", []string{"--sign-type", "Seal"}},
		{"ofd", []string{"--pages", "1"}},
		{"ofd", []string{"--compose", "s1:1+s2:1"}},
		{"ofd", []string{"--signatures", "drop"}},
		{"ofd", []string{"--max-entries", "5"}},
		{"ofd", []string{"--compression-level", "0"}},
		{"ofd", []string{"--format", "png"}},
	} {
		t.Run(test.format+"/"+strings.Join(test.flags, " "), func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "existing."+test.format)
			if err := os.WriteFile(output, []byte("unchanged"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"merge", "-o", output, ofd, pdf}, test.flags...)
			var stdout, stderr bytes.Buffer
			if code := run(args, &stdout, &stderr); code != exitUsage || stdout.Len() != 0 {
				t.Fatalf("非法参数退出码 %d，输出 %d 字节: %s", code, stdout.Len(), &stderr)
			}
			data, err := os.ReadFile(output)
			if err != nil || string(data) != "unchanged" {
				t.Fatalf("原文件被修改: %q, %v", data, err)
			}
		})
	}
}

func TestMergeCLIDetectsPDFContentAndPreservesOutputOnFailure(t *testing.T) {
	ofd, pdf := mergeCLIInputs(t)
	data, err := os.ReadFile(pdf)
	if err != nil {
		t.Fatal(err)
	}
	disguised := filepath.Join(t.TempDir(), "input.ofd")
	if err := os.WriteFile(disguised, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"merge", "-o", "-", ofd, disguised, "--verify-signatures", "--validate"}, &stdout, &stderr); code != exitOK {
		t.Fatalf("按内容识别 PDF 退出码 %d: %s", code, &stderr)
	}
	checkMergeCLIText(t, stdout.Bytes(), "ofd", []string{"First", "Second"})
	if !strings.Contains(stderr.String(), "输出文档没有签名") {
		t.Fatalf("OFD 验签未执行: %s", &stderr)
	}
	for _, format := range []string{"pdf", "ofd"} {
		output := filepath.Join(t.TempDir(), "existing."+format)
		if err := os.WriteFile(output, []byte("unchanged"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := filepath.Join(t.TempDir(), "bad.pdf")
		if err := os.WriteFile(bad, []byte("%PDF-invalid"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{output, "-"} {
			stdout.Reset()
			stderr.Reset()
			if code := run([]string{"merge", "--format", format, "-o", path, ofd, bad}, &stdout, &stderr); code != exitResource || stdout.Len() != 0 {
				t.Fatalf("转换失败退出码 %d，输出 %d 字节: %s", code, stdout.Len(), &stderr)
			}
		}
		got, err := os.ReadFile(output)
		if err != nil || string(got) != "unchanged" {
			t.Fatalf("转换失败覆盖原输出: %q, %v", got, err)
		}
	}
}

func TestMergeCLIHelpAndVersionUseStdout(t *testing.T) {
	for _, flags := range [][]string{{"--help"}, {"--version"}, {"-v"}} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"merge"}, flags...), &stdout, &stderr); code != exitOK || stdout.Len() == 0 || stderr.Len() != 0 {
			t.Fatalf("%v 返回 %d，stdout=%q stderr=%q", flags, code, &stdout, &stderr)
		}
	}
}
