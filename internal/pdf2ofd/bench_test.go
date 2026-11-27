package pdf2ofd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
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
