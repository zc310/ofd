package markdown

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klauspost/compress/zip"

	"github.com/zc310/ofd/pkg/converter"
)

func TestRemoteImageAllowsThreeRedirectsAndRejectsFourth(t *testing.T) {
	data := imageTestData(t)
	for _, redirects := range []int{3, 4} {
		t.Run(strconv.Itoa(redirects), func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				requests.Add(1)
				hops, _ := strconv.Atoi(request.URL.Query().Get("hops"))
				if hops < redirects {
					http.Redirect(writer, request, fmt.Sprintf("/image.png?hops=%d", hops+1), http.StatusFound)
					return
				}
				_, _ = writer.Write(data)
			}))
			defer server.Close()
			loader := newImageLoader("")
			loader.allowRemote = true
			loader.allowPrivateAddrs = true
			loader.ctx = t.Context()
			t.Cleanup(loader.close)
			got, err := loader.load(server.URL + "/image.png")
			if redirects == 3 {
				if err != nil || !bytes.Equal(got, data) {
					t.Fatalf("恰好三次重定向应当下载成功: %v", err)
				}
			} else if err == nil || got != nil {
				t.Fatal("超过三次重定向仍下载了图片")
			}
			if requests.Load() != 4 {
				t.Fatalf("实际请求次数为 %d，期望 4", requests.Load())
			}
		})
	}
}

func TestImageLoaderCloseReleasesIdleHTTPConnections(t *testing.T) {
	data := imageTestData(t)
	idle := make(chan struct{}, 1)
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(data)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateIdle:
			idle <- struct{}{}
		case http.StateClosed:
			closed <- struct{}{}
		case http.StateNew, http.StateActive, http.StateHijacked:
		}
	}
	server.Start()
	defer server.Close()
	loader := newImageLoader("")
	loader.allowRemote = true
	loader.allowPrivateAddrs = true
	loader.ctx = t.Context()
	t.Cleanup(loader.close)
	if _, err := loader.load(server.URL + "/image.png"); err != nil {
		t.Fatalf("下载图片失败: %v", err)
	}
	select {
	case <-idle:
	case <-time.After(5 * time.Second):
		t.Fatal("下载完成后连接未进入空闲状态")
	}
	loader.close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("关闭加载器后仍保留空闲 HTTP 连接")
	}
}

func TestConverterRemoteImageOptionControlsEmbeddedResource(t *testing.T) {
	data := imageTestData(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = writer.Write(data)
	}))
	defer server.Close()

	// 只为本测试的导入器实例放行回环图床，公开入口的地址策略保持默认值。
	original, ok := converter.ImporterByName("markdown")
	if !ok {
		t.Fatal("Markdown 导入器未注册")
	}
	converter.RegisterImporter(&markdownImporter{newImages: func(baseDir string) *imageLoader {
		loader := newImageLoader(baseDir)
		loader.allowPrivateAddrs = true
		return loader
	}})
	t.Cleanup(func() { converter.RegisterImporter(original) })

	source := []byte(fmt.Sprintf("# 图片\n\n![remote](%s/image.png)\n", server.URL))
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			var output bytes.Buffer
			if err := converter.Convert(t.Context(), "markdown", "ofd", source, &output,
				converter.WithAllowRemoteResources(enabled)); err != nil {
				t.Fatalf("转换失败: %v", err)
			}
			archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
			if err != nil {
				t.Fatalf("读取 OFD ZIP 失败: %v", err)
			}
			found := false
			for _, file := range archive.File {
				if !strings.HasSuffix(strings.ToLower(file.Name), ".png") {
					continue
				}
				reader, err := file.Open()
				if err != nil {
					t.Fatal(err)
				}
				content, err := io.ReadAll(reader)
				_ = reader.Close()
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Equal(content, data) {
					found = true
				}
			}
			if found != enabled {
				t.Fatalf("图片资源是否内嵌=%t，远程选项=%t", found, enabled)
			}
			wantRequests := int32(0)
			if enabled {
				wantRequests = 1
			}
			if requests.Load() != wantRequests {
				t.Fatalf("请求次数=%d，期望 %d", requests.Load(), wantRequests)
			}
		})
	}
}
