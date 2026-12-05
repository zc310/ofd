package converter_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/pkg/converter"
	_ "github.com/zc310/ofd/pkg/converter/import/html"
	_ "github.com/zc310/ofd/pkg/converter/import/office"
	_ "github.com/zc310/ofd/pkg/converter/import/xps"
)

type slowTempInput struct {
	started chan struct{}
	release chan struct{}
	reads   int
}

func (r *slowTempInput) Read(data []byte) (int, error) {
	r.reads++
	if r.reads == 1 {
		close(r.started)
		<-r.release
	}
	if r.reads > 3 {
		return 0, io.EOF
	}
	return copy(data, "partial input"), nil
}

func TestExternalImportsCancelWhileReadingAndCleanUp(t *testing.T) {
	for _, from := range []string{"docx", "html", "mhtml", "xps"} {
		for _, to := range []string{"ofd", "pdf"} {
			t.Run(from+"/"+to, func(t *testing.T) {
				dir := t.TempDir()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				input := &slowTempInput{started: make(chan struct{}), release: make(chan struct{})}
				result := make(chan error, 1)
				go func() {
					result <- converter.Convert(ctx, from, to, input, io.Discard, converter.WithTempDir(dir))
				}()
				select {
				case <-input.started:
				case err := <-result:
					t.Fatalf("转换未读取输入就结束: %v", err)
				case <-time.After(5 * time.Second):
					cancel()
					close(input.release)
					t.Fatal("转换未开始读取输入")
				}
				cancel()
				close(input.release)
				select {
				case err := <-result:
					if err != context.Canceled || input.reads != 1 { //nolint:errorlint // 转换契约要求原样返回 ctx.Err()。
						t.Fatalf("未及时响应读取期间的取消: %v, reads=%d", err, input.reads)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("取消后转换未结束")
				}
				assertTempInputDirEmpty(t, dir)
			})
		}
	}
}

func TestExternalImportsEnforceTempInputLimit(t *testing.T) {
	for _, from := range []string{"docx", "html", "mhtml", "xps"} {
		for _, to := range []string{"ofd", "pdf"} {
			for _, useReader := range []bool{false, true} {
				t.Run(from+"/"+to+map[bool]string{false: "/bytes", true: "/reader"}[useReader], func(t *testing.T) {
					dir := t.TempDir()
					var input any = []byte("12345")
					if useReader {
						input = strings.NewReader("12345")
					}
					var output bytes.Buffer
					err := converter.Convert(t.Context(), from, to, input, &output,
						converter.WithTempDir(dir), converter.WithTempInputLimit(4))
					if err == nil || !strings.Contains(err.Error(), "超过大小上限 4 字节") || output.Len() != 0 {
						t.Fatalf("临时输入上限未生效: %v, output=%d", err, output.Len())
					}
					assertTempInputDirEmpty(t, dir)
				})
			}
		}
	}
}

func assertTempInputDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("临时输入未清理: %v %v", entries, err)
	}
}
