package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

func TestPageBatchLoadsAllInvoicePagesFromMemory(t *testing.T) {
	filename := filepath.Join("..", "..", "testdata", "ofdrw", "999.ofd")
	data, err := os.ReadFile(filename)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少测试文档: %s", filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	var model *documentModel
	if err := handleRequest(&model, request{filename: "999.ofd", input: data}, nil); err != nil {
		t.Fatal(err)
	}
	defer model.close()
	for first := 0; first < len(model.pages); first += pageSceneCacheEntries {
		pages := make([]int, min(pageSceneCacheEntries, len(model.pages)-first))
		for i := range pages {
			pages[i] = first + i
		}
		results, err := loadPageBatch(context.Background(), model, pages)
		if err != nil {
			t.Fatal(err)
		}
		for _, result := range results {
			if result.err != nil || result.scene == nil {
				t.Errorf("第 %d 页加载失败: %v", result.page+1, result.err)
			}
		}
	}
}

func TestPageBatchLoadsZSBKPagesFromMemory(t *testing.T) {
	filename := filepath.Join("..", "..", "testdata", "ofdrw", "zsbk.ofd")
	data, err := os.ReadFile(filename)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少测试文档: %s", filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	model, err := openDocumentInput("zsbk.ofd", data)
	if err != nil {
		t.Fatal(err)
	}
	defer model.close()
	var view continuousView
	view.reset(0)
	pages := make([]int, len(model.pages))
	for page := range pages {
		pages[page] = page
	}
	results, err := loadPageBatch(context.Background(), model, pages)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range results {
		if page.err != nil || page.scene == nil {
			t.Fatalf("第 %d 页加载失败: %v", page.page+1, page.err)
		}
	}
	view.visible = pages
	view.pending = continuousPagesRequest
	view.accept(result{pages: results})
	for _, page := range pages {
		if _, ok := view.entries.Get(page); !ok || view.blocked[page] {
			t.Errorf("第 %d 页未进入连续阅读缓存", page+1)
		}
	}
	if view.entries.Weight() <= pageSceneCacheBytes {
		t.Fatal("样本必须覆盖可见页合计超过缓存预算的情况")
	}
}

type batchWeightedScene struct {
	*canvas.Canvas

	weight int64
}

func (s *batchWeightedScene) Weight() int64   { return s.weight }
func (s *batchWeightedScene) Width() float64  { return s.W }
func (s *batchWeightedScene) Height() float64 { return s.H }

func TestPageBatchKeepsCurrentPageAndReportsIndividualErrors(t *testing.T) {
	m, err := openDocument(createTestDocument(t))
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	first := m.scene
	items, err := loadPageBatch(context.Background(), m, []int{1, 9, 0, 1})
	if err != nil || len(items) != 4 {
		t.Fatalf("批量加载失败: %v", err)
	}
	if items[0].scene == nil || !errors.Is(items[1].err, errPageRange) || items[2].scene != first || items[3].scene != items[0].scene {
		t.Fatalf("批次页面结果错误: %+v", items)
	}
	if m.current != 0 || m.scene != first {
		t.Fatal("预加载不应改变当前页")
	}
	if m.scenes.Len() > pageSceneCacheEntries || m.scenes.Weight() > pageSceneCacheBytes {
		t.Fatal("页面缓存超出预算")
	}
}

func TestPageBatchLimitsAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loadPageBatch(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误丢失: %v", err)
	}
	if _, err := loadPageBatch(context.Background(), nil, nil); !errors.Is(err, errNoDocument) {
		t.Fatalf("缺少文档未报告错误: %v", err)
	}
	m := &documentModel{pages: make([]viewerPage, 1), scene: &batchWeightedScene{Canvas: canvas.New(1, 1), weight: pageSceneCacheBytes/2 + 1}}
	if _, err := loadPageBatch(context.Background(), m, make([]int, pageSceneCacheEntries+1)); !errors.Is(err, errBatchSize) {
		t.Fatalf("批次条目数未限制: %v", err)
	}
	items, err := loadPageBatch(context.Background(), m, []int{0, 0})
	if err != nil || items[0].err != nil || items[1].err != nil || items[0].scene == nil || items[1].scene == nil {
		t.Fatalf("单页未超限时不应拒绝后续页: %+v, %v", items, err)
	}
	m.scene = &batchWeightedScene{Canvas: canvas.New(1, 1), weight: pageSceneCacheBytes + 1}
	items, err = loadPageBatch(context.Background(), m, []int{0})
	if err != nil || !errors.Is(items[0].err, errBatchWeight) || items[0].scene != nil {
		t.Fatalf("单页重量未限制: %+v, %v", items, err)
	}
}

func TestWorkerPageBatchUsesSameDocumentSession(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	requests, results := make(chan request, 1), make(chan result, 1)
	done := make(chan struct{})
	go func() { defer close(done); runWorker(ctx, requests, results, func() {}, nil) }()
	defer func() { cancel(); <-done }()
	requests <- request{filename: createTestDocument(t)}
	first := <-results
	if first.err != nil || first.session == nil {
		t.Fatalf("打开失败: %v", first.err)
	}
	lease := first.session.acquire()
	if lease == nil {
		t.Fatal("无法取得租约")
	}
	defer lease.release()
	requests <- request{pages: []int{0, 1}}
	select {
	case response := <-results:
		if response.err != nil || response.session != first.session || response.page != 0 || len(response.pages) != 2 || response.pages[1].scene == nil {
			t.Fatalf("批次响应错误: %+v", response)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("页面批次未完成")
	}
}
