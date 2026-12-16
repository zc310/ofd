package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/server/convertersvc"
	"github.com/zc310/ofd/internal/server/notify"
	"github.com/zc310/ofd/internal/server/runner"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/reader"
)

// 使用测试进程模拟外部转换器，避免依赖系统安装的程序。
func TestExternalServerHelper(t *testing.T) {
	if len(os.Args) != 8 || os.Args[3] != "ofd-server-external-helper" {
		return
	}
	mode, lock, input, output := os.Args[4], os.Args[5], os.Args[6], os.Args[7]
	if mode == "barrier" {
		if err := os.Mkdir(lock, 0o700); err != nil {
			_ = os.WriteFile(lock+".overlap", []byte("overlap"), 0o600)
			t.Fatal("后端发生并行执行:", err)
		}
		defer os.Remove(lock)
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(lock + ".release"); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("等待释放后端超时")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	data, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func externalServerConfig(t *testing.T, mode, lock string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	yaml := fmt.Sprintf(`
providers:
  fake:
    command: %q
    args: ['-test.run=^TestExternalServerHelper$', '--', 'ofd-server-external-helper', %q, %q, '{input}', '{output}']
    timeout: 20s
    max_concurrency: 1
routes:
  .epub: fake
  .htm: fake
  .jpeg: fake
`, program, mode, lock)
	configDir := filepath.Join(dir, "config")
	if err := os.Mkdir(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	yamlPath := filepath.Join(configDir, "converters.yaml")
	if err := os.WriteFile(yamlPath, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		APIKey: testAPIKey, DBPath: filepath.Join(dir, "jobs.db"),
		OutputDir: filepath.Join(dir, "out"), TempDir: filepath.Join(dir, "temp"),
		ExternalConverterConfig: filepath.Join("config", "converters.yaml"),
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "server.json")
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return configPath, yamlPath
}

func TestExternalConfigIsCheckedAtStartup(t *testing.T) {
	configPath, yamlPath := externalServerConfig(t, "copy", "")
	if err := run(&options{configPath: configPath, checkConfig: true}); err != nil {
		t.Fatalf("相对服务配置文件的路径应可读取: %v", err)
	}
	if err := os.WriteFile(yamlPath, []byte("routes: {.epub: missing}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(&options{configPath: configPath, checkConfig: true}); err == nil || !strings.Contains(err.Error(), "external_converter_config") {
		t.Fatalf("无效外部配置应拒绝启动: %v", err)
	}
	if err := os.Remove(yamlPath); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(configPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("缺失的外部配置应拒绝启动: %v", err)
	}
}

func TestExternalRoutesHTTPAndQueuedConversion(t *testing.T) {
	configPath, _ := externalServerConfig(t, "copy", "")
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	s, store, _, list := newTestServerWithList(t, []string{"127.0.0.1"})
	s.convert = newConversionService(cfg, list)
	s.inlineRun = s.convert.Run
	deliverer := notify.NewDeliverer(s.registry, &http.Client{Timeout: time.Second})
	jobRunner := runner.New(store, s.convert, deliverer, runner.Config{
		FastWorkers: 1, HeavyWorkers: 1, NotifyWorkers: 1, PollInterval: 10 * time.Millisecond,
	}, testLogger())
	if err := jobRunner.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer jobRunner.Stop()
	client := newPipeServer(t, s.Handler())
	pdf := testutil.MinimalPDF([]byte("1 1 10 10 re f"), 100, 100)

	t.Run("格式列表", func(t *testing.T) { checkExternalFormats(t, client) })
	t.Run("JSON 上传", func(t *testing.T) { checkExternalJSON(t, client, pdf) })
	t.Run("其他输入方式", func(t *testing.T) { checkExternalSources(t, client, pdf) })
	t.Run("异步任务", func(t *testing.T) { checkExternalQueued(t, client, pdf) })
}

func checkExternalFormats(t *testing.T, client *testHTTPClient) {
	t.Helper()
	formats := do(t, client, http.MethodGet, "/v1/formats", "")
	loadAPIContract(t).response(t, "/v1/formats", http.MethodGet, http.StatusOK, formats)
	var view formatsView
	if err := json.Unmarshal([]byte(formats.body), &view); err != nil {
		t.Fatal(err)
	}
	if want := []string{".epub", ".htm", ".jpeg"}; !reflect.DeepEqual(view.ExternalRoutes, want) {
		t.Fatalf("外部路由 = %v，期望 %v", view.ExternalRoutes, want)
	}
	var epub, htmCount int
	for _, format := range view.Input {
		if format.Name == "epub" && reflect.DeepEqual(format.OutputFormats, []string{"pdf", "ofd"}) {
			epub++
		}
		for _, ext := range format.Extensions {
			if ext == ".htm" {
				htmCount++
			}
		}
	}
	if epub != 1 || htmCount != 1 {
		t.Fatalf("格式列表未正确合并外部路由: %s", formats.body)
	}
}

func checkExternalJSON(t *testing.T, client *testHTTPClient, pdf []byte) {
	t.Helper()
	for _, tc := range []struct {
		name, format, filename, to string
	}{
		{"自定义扩展名转 PDF", "", "book.EPUB", "pdf"},
		{"显式格式转 OFD", ".EPUB", "ignored.bin", "ofd"},
		{"已有格式的非主扩展名", "", "page.HTM", "pdf"},
		{"已有图片格式的扩展名", "", "image.JPEG", "pdf"},
		{"显式 PDF 优先于文件名", "pdf", "book.epub", "ofd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{
				"input":  map[string]any{"kind": "upload", "file_name": tc.filename, "format": tc.format, "bytes": pdf},
				"output": map[string]any{"kind": "stream", "format": tc.to},
			})
			if err != nil {
				t.Fatal(err)
			}
			got := do(t, client, http.MethodPost, "/v1/convert", string(body))
			if got.status != http.StatusOK {
				t.Fatalf("同步转换 = %d %s", got.status, got.body)
			}
			if tc.to == "pdf" && !bytes.Equal([]byte(got.body), pdf) {
				t.Fatal("外部 PDF 的内容发生变化")
			}
			if tc.to == "ofd" {
				doc, err := reader.Open([]byte(got.body))
				if err != nil {
					t.Fatal(err)
				}
				doc.Close()
			}
		})
	}
}

func checkExternalSources(t *testing.T, client *testHTTPClient, pdf []byte) {
	t.Helper()
	t.Run("裸上传和 multipart", func(t *testing.T) {
		raw := doRequest(t, client, http.MethodPost, "/v1/convert?input_format=epub&to=pdf",
			bytes.NewReader(pdf), map[string]string{"Content-Type": "application/octet-stream"})
		if raw.status != http.StatusOK || !bytes.Equal([]byte(raw.body), pdf) {
			t.Fatalf("裸上传转换失败: %d %s", raw.status, raw.body)
		}
		var form bytes.Buffer
		writer := multipart.NewWriter(&form)
		part, err := writer.CreateFormFile("file", "book.epub")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(pdf); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		got := doRequest(t, client, http.MethodPost, "/v1/convert?to=pdf", &form,
			map[string]string{"Content-Type": writer.FormDataContentType()})
		if got.status != http.StatusOK || !bytes.Equal([]byte(got.body), pdf) {
			t.Fatalf("multipart 转换失败: %d %s", got.status, got.body)
		}
	})
	t.Run("白名单 URL", func(t *testing.T) {
		source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(pdf)
		}))
		defer source.Close()
		body, err := json.Marshal(map[string]any{
			"input":  map[string]any{"kind": "url", "url": source.URL + "/book.epub", "file_name": "book.epub"},
			"output": map[string]any{"kind": "stream", "format": "pdf"},
		})
		if err != nil {
			t.Fatal(err)
		}
		got := do(t, client, http.MethodPost, "/v1/convert", string(body))
		if got.status != http.StatusOK || !bytes.Equal([]byte(got.body), pdf) {
			t.Fatalf("URL 输入转换失败: %d %s", got.status, got.body)
		}
	})
}

