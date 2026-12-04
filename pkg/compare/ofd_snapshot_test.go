package compare

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/zc310/ofd/internal/parser"
)

func TestDocumentPairKeepsOFDTextXMLAndPixelsAfterSourceUpdate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		side    int
		replace bool
		cross   bool
	}{
		{name: "baseline_overwritten"},
		{name: "target_overwritten", side: 1},
		{name: "baseline_replaced", replace: true},
		{name: "target_replaced", side: 1, replace: true},
		{name: "ofd_to_pdf", cross: true},
		{name: "pdf_to_ofd", side: 1, cross: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := [2]string{testOFD(t, "before"), testOFD(t, "after")}
			if tc.cross {
				requirePoppler(t)
				paths[1-tc.side] = writePDFTest(t, pdfTestPage{content: pdfTextContent("PDF")})
			}
			want, err := DocumentPair(t.Context(), paths[0], paths[1], nil)
			if err != nil {
				t.Fatal(err)
			}
			source := paths[tc.side]
			original, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			replacement, err := os.ReadFile(testOFD(t, "new page", "added page"))
			if err != nil {
				t.Fatal(err)
			}
			updated := false
			got, err := DocumentPair(t.Context(), paths[0], paths[1], &DocumentPairOptions{OnProgress: func(event PDFProgress) {
				if event.Stage != "tools" && event.Path != paths[0] && event.Path != paths[1] {
					t.Fatalf("进度没有保留原始输入路径：%+v", event)
				}
				if updated || event.Path != source || event.Stage != "inspect" || event.Page != 1 {
					return
				}
				// 文件摘要已生成，但页面、字体和 XML 差异仍会在后续读取。
				if tc.replace {
					next := filepath.Join(filepath.Dir(source), "next.ofd")
					if err := os.WriteFile(next, replacement, 0600); err != nil {
						t.Fatal(err)
					}
					if err := os.Rename(next, source); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(source, replacement, 0600); err != nil {
					t.Fatal(err)
				}
				updated = true
			}})
			if err != nil {
				t.Fatal(err)
			}
			if !updated {
				t.Fatal("未在比较期间更新源文件")
			}
			if got.Inputs[tc.side].SHA256 != digest(original) || got.Inputs[tc.side].Size != int64(len(original)) {
				t.Fatal("输入摘要或大小没有对应原始快照")
			}
			if !reflect.DeepEqual(got.Inputs, want.Inputs) || !reflect.DeepEqual(got.Comparisons, want.Comparisons) {
				t.Fatal("更新源文件改变了本次比较的文字、XML 或画面结果")
			}
			data, err := os.ReadFile(source)
			if err != nil || !bytes.Equal(data, replacement) {
				t.Fatal("比较修改了生成器更新后的源文件", err)
			}
			again, err := DocumentPair(t.Context(), paths[0], paths[1], nil)
			if err != nil {
				t.Fatal(err)
			}
			if again.Inputs[tc.side].SHA256 != digest(replacement) || len(again.Inputs[tc.side].Pages) != 2 {
				t.Fatal("重新比较没有读取更新后的源文件")
			}
		})
	}
}

func TestOFDSnapshotsAreRemovedAfterSuccessFailureAndCancellation(t *testing.T) {
	valid := testOFD(t, "original")
	broken := filepath.Join(t.TempDir(), "broken.ofd")
	if err := os.WriteFile(broken, []byte("not an OFD"), 0600); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(t.TempDir(), "oversized.ofd")
	f, err := os.Create(oversized)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxOFDInputBytes + 1); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
	for _, tc := range []struct {
		name   string
		target string
		cancel bool
	}{
		{name: "success", target: valid},
		{name: "parse_failure", target: broken},
		{name: "input_limit", target: oversized},
		{name: "canceled_after_copy", target: valid, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			copied := false
			options := Options{progress: func(event PDFProgress) {
				if event.Stage != "inspect" {
					return
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) == 0 {
					t.Fatal("分析阶段没有独立快照", err)
				}
				copied = true
				if tc.cancel {
					cancel()
				}
			}}
			_, err := Files(ctx, []string{valid, tc.target}, options)
			if !copied {
				t.Fatal("未完成输入复制")
			}
			switch {
			case tc.cancel:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("取消错误不可识别：%v", err)
				}
			case tc.target == oversized:
				if !errors.Is(err, parser.ErrInputTooLarge) {
					t.Fatalf("输入大小限制错误不可识别：%v", err)
				}
			case tc.target == broken:
				if err == nil {
					t.Fatal("损坏的 OFD 未返回错误")
				}
			default:
				if err != nil {
					t.Fatal(err)
				}
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("比较结束后遗留快照：%v，%v", entries, err)
			}
		})
	}
}
