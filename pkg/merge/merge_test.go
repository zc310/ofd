package merge_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/pkg/converter"
	pdfimport "github.com/zc310/ofd/pkg/converter/import/pdf"
	"github.com/zc310/ofd/pkg/creator"
	ofdmerge "github.com/zc310/ofd/pkg/creator/merge"
	"github.com/zc310/ofd/pkg/merge"
	"github.com/zc310/ofd/pkg/permission"
	"github.com/zc310/ofd/pkg/reader"
	"golang.org/x/image/font/gofont/goregular"
)

func document(t *testing.T, id string, widths []float64, texts []string, permissions *creator.Permissions) []byte {
	t.Helper()
	pages := make([]creator.Page, len(widths))
	for i, width := range widths {
		pages[i] = creator.Page{Area: &creator.PageArea{PhysicalBox: &creator.Box{Width: width, Height: 100}}}
		if texts[i] != "" {
			pages[i].Items = []creator.Item{creator.Text{
				X: 5, Y: 10, Width: width - 10, Height: 10, Font: "Go", Size: 4, Value: texts[i],
			}}
		}
	}
	data, err := creator.Marshal(creator.Document{
		ID: id, Pages: pages, Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}}, Permissions: permissions,
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func asPDF(t *testing.T, data []byte) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := converter.Convert(t.Context(), "ofd", "pdf", data, &output); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestSourcesPreservesOrderTextEmptyPagesAndSizes(t *testing.T) {
	first := document(t, "first", []float64{80, 90}, []string{"First", ""}, nil)
	second := asPDF(t, document(t, "second", []float64{100, 110}, []string{"Second", "Third"}, nil))
	last := document(t, "last", []float64{120}, []string{"Last"}, nil)
	for _, format := range []string{"pdf", "ofd"} {
		for _, test := range []struct {
			name   string
			inputs [][]byte
			widths []float64
			texts  []string
		}{
			{"ofd", [][]byte{first, last}, []float64{80, 90, 120}, []string{"First", "", "Last"}},
			{"pdf", [][]byte{second, second}, []float64{100, 110, 100, 110}, []string{"Second", "Third", "Second", "Third"}},
			{"mixed", [][]byte{first, second, last}, []float64{80, 90, 100, 110, 120}, []string{"First", "", "Second", "Third", "Last"}},
		} {
			t.Run(format+"/"+test.name, func(t *testing.T) {
				parent := t.TempDir()
				sources := make([]merge.Source, len(test.inputs))
				for i, data := range test.inputs {
					sources[i] = merge.Source{Data: data}
				}
				var output bytes.Buffer
				if err := merge.Sources(t.Context(), sources, &output, merge.Options{Format: format, TempDir: parent}); err != nil {
					t.Fatal(err)
				}
				checkPages(t, output.Bytes(), format, test.widths, test.texts)
				assertEmptyDir(t, parent)
			})
		}
	}
}

func checkPages(t *testing.T, data []byte, format string, widths []float64, texts []string) {
	t.Helper()
	if format == "pdf" {
		dims, err := api.PageDims(t.Context(), bytes.NewReader(data), model.NewStatelessConfiguration())
		if err != nil {
			t.Fatal(err)
		}
		if len(dims) != len(widths) {
			t.Fatalf("PDF 页数 = %d，期望 %d", len(dims), len(widths))
		}
		for i, dim := range dims {
			if math.Abs(dim.Width*25.4/72-widths[i]) > 0.02 {
				t.Fatalf("PDF 第 %d 页宽度 = %v", i, dim.Width)
			}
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
	if doc.PageCount() != len(widths) {
		t.Fatalf("页数 = %d，期望 %d", doc.PageCount(), len(widths))
	}
	for i, expected := range texts {
		page, err := doc.Page(i)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(page.Width-widths[i]) > 0.02 || math.Abs(page.Height-100) > 0.02 {
			t.Fatalf("第 %d 页尺寸 = %v × %v", i, page.Width, page.Height)
		}
		runs, err := doc.Text(i)
		if err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		for _, run := range runs {
			text.WriteString(run.Text)
		}
		if text.String() != expected {
			t.Fatalf("第 %d 页文字 = %q，期望 %q", i, text.String(), expected)
		}
	}
}

func TestPDFMergePreservesNativeAnnotations(t *testing.T) {
	pdf := asPDF(t, document(t, "native", []float64{80}, []string{"Native"}, nil))
	ctx, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf), model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	page, _, _, err := ctx.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := ctx.IndRefForNewObject(types.Dict{
		"Type": types.Name("Annot"), "Subtype": types.Name("Text"),
		"Rect":     types.Array{types.Integer(10), types.Integer(10), types.Integer(20), types.Integer(20)},
		"Contents": types.StringLiteral("Native note"),
	})
	if err != nil {
		t.Fatal(err)
	}
	page["Annots"] = types.Array{*ref}
	var annotated bytes.Buffer
	if err := api.WriteContext(t.Context(), ctx, &annotated); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := merge.Sources(t.Context(), []merge.Source{{Data: annotated.Bytes()}, {Data: annotated.Bytes()}}, &output,
		merge.Options{Format: "pdf", TempDir: filepath.Join(t.TempDir(), "missing"), PDFImport: converter.PDFImportOptions{Strict: true}}); err != nil {
		t.Fatal(err)
	}
	merged, err := api.ReadAndValidate(t.Context(), bytes.NewReader(output.Bytes()), model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 2; i++ {
		page, _, _, err := merged.PageDict(t.Context(), i, false)
		if err != nil {
			t.Fatal(err)
		}
		annotations, err := merged.DereferenceArray(page["Annots"])
		if err != nil || len(annotations) != 1 {
			t.Fatalf("第 %d 页注解 = %v, %v", i, annotations, err)
		}
		annotation, err := merged.DereferenceDict(annotations[0])
		if err != nil || annotation.NameEntry("Subtype") == nil || *annotation.NameEntry("Subtype") != "Text" {
			t.Fatalf("第 %d 页原生注解丢失: %v, %v", i, annotation, err)
		}
	}
}

func TestFilesAndReaderDetectContentWithoutExtensions(t *testing.T) {
	data := document(t, "file", []float64{80}, []string{"File"}, nil)
	dir := t.TempDir()
	input := filepath.Join(dir, "input.pdf")
	if err := os.WriteFile(input, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := merge.Files(t.Context(), []string{input}, &output, merge.Options{Format: " PDF ", TempDir: dir}); err != nil {
		t.Fatal(err)
	}
	checkPages(t, output.Bytes(), "pdf", []float64{80}, []string{"File"})
	output.Reset()
	if err := merge.Sources(t.Context(), []merge.Source{{Reader: bytes.NewReader(data), Size: int64(len(data))}}, &output,
		merge.Options{Format: "ofd"}); err != nil {
		t.Fatal(err)
	}
	checkPages(t, output.Bytes(), "ofd", []float64{80}, []string{"File"})
}

func TestSourcesFlattensEveryOFDDocumentBody(t *testing.T) {
	first := document(t, "a", []float64{80}, []string{"First"}, nil)
	last := document(t, "b", []float64{120}, []string{"Last"}, nil)
	var multi bytes.Buffer
	if err := ofdmerge.Bytes([][]byte{first, last}, &multi, ofdmerge.Options{}); err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"pdf", "ofd"} {
		var output bytes.Buffer
		if err := merge.Sources(t.Context(), []merge.Source{{Data: multi.Bytes()}}, &output,
			merge.Options{Format: format, TempDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		checkPages(t, output.Bytes(), format, []float64{80, 120}, []string{"First", "Last"})
	}
}

func TestSourcesRejectsInvalidArgumentsBeforeOutput(t *testing.T) {
	data := document(t, "input", []float64{80}, []string{"Input"}, nil)
	for _, test := range []struct {
		name    string
		inputs  []merge.Source
		options merge.Options
	}{
		{"empty", nil, merge.Options{Format: "pdf"}},
		{"format", []merge.Source{{Data: data}}, merge.Options{Format: "png"}},
		{"missing-format", []merge.Source{{Data: data}}, merge.Options{}},
		{"limits", []merge.Source{{Data: data}}, merge.Options{Format: "pdf", Limits: merge.Limits{MaxPages: -1}}},
		{"multiple", []merge.Source{{Data: data, Path: "unused"}}, merge.Options{Format: "pdf"}},
		{"reader-size", []merge.Source{{Reader: bytes.NewReader(data)}}, merge.Options{Format: "pdf"}},
		{"unknown", []merge.Source{{Name: "bad", Data: []byte("unknown")}}, merge.Options{Format: "pdf"}},
		{"import-options", []merge.Source{{Data: data}}, merge.Options{Format: "ofd", PDFImport: converter.PDFImportOptions{JPEGQuality: -1}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			if err := merge.Sources(t.Context(), test.inputs, &output, test.options); err == nil || output.Len() != 0 {
				t.Fatalf("非法参数 = %v，输出 %d 字节", err, output.Len())
			}
		})
	}
	if err := merge.Sources(t.Context(), []merge.Source{{Data: data}}, nil, merge.Options{Format: "pdf"}); err == nil {
		t.Fatal("应拒绝空写入器")
	}
}

func TestSourcesLimitsRawConvertedBytesAndPages(t *testing.T) {
	ofd := document(t, "limit", []float64{80, 90}, []string{"First", "Last"}, nil)
	pdf := asPDF(t, ofd)
	for _, test := range []struct {
		name   string
		data   [][]byte
		format string
		limits merge.Limits
	}{
		{"raw-input", [][]byte{ofd}, "pdf", merge.Limits{MaxInputBytes: 1}},
		{"raw-total", [][]byte{pdf, pdf}, "pdf", merge.Limits{MaxTotalBytes: int64(len(pdf))}},
		{"pdf-pages", [][]byte{pdf}, "pdf", merge.Limits{MaxPages: 1}},
		{"pdf-total-pages", [][]byte{pdf, pdf}, "pdf", merge.Limits{MaxPages: 3}},
		{"ofd-pages", [][]byte{ofd}, "ofd", merge.Limits{MaxPages: 1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			inputs := make([]merge.Source, len(test.data))
			for i, data := range test.data {
				inputs[i] = merge.Source{Data: data}
			}
			err := merge.Sources(t.Context(), inputs, &output, merge.Options{Format: test.format, Limits: test.limits})
			if err == nil || output.Len() != 0 {
				t.Fatalf("超限 = %v，输出 %d 字节", err, output.Len())
			}
			if test.name != "ofd-pages" && !errors.Is(err, merge.ErrLimitExceeded) {
				t.Fatalf("预算错误不可识别: %v", err)
			}
		})
	}
	// PDF 中的内嵌字体在 OFD 中展开，转换结果超过原始输入大小。
	var converted bytes.Buffer
	if err := pdfimport.Convert(t.Context(), pdf, &converted, pdfimport.Options{}); err != nil {
		t.Fatal(err)
	}
	if converted.Len() <= len(pdf) {
		t.Fatalf("测试样本未产生预期的展开：PDF %d，OFD %d", len(pdf), converted.Len())
	}
	for _, limits := range []merge.Limits{
		{MaxInputBytes: int64(len(pdf))},
		{MaxTotalBytes: int64(len(pdf))},
	} {
		parent := t.TempDir()
		var output bytes.Buffer
		err := merge.Sources(t.Context(), []merge.Source{{Data: pdf}}, &output, merge.Options{Format: "ofd", TempDir: parent, Limits: limits})
		if !errors.Is(err, merge.ErrLimitExceeded) || output.Len() != 0 {
			t.Fatalf("转换后超限 = %v，输出 %d 字节", err, output.Len())
		}
		assertEmptyDir(t, parent)
	}
}

func TestSourcesChecksAllOFDPermissionsBeforeConversion(t *testing.T) {
	denied := false
	pdf := asPDF(t, document(t, "pdf", []float64{80}, []string{"PDF"}, nil))
	ofd := document(t, "denied", []float64{90}, []string{"Denied"}, &creator.Permissions{Export: &denied})
	for _, format := range []string{"pdf", "ofd"} {
		parent := t.TempDir()
		var output bytes.Buffer
		callbacks := 0
		options := merge.Options{Format: format, TempDir: parent, PDFImport: converter.PDFImportOptions{
			OnDiagnostic: func(converter.PDFImportDiagnostic) { callbacks++ },
		}}
		err := merge.Sources(t.Context(), []merge.Source{{Data: pdf}, {Data: ofd}}, &output, options)
		if !errors.Is(err, permission.ErrDenied) || output.Len() != 0 || callbacks != 0 {
			t.Fatalf("权限预检 = %v，输出 %d 字节，回调 %d 次", err, output.Len(), callbacks)
		}
		assertEmptyDir(t, parent)
		options.PermissionPolicy.Mode = permission.IgnoreDeclarations
		if err := merge.Sources(t.Context(), []merge.Source{{Data: pdf}, {Data: ofd}}, &output, options); err != nil {
			t.Fatal(err)
		}
	}
}

type callbackWriter struct {
	callback func()
}

func (w callbackWriter) Write(data []byte) (int, error) {
	w.callback()
	return len(data), nil
}

func TestSourcesRechecksExpiryDuringFinalOutput(t *testing.T) {
	end := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	data := document(t, "expiry", []float64{80}, []string{"Expiry"}, &creator.Permissions{
		ValidPeriod: &creator.ValidPeriod{End: end},
	})
	for _, format := range []string{"pdf", "ofd"} {
		now := end
		err := merge.Sources(t.Context(), []merge.Source{{Data: data}}, callbackWriter{
			callback: func() { now = end.Add(time.Second) },
		}, merge.Options{Format: format, TempDir: t.TempDir(), PermissionPolicy: permission.Policy{Now: func() time.Time { return now }}})
		if !errors.Is(err, permission.ErrDenied) {
			t.Fatalf("%s 写出后到期 = %v", format, err)
		}
	}
}

func TestSourcesCancellationAndWriterFailureCleanTemporaryFiles(t *testing.T) {
	ofd := document(t, "cancel", []float64{80}, []string{"Cancel"}, nil)
	for _, format := range []string{"pdf", "ofd"} {
		data := ofd
		if format == "ofd" {
			data = asPDF(t, ofd)
		}
		t.Run(format, func(t *testing.T) {
			parent := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			err := merge.Sources(ctx, []merge.Source{{Data: data}}, callbackWriter{callback: cancel},
				merge.Options{Format: format, TempDir: parent})
			if err != context.Canceled { //nolint:errorlint // 合并契约要求原样返回 ctx.Err()。
				t.Fatalf("取消错误 = %v", err)
			}
			assertEmptyDir(t, parent)
			err = merge.Sources(t.Context(), []merge.Source{{Data: data}}, failingWriter{},
				merge.Options{Format: format, TempDir: parent})
			if !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("写出失败 = %v", err)
			}
			assertEmptyDir(t, parent)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := merge.Files(ctx, nil, io.Discard, merge.Options{}); err != context.Canceled { //nolint:errorlint // 验证入口取消错误未被包装。
		t.Fatalf("入口取消 = %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func assertEmptyDir(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("中间文件未清理: %v", entries)
	}
}

// ExampleSources 演示混合输入按目标格式输出 PDF，无需另行注册 PDF 导入器。
func ExampleSources() {
	data, err := creator.Marshal(creator.Document{ID: "example", Pages: []creator.Page{{}}})
	if err != nil {
		panic(err)
	}
	var pdf bytes.Buffer
	if err := converter.Convert(context.Background(), "ofd", "pdf", data, &pdf); err != nil {
		panic(err)
	}
	var output bytes.Buffer
	err = merge.Sources(context.Background(), []merge.Source{{Data: data}, {Data: pdf.Bytes()}}, &output, merge.Options{Format: "pdf"})
	fmt.Println(err == nil, bytes.HasPrefix(output.Bytes(), []byte("%PDF-")))
	// Output: true true
}
