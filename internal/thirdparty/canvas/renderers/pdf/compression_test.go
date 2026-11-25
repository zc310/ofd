package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"math/rand"
	"strconv"
	"testing"
)

func TestPDFCompressionRemainsStandardZlibAcrossWriterResets(t *testing.T) {
	// 顺序转换保证覆盖已归还编码器的重用，并发转换检查不同文档的数据隔离。
	for round := range 4 {
		t.Run("顺序/"+strconv.Itoa(round), func(t *testing.T) {
			checkPDFCompressionWriterResets(t, int64(round))
		})
	}
	t.Run("并发", func(t *testing.T) {
		for round := range 8 {
			t.Run(strconv.Itoa(round), func(t *testing.T) {
				t.Parallel()
				checkPDFCompressionWriterResets(t, int64(round+10))
			})
		}
	})
}

func checkPDFCompressionWriterResets(t *testing.T, seed int64) {
	t.Helper()
	random := make([]byte, 80<<10)
	_, _ = rand.New(rand.NewSource(seed)).Read(random)
	// 覆盖大、小、空流，以及切换 DCT 低级别压缩后回到普通级别的状态重置。
	inputs := [][]byte{
		bytes.Repeat([]byte("中文图片颜色、透明度及 PDF 内容流\n"), 4000),
		[]byte("short"), nil, random, bytes.Repeat([]byte{0, 128, 255}, 2000),
	}
	var output bytes.Buffer
	writer := newPDFWriter(&output)
	for _, input := range inputs {
		for _, filters := range []pdfArray{
			{pdfFilterFlate}, {pdfFilterDCT, pdfFilterFlate}, {pdfFilterFlate},
		} {
			start := output.Len()
			writer.writeVal(pdfStream{dict: pdfDict{"Filter": filters}, stream: input})
			stream := output.Bytes()[start:]
			first := bytes.Index(stream, []byte("stream\n"))
			last := bytes.LastIndex(stream, []byte("\nendstream"))
			if first < 0 || last < first {
				t.Fatal("未写出有效的 PDF 流边界")
			}
			reader, err := zlib.NewReader(bytes.NewReader(stream[first+7 : last]))
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if err := reader.Close(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(decoded, input) {
				t.Fatal("优化压缩器改变了流采样或复用了上一条流的状态")
			}
		}
	}
	if writer.flateWriter == nil {
		t.Fatal("没有建立可复用的压缩器")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if writer.flateWriter != nil {
		t.Fatal("Close 未释放压缩器")
	}
}

func TestPDFCompressionReuseAfterOutputErrorKeepsNextDocumentIndependent(t *testing.T) {
	writeErr := errors.New("输出失败")
	writer := newPDFWriter(gradientErrorWriter{err: writeErr})
	writer.writeObject(pdfStream{
		dict: pdfDict{"Filter": pdfFilterFlate}, stream: []byte("failed document"),
	})
	if err := writer.Close(); !errors.Is(err, writeErr) {
		t.Fatalf("关闭文档未保留输出错误: %v", err)
	}
	if writer.flateWriter != nil {
		t.Fatal("输出失败后仍持有压缩器")
	}
	checkPDFCompressionWriterResets(t, 99)
}
