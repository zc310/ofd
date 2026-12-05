//go:build cgo

package main

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func blankDocument(t *testing.T) []byte {
	t.Helper()
	data, err := creator.Marshal(creator.Document{ID: "rust-ffi-test", Pages: []creator.Page{{}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// crates.io 包随附的头文件必须与实际导出布局及所有权说明保持一致。
func TestPublishedHeaderMatchesSharedABI(t *testing.T) {
	native, err := os.ReadFile("ofd.h")
	if err != nil {
		t.Fatal(err)
	}
	published, err := os.ReadFile("../../bindings/rust/ofd-sys/include/ofd.h")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(native, published) {
		t.Fatal("gofd-sys/include/ofd.h 与共享库头文件不一致")
	}
}
func TestConvertProducesPDFAndSelectedImage(t *testing.T) {
	input := blankDocument(t)
	for _, test := range []struct {
		format  string
		options convertOptions
		magic   []byte
	}{
		{format: ".pdf", magic: []byte("%PDF-")},
		{format: "png", options: convertOptions{page: 2, dpi: 24}, magic: []byte("\x89PNG\r\n\x1a\n")},
		{format: "tiff", options: convertOptions{dpi: 24}, magic: []byte("II")},
	} {
		t.Run(test.format, func(t *testing.T) {
			output, err := convert(input, "", test.format, test.options, callOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(output, test.magic) {
				t.Fatalf("格式 %s 的输出标记错误", test.format)
			}
		})
	}
}

func TestConvertRejectsInvalidOptionsAndUnselectedImages(t *testing.T) {
	for _, test := range []struct {
		name    string
		from    string
		to      string
		options convertOptions
		call    callOptions
		wantErr error
	}{
		{name: "负页码", to: "pdf", options: convertOptions{page: -1}},
		{name: "负DPI", to: "pdf", options: convertOptions{dpi: -1}},
		{name: "非数DPI", to: "pdf", options: convertOptions{dpi: math.NaN()}},
		{name: "无穷DPI", to: "pdf", options: convertOptions{dpi: math.Inf(1)}},
		{name: "超时溢出", to: "pdf", call: callOptions{timeoutMS: math.MaxUint64}},
		{name: "无效取消令牌", to: "pdf", call: callOptions{cancelToken: math.MaxUint64}},
		{name: "PNG未选页", to: "png"},
		{name: "SVG未选页", to: "svg"},
		{name: "未指定输出", to: ""},
		{name: "未知输出", to: "unknown", wantErr: errUnsupported},
		{name: "未知输入", from: "unknown", to: "pdf", wantErr: errUnsupported},
		{name: "OFD重复", from: "ofd", to: "ofd"},
	} {
		t.Run(test.name, func(t *testing.T) {
			want := test.wantErr
			if want == nil {
				want = errArgument
			}
			_, err := convert([]byte("无效输入"), test.from, test.to, test.options, test.call)
			if !errors.Is(err, want) {
				t.Fatalf("应在解析输入前返回 %v，实际：%v", want, err)
			}
		})
	}
}

func TestTokenCancellationAndReleaseRemainRecognizable(t *testing.T) {
	id := newToken()
	t.Cleanup(func() { cancelToken(id, true) })
	o := callOptions{cancelToken: id}
	ctx, cancel, err := o.context()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	cancelToken(id, true)
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("释放令牌没有取消在途上下文：%v", ctx.Err())
	}
	if _, _, err := o.context(); !errors.Is(err, errArgument) {
		t.Fatalf("已释放句柄应无效：%v", err)
	}
	cancelToken(id, true)
	cancelToken(id, false)
}

func TestConvertPreservesCancellationAcrossThreads(t *testing.T) {
	id := newToken()
	t.Cleanup(func() { cancelToken(id, true) })
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() { cancelToken(id, false) })
	}
	workers.Wait()
	output, err := convert([]byte("不应解析"), "ofd", "pdf", convertOptions{}, callOptions{cancelToken: id})
	if !errors.Is(err, context.Canceled) || output != nil {
		t.Fatalf("取消错误或输出不正确：%v，%d 字节", err, len(output))
	}
}

func TestTimeoutPreservesDeadlineExceeded(t *testing.T) {
	ctx, cancel, err := (callOptions{timeoutMS: 1}).context()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	<-ctx.Done()
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("超时错误不可识别：%v", ctx.Err())
	}
}

func TestConvertFileNeverOverwritesExistingFilesOrLinks(t *testing.T) {
	directory := t.TempDir()
	input := filepath.Join(directory, "input.ofd")
	source := blankDocument(t)
	if err := os.WriteFile(input, source, 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "output.pdf")
	if err := convertFile(input, output, "", "pdf", convertOptions{}, callOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{input, output} {
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := convertFile(input, path, "", "pdf", convertOptions{}, callOptions{}); !errors.Is(err, os.ErrExist) {
			t.Fatalf("应拒绝覆盖 %s：%v", path, err)
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("已有文件被修改：%s，%v", path, err)
		}
	}
	link := filepath.Join(directory, "link.pdf")
	if err := os.Link(input, link); err != nil {
		t.Fatal(err)
	}
	if err := convertFile(input, link, "", "pdf", convertOptions{}, callOptions{}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("应拒绝覆盖输入的硬链接：%v", err)
	}
}

func TestFailedFileConversionDoesNotCreateOutput(t *testing.T) {
	output := filepath.Join(t.TempDir(), "output.pdf")
	err := convertFile(filepath.Join(t.TempDir(), "missing.ofd"), output, "ofd", "pdf", convertOptions{}, callOptions{})
	if err == nil {
		t.Fatal("缺失输入文件应失败")
	}
	if _, err := os.Stat(output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("转换失败不应创建输出：%v", err)
	}
}
