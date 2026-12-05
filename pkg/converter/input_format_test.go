package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

func TestConvertRejectsOutputOnlyInputExtensions(t *testing.T) {
	for _, extension := range []string{".txt", ".webp", ".ps", ".tex"} {
		t.Run(extension, func(t *testing.T) {
			var output bytes.Buffer
			err := Convert(t.Context(), "", "pdf", "input"+extension, &output)
			if err == nil || !strings.Contains(err.Error(), "不支持导入格式") || output.Len() != 0 {
				t.Fatalf("仅支持输出的扩展名未在解析前拒绝: %v，输出 %d 字节", err, output.Len())
			}
		})
	}
}

func TestOFDDetectionRequiresRootEntryInZIPDirectory(t *testing.T) {
	for _, tc := range []struct {
		name      string
		entry     string
		directory bool
		truncated bool
		wantOFD   bool
	}{
		{name: "根入口", entry: "OFD.xml", wantOFD: true},
		{name: "嵌套同名文件", entry: "nested/OFD.xml"},
		{name: "仅文件内容和注释包含名称", entry: "readme.txt"},
		{name: "名称大小写错误", entry: "ofd.xml"},
		{name: "同名目录", entry: "OFD.xml", directory: true},
		{name: "只有本地条目没有中央目录", entry: "OFD.xml", truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var archive bytes.Buffer
			writer := zip.NewWriter(&archive)
			header := &zip.FileHeader{Name: tc.entry, Method: zip.Store}
			if tc.directory {
				// 保留不带斜杠的目录名以检验条目类型。
				header.SetMode(0o755 | os.ModeDir)
			}
			entry, err := writer.CreateHeader(header)
			if err != nil {
				t.Fatal(err)
			}
			if !tc.directory {
				if _, err := entry.Write([]byte("OFD.xml")); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.SetComment("OFD.xml"); err != nil {
				t.Fatal(err)
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			data := archive.Bytes()
			if tc.truncated {
				directoryOffset := bytes.Index(data, []byte("PK\x01\x02"))
				if directoryOffset < 0 {
					t.Fatal("测试 ZIP 缺少中央目录")
				}
				data = data[:directoryOffset]
			}
			for _, input := range []any{data, iotest.OneByteReader(bytes.NewReader(data))} {
				format, prepared, err := detectInputFormat(t.Context(), input)
				if (err == nil && format == "ofd") != tc.wantOFD {
					t.Fatalf("输入 %T 识别为 %q，错误 %v", input, format, err)
				}
				if tc.wantOFD {
					got, ok := prepared.([]byte)
					if !ok || !bytes.Equal(got, data) {
						t.Fatalf("ZIP 探测丢失了原始输入: %T", prepared)
					}
				}
			}
		})
	}
}

type sniffingImporter struct {
	name  string
	sniff func([]byte) bool
}

func (i sniffingImporter) Name() string             { return i.name }
func (sniffingImporter) Extensions() []string       { return nil }
func (sniffingImporter) MIME() string               { return "application/test" }
func (i sniffingImporter) Sniff(header []byte) bool { return i.sniff(header) }
func (sniffingImporter) Import(input any, output io.Writer, _ *Converter) error {
	if data, ok := input.([]byte); ok {
		_, err := output.Write(data)
		return err
	}
	reader, ok := input.(io.Reader)
	if !ok {
		return errors.New("测试导入器收到不支持的输入类型")
	}
	_, err := io.Copy(output, reader)
	return err
}

func TestConvertSnifferPreservesBytesAndReaderContents(t *testing.T) {
	preserveRegistry(t)
	RegisterImporter(sniffingImporter{
		name: "test-sniff",
		sniff: func(header []byte) bool {
			if len(header) > sniffHeaderSize {
				t.Fatalf("传给 Sniff 的头部过长: %d", len(header))
			}
			// 扩展接口可查询注册表，不能在持锁时被调用。
			_ = ImportFormats()
			return bytes.HasPrefix(header, []byte("SNIFF"))
		},
	})
	for _, data := range [][]byte{[]byte("SNIFF"), bytes.Repeat([]byte("SNIFF"), 2000)} {
		for _, input := range []any{data, bytes.NewReader(data), iotest.OneByteReader(bytes.NewReader(data))} {
			var output bytes.Buffer
			if err := Convert(t.Context(), "", "ofd", input, &output); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(output.Bytes(), data) {
				t.Fatalf("输入 %T 探测后内容变化: 得到 %d 字节，期望 %d 字节", input, output.Len(), len(data))
			}
		}
	}
}

func TestSnifferSelectionUsesRegisteredNameOrder(t *testing.T) {
	preserveRegistry(t)
	for _, name := range []string{"z-test-sniff", "a-test-sniff"} {
		RegisterImporter(sniffingImporter{
			name:  name,
			sniff: func(header []byte) bool { return bytes.Equal(header, []byte("SNIFF")) },
		})
	}
	format, err := sniffInputFormat([]byte("SNIFF"))
	if err != nil || format != "a-test-sniff" {
		t.Fatalf("重叠识别结果不稳定: %q, %v", format, err)
	}
}

func TestConvertAutoDetectionPreservesReaderErrors(t *testing.T) {
	readErr := errors.New("输入读取失败")
	for _, prefix := range [][]byte{nil, append([]byte("PK\x03\x04"), make([]byte, sniffHeaderSize)...)} {
		input := io.MultiReader(bytes.NewReader(prefix), iotest.ErrReader(readErr))
		err := Convert(t.Context(), "", "text", input, io.Discard)
		if !errors.Is(err, readErr) {
			t.Fatalf("前缀 %d 字节时丢失读取错误: %v", len(prefix), err)
		}
	}
}

type formatReaderFunc func([]byte) (int, error)

func (read formatReaderFunc) Read(data []byte) (int, error) { return read(data) }

func TestConvertCancellationDuringAutoDetectionReturnsContextError(t *testing.T) {
	for _, prefix := range [][]byte{nil, append([]byte("PK\x03\x04"), make([]byte, sniffHeaderSize)...)} {
		ctx, cancel := context.WithCancel(t.Context())
		input := io.MultiReader(bytes.NewReader(prefix), formatReaderFunc(func([]byte) (int, error) {
			cancel()
			return 0, io.EOF
		}))
		err := Convert(ctx, "", "text", input, io.Discard)
		cancel()
		if err != context.Canceled { //nolint:errorlint // 此处验证取消错误原样返回，不能只检查包装链。
			t.Fatalf("前缀 %d 字节时未原样返回取消错误: %v", len(prefix), err)
		}
	}
}

func TestExplicitInputFormatBypassesSniffing(t *testing.T) {
	preserveRegistry(t)
	RegisterImporter(sniffingImporter{
		name: "test-sniff",
		sniff: func([]byte) bool {
			t.Fatal("显式指定 from 时仍调用了 Sniff")
			return false
		},
	})
	input := []byte("没有魔数的输入")
	var output bytes.Buffer
	if err := Convert(t.Context(), "test-sniff", "ofd", bytes.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(output.Bytes(), input) {
		t.Fatal("显式指定格式时输入内容变化")
	}
}
