package parser

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

func TestPageCacheEvictsOldestLoadedPage(t *testing.T) {
	doc := &Document{pageCacheSize: 2}
	loads := make([]int, 3)
	pages := make([]*Page, 3)
	for index := range pages {
		pageIndex := index
		pages[index] = &Page{
			document: doc,
			load: func(page *Page) error {
				loads[pageIndex]++
				page.pageContent = models.PageContent{Content: &spec.Content{}}
				return nil
			},
		}
	}
	for _, page := range pages[:2] {
		if err := page.EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
	}
	if err := pages[2].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if pages[0].loaded || pages[0].pageContent.Content != nil {
		t.Fatal("最旧页面未被淘汰")
	}
	if !pages[1].loaded || !pages[2].loaded {
		t.Fatal("最近访问页面不应被淘汰")
	}
	if err := pages[0].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if loads[0] != 2 {
		t.Fatalf("重新访问页面加载次数 = %d, want 2", loads[0])
	}
	if pages[1].loaded || pages[1].pageContent.Content != nil {
		t.Fatal("重新加载后最旧页面未被淘汰")
	}
}

func TestPageCacheUsesPageZipEntrySize(t *testing.T) {
	filename := filepath.Join("..", "..", "testdata", "ofd-creator/helloworld.ofd")
	ofd, err := NewOFD(filename)
	if errors.Is(err, os.ErrNotExist) {
		t.Skipf("缺少页面缓存样例 %s", filename)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := ofd.Documents[0]
	page := doc.Document.Pages.Pages[0]
	pagePath := page.BaseLoc.Resolve(doc.BaseLoc).String()
	entry, ok := doc.FileCache.Lookup(pagePath)
	if !ok || entry.UncompressedSize == 0 {
		t.Fatalf("页面 XML ZIP 条目不存在或大小为空: %s", pagePath)
	}
	if err := doc.Pages[0].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if got := doc.pageCache.Weight(); got != int64(entry.UncompressedSize) {
		t.Fatalf("页面缓存权重 = %d, want ZIP 解压大小 %d", got, entry.UncompressedSize)
	}
}

func TestPageCacheKeepsAcquiredPage(t *testing.T) {
	doc := &Document{pageCacheSize: 1}
	page := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	other := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	lease, err := page.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	if err := other.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if !page.loaded || page.pageContent.Content == nil {
		t.Fatal("已固定页面不应被淘汰")
	}
	if other.loaded || other.pageContent.Content != nil {
		t.Fatal("固定页面存在时，新的页面应被优先淘汰")
	}
	lease.Release()
	third := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	if err := third.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if page.loaded || page.pageContent.Content != nil {
		t.Fatal("解除固定后页面应允许被后续缓存压力淘汰")
	}
}

func TestPageCacheDoesNotEvictPageDuringConcurrentLoad(t *testing.T) {
	doc := &Document{pageCacheSize: 1}
	started := make(chan struct{})
	continueLoad := make(chan struct{})
	page := &Page{document: doc, load: func(page *Page) error {
		close(started)
		<-continueLoad
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	other := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	third := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}

	acquired := make(chan error, 1)
	pageLease := make(chan *PageLease, 1)
	go func() {
		lease, err := page.AcquireLease()
		if err == nil {
			pageLease <- lease
		}
		acquired <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("页面加载未开始")
	}
	close(continueLoad)
	if err := <-acquired; err != nil {
		t.Fatal(err)
	}
	lease := <-pageLease
	if err := other.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := third.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := page.WithPageContent(func(content *models.PageContent) error {
		if content.Content == nil {
			t.Fatal("并发缓存压力下固定页面内容被清空")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	lease.Release()
}

func TestDocumentCloseWaitsForPageLease(t *testing.T) {
	doc := &Document{}
	page := NewPage(models.PageContent{Content: &spec.Content{}})
	page.document = doc
	doc.Pages = []*Page{page}
	lease, err := page.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() {
		doc.clearCaches()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("文档清理不应在页面租约释放前完成")
	case <-time.After(20 * time.Millisecond):
	}
	lease.Release()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("页面租约释放后文档清理未完成")
	}
	if page.loaded || page.pageContent.Content != nil {
		t.Fatal("文档清理后页面内容仍存在")
	}
}