func checkExternalQueued(t *testing.T, client *testHTTPClient, pdf []byte) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"input":  map[string]any{"kind": "upload", "file_name": "book.epub", "bytes": pdf},
		"output": map[string]any{"kind": "dir", "format": "pdf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	queued := do(t, client, http.MethodPost, "/v1/convert", string(body))
	if queued.status != http.StatusAccepted {
		t.Fatalf("异步提交 = %d %s", queued.status, queued.body)
	}
	submitted := queued.decode(t)
	if submitted["lane"] != "heavy" {
		t.Fatalf("外部转换未进入重通道: %s", queued.body)
	}
	id, ok := submitted["id"].(string)
	if !ok || id == "" {
		t.Fatalf("异步提交未返回任务 ID: %s", queued.body)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		job := do(t, client, http.MethodGet, "/v1/jobs/"+id, "").decode(t)
		switch job["state"] {
		case "succeeded":
			content := do(t, client, http.MethodGet, "/v1/jobs/"+id+"/content", "")
			if content.status != http.StatusOK || !bytes.Equal([]byte(content.body), pdf) {
				t.Fatalf("异步产物不正确: %d", content.status)
			}
			return
		case "failed", "cancelled":
			t.Fatalf("异步转换失败: %v", job)
		}
		if time.Now().After(deadline) {
			t.Fatalf("等待异步转换超时: %v", job)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestExternalRouteDoesNotMatchNormalizedAlias(t *testing.T) {
	configPath, _ := externalServerConfig(t, "copy", "")
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	service := newConversionService(cfg, nil)
	if lane := service.Lane(convertersvc.Spec{
		Input:  convertersvc.Input{FileName: "book.epub"},
		Output: convertersvc.Output{Format: ".PDF"},
	}); lane != convertersvc.LaneHeavy {
		t.Fatalf("输出格式别名应进入重通道: %s", lane)
	}
	if lane := service.Lane(convertersvc.Spec{
		Input:  convertersvc.Input{FileName: "book.epub"},
		Output: convertersvc.Output{Format: "text"},
	}); lane != convertersvc.LaneFast {
		t.Fatalf("非 PDF/OFD 目标不应命中外部路由: %s", lane)
	}
	service.DefaultOptions = []converter.Option{converter.WithChrome(filepath.Join(t.TempDir(), "missing-chrome"))}
	spec := convertersvc.Spec{
		Input:  convertersvc.Input{FileName: "page.html", Bytes: testutil.MinimalPDF([]byte("1 1 10 10 re f"), 100, 100)},
		Output: convertersvc.Output{Kind: convertersvc.OutputStream, Format: "pdf"},
	}
	// 配置了 .htm 时，.html 不应因归一化误用该后端。
	if _, err := service.Run(t.Context(), spec); err == nil {
		t.Fatal(".html 不应命中 .htm 路由")
	}
	// 同样，配置了 .jpeg 时 .jpg 不应因归一化后变成 jpeg 而误命中。
	spec.Input.FileName = "photo.jpg"
	if got := service.Lane(spec); got != convertersvc.LaneFast {
		t.Fatalf(".jpg 不应进入外部路由的重通道: %s", got)
	}
	if _, err := service.Run(t.Context(), spec); err == nil {
		t.Fatal(".jpg 不应命中 .jpeg 路由")
	}
}

func TestExternalOFDRespectsPDFImportBudget(t *testing.T) {
	configPath, _ := externalServerConfig(t, "copy", "")
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	service := newConversionService(cfg, nil)
	service.DefaultOptions = []converter.Option{converter.WithPDFImportOptions(converter.PDFImportOptions{
		Limits: converter.PDFImportLimits{MaxOperations: 1},
	})}
	_, err = service.Run(t.Context(), convertersvc.Spec{
		Input:  convertersvc.Input{FileName: "book.epub", Bytes: testutil.MinimalPDF([]byte("1 1 10 10 re f"), 100, 100)},
		Output: convertersvc.Output{Kind: convertersvc.OutputStream, Format: "ofd"},
	})
	if err == nil || !strings.Contains(err.Error(), "operations") {
		t.Fatalf("外部 PDF 转 OFD 应遵守 PDF 处理量上限: %v", err)
	}
}

func TestExternalProviderSharedConcurrencyAndCancellation(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "provider-lock")
	configPath, _ := externalServerConfig(t, "barrier", lock)
	cfg, err := LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	service := newConversionService(cfg, nil)
	otherService := newConversionService(cfg, nil)
	spec := convertersvc.Spec{
		Input:  convertersvc.Input{FileName: "book.epub", Bytes: testutil.MinimalPDF([]byte("1 1 10 10 re f"), 100, 100)},
		Output: convertersvc.Output{Kind: convertersvc.OutputStream, Format: "pdf"},
	}
	first := make(chan error, 1)
	go func() {
		_, err := service.Run(t.Context(), spec)
		first <- err
	}()
	defer func() { _ = os.WriteFile(lock+".release", nil, 0o600) }()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err := os.Stat(lock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("外部后端未启动")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := otherService.Run(ctx, spec); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("等待共享后端时应可取消: %v", err)
	}
	if _, err := os.Stat(lock + ".overlap"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("同一后端的并发限制未生效: %v", err)
	}
	if err := os.WriteFile(lock+".release", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-first:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("外部后端未结束")
	}
}
