package pdf2ofd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// BenchmarkConvertSuwellZSBK 测量扫描底图、软掩码和 Darken 混合的完整转换。
func BenchmarkConvertSuwellZSBK(b *testing.B) {
	path := filepath.Join("..", "..", "testdata", "suwell", "zsbk.pdf")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b.Skipf("缺少 PDF 样本 %s", path)
	}
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if err := Convert(context.Background(), data, io.Discard, ""); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkConvertSuwell1000Pages 测量千页 PDF 的完整转换，输入读取不计入耗时。
func BenchmarkConvertSuwell1000Pages(b *testing.B) {
	path := filepath.Join("..", "..", "testdata", "suwell", "1000-pages.pdf")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b.Skipf("缺少 PDF 样本 %s", path)
	}
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for b.Loop() {
		if err := Convert(context.Background(), data, io.Discard, ""); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSuwell1000PageLookup 对比逐页查找与单次遍历，单独衡量页面树索引开销。
func BenchmarkSuwell1000PageLookup(b *testing.B) {
	path := filepath.Join("..", "..", "testdata", "suwell", "1000-pages.pdf")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		b.Skipf("缺少 PDF 样本 %s", path)
	}
	if err != nil {
		b.Fatal(err)
	}
	gctx := context.Background()
	ctx, err, panicked := readPDFContext(gctx, data, model.NewStatelessConfiguration())
	if panicked || err != nil {
		b.Fatalf("读取 PDF：panic=%v err=%v", panicked, err)
	}
	if err := api.ValidateContext(gctx, ctx); err != nil {
		b.Fatal(err)
	}
	b.Run("逐页查找", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for page := 1; page <= ctx.PageCount; page++ {
				if _, _, _, err := ctx.PageDict(gctx, page, false); err != nil {
					b.Fatal(err)
				}
			}
		}
	})
	b.Run("单次遍历", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := loadPDFPages(gctx, ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// BenchmarkConvertStandardPDFs 测量 testdata/standards 中标准 PDF 的完整 PDF 到 OFD
// 转换耗时。输入读取不计入计时，输出写入丢弃写入器，重点观察解析和转换开销。
func BenchmarkConvertStandardPDFs(b *testing.B) {
	for _, name := range []string{
		"GBT_33190-2016.pdf",
		"GBT_9704-2012.pdf",
		"GBT_42133-2022.pdf",
	} {
		b.Run(name, func(b *testing.B) {
			path := filepath.Join("..", "..", "testdata", "standards", name)
			data, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				b.Skipf("缺少 PDF 样本 %s", path)
			}
			if err != nil {
				b.Fatal(err)
			}

			b.ReportAllocs()
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := Convert(context.Background(), data, io.Discard, ""); err != nil {
					b.Fatalf("转换 %s 失败: %v", name, err)
				}
			}
		})
	}
}
