package markdown

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yuin/goldmark/v2/parser"
)

func imageTestData(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	if err := png.Encode(&output, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func writeImageTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalImagesStayWithinBaseDirectory(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	if err := os.MkdirAll(filepath.Join(base, "images"), 0o700); err != nil {
		t.Fatal(err)
	}
	data := imageTestData(t)
	writeImageTestFile(t, filepath.Join(base, "image.png"), data)
	writeImageTestFile(t, filepath.Join(base, "images", "image.png"), data)
	writeImageTestFile(t, filepath.Join(dir, "outside.png"), data)
	for _, tc := range []struct {
		source string
		allow  bool
	}{
		{source: "image.png", allow: true},
		{source: "images/image.png", allow: true},
		{source: "images/../image.png", allow: true},
		{source: "../outside.png"},
		{source: filepath.Join(base, "image.png")},
		{source: filepath.Join(dir, "outside.png")},
		{source: "file://" + filepath.ToSlash(filepath.Join(dir, "outside.png"))},
		{source: "https://example.com/image.png"},
		{source: "//example.com/image.png"},
		{source: "images"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			loader := newImageLoader(base)
			t.Cleanup(loader.close)
			got, err := loader.load(tc.source)
			if tc.allow {
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("目录内图片无法读取: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatalf("不允许的图片被读取: %q, %v", tc.source, err)
			}
		})
	}
}

func TestLocalImageSymlinksCannotEscapeBaseDirectory(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base")
	if err := os.Mkdir(base, 0o700); err != nil {
		t.Fatal(err)
	}
	data := imageTestData(t)
	writeImageTestFile(t, filepath.Join(base, "image.png"), data)
	writeImageTestFile(t, filepath.Join(dir, "outside.png"), data)
	for _, tc := range []struct {
		name   string
		target string
		source string
		allow  bool
	}{
		{name: "inside-file", target: "image.png", source: "inside-file", allow: true},
		{name: "inside-dir", target: ".", source: "inside-dir/image.png", allow: true},
		{name: "outside-file", target: "../outside.png", source: "outside-file"},
		{name: "outside-dir", target: "..", source: "outside-dir/outside.png"},
		{name: "absolute-inside", target: filepath.Join(base, "image.png"), source: "absolute-inside"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Symlink(tc.target, filepath.Join(base, tc.name)); err != nil {
				if errors.Is(err, os.ErrPermission) || errors.Is(err, errors.ErrUnsupported) {
					t.Skipf("环境不支持创建符号链接: %v", err)
				}
				t.Fatal(err)
			}
			loader := newImageLoader(base)
			t.Cleanup(loader.close)
			got, err := loader.load(tc.source)
			if tc.allow {
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("目录内相对符号链接读取失败: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatalf("不允许的符号链接被读取: %q, %v", tc.source, err)
			}
		})
	}
}

func TestImagesWithoutBaseDirectoryOnlyAllowDataURI(t *testing.T) {
	data := imageTestData(t)
	path := filepath.Join(t.TempDir(), "image.png")
	writeImageTestFile(t, path, data)
	loader := newImageLoader("")
	t.Cleanup(loader.close)
	for _, source := range []string{"image.png", path} {
		if got, err := loader.load(source); err == nil || got != nil {
			t.Fatalf("无基准目录时读取了本地图片: %q", source)
		}
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	if got, err := loader.load(uri); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("无基准目录时内联图片读取失败: %v", err)
	}
}

func TestLocalAndDataURIImagesEnforceSingleImageByteLimit(t *testing.T) {
	data := imageTestData(t)
	dir := t.TempDir()
	writeImageTestFile(t, filepath.Join(dir, "image.png"), data)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	for _, source := range []string{"image.png", uri} {
		for _, limit := range []int64{int64(len(data)), int64(len(data) - 1)} {
			loader := newImageLoader(dir)
			t.Cleanup(loader.close)
			loader.maxBytes = limit
			got, err := loader.load(source)
			if limit == int64(len(data)) {
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("恰好达到单图上限的图片被拒绝: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatal("超过单图上限的图片未被拒绝")
			}
		}
	}
}

func TestImageBudgetIsSharedAcrossLocalInlineAndNestedReferences(t *testing.T) {
	data := imageTestData(t)
	dir := t.TempDir()
	writeImageTestFile(t, filepath.Join(dir, "image.png"), data)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	source := []byte("![first](image.png)\n\n> ![inline](" + uri + ")\n\n- ![repeat](image.png)\n")
	loader := newImageLoader(dir)
	t.Cleanup(loader.close)
	loader.remaining = int64(2 * len(data))
	root := parser.New().Parse(source)
	p := mdParser{source: source, images: loader}
	images := 0
	for _, block := range p.blocks(root, 0) {
		if block.Kind == "image" {
			images++
		}
	}
	if images != 2 || loader.remaining != 0 {
		t.Fatalf("图片预算未在嵌套块之间共享: images=%d remaining=%d", images, loader.remaining)
	}
}

func TestImageReaderStopsAfterLimitPlusOneByte(t *testing.T) {
	for _, total := range []int64{7, 100} {
		loader := newImageLoader("")
		loader.maxBytes = 7
		loader.remaining = total
		reader := strings.NewReader(strings.Repeat("x", 1000))
		if data, err := loader.read(reader, min(loader.maxBytes, loader.remaining)); err == nil || data != nil {
			t.Fatal("超限读取未被拒绝")
		}
		if reader.Len() != 992 || loader.remaining != total-8 {
			t.Fatalf("读取超出了探测所需的上限: unread=%d remaining=%d", reader.Len(), loader.remaining)
		}
	}
}

func TestInvalidImageBytesStillConsumeSharedBudget(t *testing.T) {
	loader := newImageLoader("")
	loader.remaining = 3
	if _, err := loader.load("data:image/png;base64,YmFk"); err == nil {
		t.Fatal("无效图片未被拒绝")
	}
	if loader.remaining != 0 {
		t.Fatalf("无效图片读取的字节未计入预算: %d", loader.remaining)
	}
	if _, err := loader.load("data:image/png;base64,YmFk"); err == nil {
		t.Fatal("预算耗尽后仍加载了图片")
	}
}

func TestRemoteImageDownloadsWhenEnabled(t *testing.T) {
	data := imageTestData(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = t.Context()
	t.Cleanup(loader.close)
	got, err := loader.load(server.URL + "/image.png")
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("远程图片下载失败: %v", err)
	}
}

func TestRemoteImageRejectsUnsupportedSchemes(t *testing.T) {
	for _, source := range []string{
		"ftp://example.com/image.png",
		"//example.com/image.png",
		"file:///tmp/image.png",
	} {
		loader := newImageLoader("")
		loader.allowRemote = true
		loader.ctx = t.Context()
		if got, err := loader.load(source); err == nil || got != nil {
			t.Fatalf("不支持的远程协议被读取: %q", source)
		}
		loader.close()
	}
}

func TestRemoteImageRejectsNonSuccessStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "missing", http.StatusNotFound)
	}))
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = t.Context()
	t.Cleanup(loader.close)
	if got, err := loader.load(server.URL + "/missing.png"); err == nil || got != nil {
		t.Fatalf("非成功状态的远程图片被读取: %v", err)
	}
}

