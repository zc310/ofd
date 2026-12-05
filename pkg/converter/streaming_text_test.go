package converter

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
)

type streamingTextOutput struct {
	bytes.Buffer

	fail   error
	cancel context.CancelFunc
}

func (w *streamingTextOutput) Write(data []byte) (int, error) {
	if w.cancel != nil {
		w.cancel()
	}
	if w.fail != nil {
		return 0, w.fail
	}
	return w.Buffer.Write(data)
}

func (w *streamingTextOutput) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func TestTextFormatsWritePagesBeforeReadingNextAndStopOnOutputFailure(t *testing.T) {
	input := conversionOutputFixture(t, 3)
	writeFailure := errors.New("模拟输出失败")
	readFailure := errors.New("模拟后续页面读取失败")
	for _, format := range []string{"text", "markdown"} {
		for _, mode := range []string{"success", "write-failure", "cancel", "read-failure"} {
			t.Run(format+"/"+mode, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				output := &streamingTextOutput{}
				switch mode {
				case "write-failure":
					output.fail = writeFailure
				case "cancel":
					output.cancel = cancel
				}
				source, err := container.OpenBytes(input)
				if err != nil {
					t.Fatal(err)
				}
				defer source.Close()
				reads := 0
				pkg, err := container.NewVirtual(source.Entries(), func(name string) (io.ReadCloser, error) {
					if strings.HasSuffix(name, "/Content.xml") {
						reads++
						if reads > 1 {
							if output.Len() == 0 {
								t.Error("读取下一页前尚未写出前一页")
							}
							if mode == "read-failure" {
								return nil, readFailure
							}
						}
					}
					return source.Open(name)
				}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer pkg.Close()
				err = Encode(ctx, format, textTestPackageSource{pkg: pkg}, output)
				switch mode {
				case "success":
					if err != nil || reads != 3 || strings.Count(output.String(), "Cancel test") != 3 {
						t.Fatalf("逐页输出不完整: %v reads=%d output=%q", err, reads, output.String())
					}
				case "write-failure":
					if !errors.Is(err, writeFailure) || reads != 1 {
						t.Fatalf("写入失败后仍读取页面: %v reads=%d", err, reads)
					}
				case "cancel":
					if err != context.Canceled || reads != 1 { //nolint:errorlint // 转换契约要求原样返回 ctx.Err()。
						t.Fatalf("取消后仍读取页面: %v reads=%d", err, reads)
					}
				case "read-failure":
					if !errors.Is(err, readFailure) || reads != 2 || output.Len() == 0 {
						t.Fatalf("后续页读取失败没有保留已写出内容或错误: %v reads=%d", err, reads)
					}
				}
			})
		}
	}
}

func TestTextStreamingPreservesEmptyPageSeparators(t *testing.T) {
	for _, tc := range []struct {
		pages []string
		want  string
	}{
		{pages: []string{""}, want: ""},
		{pages: []string{"", ""}, want: "\f\n"},
		{pages: []string{"", "A"}, want: "\fA\n"},
		{pages: []string{"A", ""}, want: "A\n\f\n"},
		{pages: []string{"A", "", "B"}, want: "A\n\f\fB\n"},
	} {
		doc := &parser.Document{}
		for _, value := range tc.pages {
			doc.Pages = append(doc.Pages, parser.NewPage(models.PageContent{Content: textContent(value)}))
		}
		var output bytes.Buffer
		if err := Text(t.Context(), doc, &output); err != nil {
			t.Fatal(err)
		}
		if output.String() != tc.want {
			t.Fatalf("页面 %q 的文本=%q，期望 %q", tc.pages, output.String(), tc.want)
		}
	}
}
