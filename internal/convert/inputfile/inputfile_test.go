package inputfile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreparePreservesExtensionAndCleansUp(t *testing.T) {
	for _, ext := range []string{".mhtml", ".html", ".docx", ".xlsx", ".xps"} {
		for _, reader := range []bool{false, true} {
			t.Run(ext+map[bool]string{false: "/bytes", true: "/reader"}[reader], func(t *testing.T) {
				data := []byte("输入数据")
				var input any = data
				if reader {
					input = bytes.NewReader(data)
				}
				dir := t.TempDir()
				path, cleanup, err := Prepare(t.Context(), input, Options{TempDir: dir, Extension: ext})
				if err != nil {
					t.Fatal(err)
				}
				defer cleanup()
				if filepath.Ext(path) != ext || filepath.Dir(path) != dir {
					t.Fatalf("临时路径不符合配置: %s", path)
				}
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("临时输入内容不一致: %q, %v", got, err)
				}
				cleanup()
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("临时输入未删除: %v", err)
				}
			})
		}
	}
}

func TestPrepareLimitAndReadFailuresCleanUp(t *testing.T) {
	readFailure := errors.New("模拟读取失败")
	for _, tc := range []struct {
		name  string
		input any
		limit int64
		want  error
		ok    bool
	}{
		{name: "恰好上限", input: strings.NewReader("1234"), limit: 4, ok: true},
		{name: "空输入", input: []byte{}, limit: 4, ok: true},
		{name: "Reader超限", input: strings.NewReader("12345"), limit: 4},
		{name: "字节超限", input: []byte("12345"), limit: 4},
		{name: "读取失败", input: failingReader{err: readFailure}, want: readFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path, cleanup, err := Prepare(t.Context(), tc.input, Options{TempDir: dir, Extension: ".xps", Limit: tc.limit})
			defer cleanup()
			if tc.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || path != "" || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("错误输入处理异常: path=%q err=%v", path, err)
			}
			assertEmpty(t, dir)
		})
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

type cancelReader struct{ cancel context.CancelFunc }

func (r cancelReader) Read(data []byte) (int, error) {
	r.cancel()
	return copy(data, "partial"), nil
}

func TestPrepareReturnsCancellationAndRemovesPartialFile(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	path, cleanup, err := Prepare(ctx, cancelReader{cancel: cancel}, Options{TempDir: dir, Extension: ".xps"})
	defer cleanup()
	if err != context.Canceled || path != "" { //nolint:errorlint // 转换契约要求原样返回 ctx.Err()。
		t.Fatalf("取消错误没有原样返回: path=%q err=%v", path, err)
	}
	assertEmpty(t, dir)
}

func TestPrepareKeepsPathInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "original.mht")
	got, cleanup, err := Prepare(t.Context(), path, Options{Extension: ".html", Limit: 1})
	defer cleanup()
	if err != nil || got != path {
		t.Fatalf("路径输入被改变: %q %v", got, err)
	}
}

type streamingReader struct {
	dir     string
	written int64
}

func (r *streamingReader) Read(data []byte) (int, error) {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return 0, err
	}
	if len(entries) != 1 {
		return 0, errors.New("读取输入前应已创建临时文件")
	}
	info, err := entries[0].Info()
	if err != nil {
		return 0, err
	}
	if info.Size() != r.written {
		return 0, errors.New("继续读取输入前应已将上一块数据写入磁盘")
	}
	if r.written >= 128*1024 {
		return 0, io.EOF
	}
	n := min(len(data), 4096)
	clear(data[:n])
	r.written += int64(n)
	return n, nil
}

func TestPrepareStreamsInputBeforeReadingNextChunk(t *testing.T) {
	dir := t.TempDir()
	input := &streamingReader{dir: dir}
	path, cleanup, err := Prepare(t.Context(), input, Options{TempDir: dir, Extension: ".docx"})
	defer cleanup()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() != 128*1024 {
		t.Fatalf("流式写入结果不完整: %v %v", info, err)
	}
}

// WriterTo 若被错误复用，会绕过逐次读取时的取消检查。
type readerWithWriterTo struct{ cancelReader }

func (readerWithWriterTo) WriteTo(io.Writer) (int64, error) {
	return 0, errors.New("取消包装被 WriterTo 绕过")
}

func TestPrepareDoesNotBypassCancellationViaWriterTo(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, cleanup, err := Prepare(ctx, readerWithWriterTo{cancelReader{cancel: cancel}}, Options{TempDir: dir})
	defer cleanup()
	if err != context.Canceled { //nolint:errorlint // 转换契约要求原样返回 ctx.Err()。
		t.Fatalf("WriterTo 绕过了取消检查: %v", err)
	}
	assertEmpty(t, dir)
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("临时输入未清理: %v %v", entries, err)
	}
}