func TestRemoteImageHonoursByteLimit(t *testing.T) {
	data := imageTestData(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = t.Context()
	loader.maxBytes = 8
	t.Cleanup(loader.close)
	if got, err := loader.load(server.URL + "/image.png"); err == nil || got != nil {
		t.Fatalf("超过单图上限的远程图片被读取: %v", err)
	}
}

func TestRemoteImageHonoursTimeout(t *testing.T) {
	data := imageTestData(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = t.Context()
	loader.timeout = 50 * time.Millisecond
	t.Cleanup(loader.close)
	if got, err := loader.load(server.URL + "/slow.png"); err == nil || got != nil {
		t.Fatalf("超时的远程图片被读取: %v", err)
	}
}

func TestRemoteImageHonoursCancellation(t *testing.T) {
	data := imageTestData(t)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = ctx
	t.Cleanup(loader.close)
	if got, err := loader.load(server.URL + "/image.png"); err == nil || got != nil {
		t.Fatalf("取消后的远程图片被读取: %v", err)
	}
}

func TestRemoteImageRejectsPrivateAddressesByDefault(t *testing.T) {
	data := imageTestData(t)
	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = writer.Write(data)
	}))
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.ctx = t.Context()
	t.Cleanup(loader.close)
	if got, err := loader.load(server.URL + "/image.png"); err == nil || got != nil {
		t.Fatalf("受限回环地址的图片被读取: %v", err)
	}
	if requests != 0 {
		t.Fatal("受限地址仍建立了连接")
	}
}

func TestIsBlockedRemoteIP(t *testing.T) {
	for _, tc := range []struct {
		address string
		blocked bool
	}{
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"172.16.0.1", true},
		{"192.168.1.1", true},
		{"100.64.0.0", true},
		{"100.100.100.200", true},
		{"100.127.255.255", true},
		{"::ffff:100.100.100.200", true},
		{"169.254.169.254", true},
		{"224.0.0.1", true},
		{"0.0.0.0", true},
		{"::1", true},
		{"fe80::1", true},
		{"fc00::1", true},
		{"invalid", true},
		{"100.63.255.255", false},
		{"100.128.0.0", false},
		{"8.8.8.8", false},
		{"2606:4700:4700::1111", false},
	} {
		if got := isBlockedRemoteIP(net.ParseIP(tc.address)); got != tc.blocked {
			t.Fatalf("isBlockedRemoteIP(%q)=%t，期望 %t", tc.address, got, tc.blocked)
		}
	}
}
