//go:build cgo

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zip"
	"github.com/zc310/ofd/pkg/creator"
)

func TestConvertPagesReturnsOrderedImagesMatchingSinglePageOutput(t *testing.T) {
	// 页面尺寸不同，确保逐页对比可以识别页序错误。
	input, err := creator.Marshal(creator.Document{ID: "multipage-ffi-test", Pages: []creator.Page{
		{Area: &creator.PageArea{PhysicalBox: &creator.Box{Width: 100, Height: 100}}},
		{Area: &creator.PageArea{PhysicalBox: &creator.Box{Width: 150, Height: 100}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"png", ".png", "jpg", "webp", "svg"} {
		t.Run(format, func(t *testing.T) {
			output, err := convert(input, "", format, convertOptions{dpi: 24}, callOptions{})
			if err != nil {
				t.Fatal(err)
			}
			archive, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
			if err != nil {
				t.Fatal(err)
			}
			if len(archive.File) != 2 {
				t.Fatalf("应输出两页，实际 %d 页", len(archive.File))
			}
			for index, file := range archive.File {
				page := int32(index + 1)
				if len(file.Name) < 11 || file.Name[:11] != fmt.Sprintf("page-%06d", page) {
					t.Fatalf("页序或名称错误：%s", file.Name)
				}
				reader, err := file.Open()
				if err != nil {
					t.Fatal(err)
				}
				data, readErr := io.ReadAll(reader)
				closeErr := reader.Close()
				if err := errors.Join(readErr, closeErr); err != nil {
					t.Fatal(err)
				}
				want, err := convert(input, "", format, convertOptions{page: page, dpi: 24}, callOptions{})
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(data, want) {
					t.Fatalf("第 %d 页与单页输出不一致", page)
				}
			}
		})
	}
}

func TestConvertUnselectedSinglePageImageReturnsZIP(t *testing.T) {
	output, err := convert([]byte("Name,Value\nHello,42\n"), "csv", "png", convertOptions{dpi: 24}, callOptions{})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 1 || archive.File[0].Name != "page-000001.png" {
		t.Fatalf("单页文档的未选页结果不正确：%v", archive.File)
	}
}

func TestConvertFileUnselectedImageWritesZIP(t *testing.T) {
	directory := t.TempDir()
	input := filepath.Join(directory, "input.ofd")
	if err := os.WriteFile(input, blankDocument(t), 0o600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(directory, "pages.zip")
	if err := convertFile(input, output, "", "png", convertOptions{dpi: 24}, callOptions{}); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(output)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := archive.Close(); err != nil {
			t.Error(err)
		}
	})
	if len(archive.File) != 2 {
		t.Fatalf("应输出两页，实际 %d 页", len(archive.File))
	}
	if err := convertFile(input, output, "", "png", convertOptions{dpi: 24}, callOptions{}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("批量图片不应覆盖已有输出：%v", err)
	}
}

func TestConvertAllImagePagesNeverReturnsPartialArchive(t *testing.T) {
	for _, test := range []struct {
		name    string
		input   []byte
		options convertOptions
	}{
		{name: "输入损坏", input: []byte("不是OFD")},
		{name: "页码越界", input: blankDocument(t), options: convertOptions{page: 3, dpi: 24}},
	} {
		t.Run(test.name, func(t *testing.T) {
			output, err := convert(test.input, "ofd", "png", test.options, callOptions{})
			if err == nil || output != nil {
				t.Fatalf("失败应无部分产物：%v，%d 字节", err, len(output))
			}
		})
	}
}

func TestConvertPagesPreservesCancellation(t *testing.T) {
	token := newToken()
	t.Cleanup(func() { cancelToken(token, true) })
	cancelToken(token, false)
	output, err := convert([]byte("不应解析"), "ofd", "png", convertOptions{}, callOptions{cancelToken: token})
	if !errors.Is(err, context.Canceled) || output != nil {
		t.Fatalf("取消错误或输出不正确：%v，%d 字节", err, len(output))
	}
}
