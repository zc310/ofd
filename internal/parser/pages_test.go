package parser

import (
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

func TestPageContentSizeIncludesObjectsWithOptionalBooleans(t *testing.T) {
	size := func(text string) int64 {
		t.Helper()
		data := `<Page><Content><Layer ID="1"><TextObject ID="2" Boundary="0 0 20 10" Visible="false" Fill="false"><TextCode X="0" Y="0">` + text + `</TextCode></TextObject></Layer></Content></Page>`
		content, err := models.ParsePageContentXML([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		return pageContentSize(content)
	}
	small, large := size("A"), size(strings.Repeat("A", 10000))
	if small <= 1 || large < small+9999 {
		t.Fatalf("页面缓存估算未包含正文: 小页面=%d，大页面=%d", small, large)
	}
}

func TestReadPagePhysicalBoxMetadataBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name    string
		xml     string
		want    spec.StBox
		wantErr bool
	}{
		{"prefixed_area", `<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016"><ofd:Area><ofd:PhysicalBox>1 2 100 200</ofd:PhysicalBox></ofd:Area></ofd:Page>`, spec.StBox{X: 1, Y: 2, Width: 100, Height: 200}, false},
		{"no_area", `<Page><Content/></Page>`, spec.StBox{}, false},
		{"empty_page", `<Page/>`, spec.StBox{}, false},
		{"missing_physical_box", `<Page><Area/></Page>`, spec.StBox{}, false},
		{"skip_other_elements", `<Page><Template TemplateID="1"/><Area><PhysicalBox>0 0 100 200</PhysicalBox></Area></Page>`, spec.StBox{Width: 100, Height: 200}, false},
		{"skip_content", `<Page><Content><broken`, spec.StBox{}, false},
		{"truncated_area", `<Page><Area><PhysicalBox>0 0 100 200`, spec.StBox{}, true},
		{"invalid_physical_box", `<Page><Area><PhysicalBox>invalid</PhysicalBox></Area></Page>`, spec.StBox{}, true},
		{"limit_before_root", strings.Repeat(" ", maxPageMetadataXMLBytes+2) + `<Page/>`, spec.StBox{}, true},
		{"limit_before_area", `<Page>` + strings.Repeat(" ", maxPageMetadataXMLBytes+2) + `<Area/></Page>`, spec.StBox{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc, err := container.OpenBytes(parserTestArchive(t, map[string]string{"Page.xml": tc.xml}))
			if err != nil {
				t.Fatal(err)
			}
			defer fc.Close()
			got, err := readPagePhysicalBox(fc, "Page.xml")
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("尺寸元数据 = %+v, %v，期望 %+v，报错=%v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestReadPagePhysicalBoxReportsUnavailablePackage(t *testing.T) {
	if _, err := readPagePhysicalBox(nil, "Page.xml"); err == nil {
		t.Fatal("包为空时应报错")
	}
	fc, err := container.OpenBytes(parserTestArchive(t, map[string]string{"other.xml": `<Other/>`}))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	if _, err := readPagePhysicalBox(fc, "Page.xml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("应保留文件不存在错误，实际为 %v", err)
	}
}

func TestPhysicalBoxMetadataCachesConcurrentResults(t *testing.T) {
	for _, wantErr := range []error{nil, errors.New("metadata failed")} {
		name := "success"
		if wantErr != nil {
			name = "error"
		}
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int32
			want := spec.StBox{Width: 100, Height: 200}
			page := &Page{metadata: func() (spec.StBox, error) {
				calls.Add(1)
				return want, wantErr
			}}
			var workers sync.WaitGroup
			for range 16 {
				workers.Go(func() {
					if got, err := page.PhysicalBoxMetadata(); got != want || err != wantErr {
						t.Errorf("元数据 = %+v, %v，期望 %+v, %v", got, err, want, wantErr)
					}
				})
			}
			workers.Wait()
			if got := calls.Load(); got != 1 {
				t.Fatalf("元数据读取次数 = %d，期望 1", got)
			}
			if page.loaded || page.pinCount.Load() != 0 {
				t.Fatal("元数据读取不应加载或固定页面正文")
			}
		})
	}
}

func TestPageLoadFailureIsCachedWithoutLeakingLease(t *testing.T) {
	wantErr := errors.New("page failed")
	for _, standalone := range []bool{false, true} {
		name := "document"
		if standalone {
			name = "standalone"
		}
		t.Run(name, func(t *testing.T) {
			loads := 0
			page := &Page{load: func(*Page) error {
				loads++
				return wantErr
			}}
			if !standalone {
				page.document = &Document{Pages: []*Page{page}}
			}
			for range 3 {
				if lease, err := page.AcquireLease(); lease != nil || err != wantErr {
					t.Fatalf("加载失败 = %v, %v，期望 nil, %v", lease, err, wantErr)
				}
				if err := page.EnsureLoaded(); err != wantErr {
					t.Fatalf("应保留加载错误，实际为 %v", err)
				}
			}
			if loads != 1 || page.pinCount.Load() != 0 {
				t.Fatalf("加载次数 = %d，租约数 = %d，期望 1, 0", loads, page.pinCount.Load())
			}
			if !standalone {
				page.document.clearCaches()
				if _, err := page.AcquireLease(); err == nil {
					t.Fatal("关闭文档后不应再获取页面租约")
				}
			}
		})
	}
}

func TestWithPageContentHoldsPageLease(t *testing.T) {
	page := NewPage(models.PageContent{Content: &spec.Content{}})
	called := false
	err := page.WithPageContent(func(content *models.PageContent) error {
		called = content != nil && content.Content != nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("页面内容回调未收到已加载内容")
	}
}

func TestPageLeaseReleaseIsIdempotent(t *testing.T) {
	page := NewPage(models.PageContent{Content: &spec.Content{}})
	lease, err := page.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	lease.Release()
	lease.Release()
	if lease.Content() != nil {
		t.Fatal("释放后的租约不应继续返回页面内容")
	}
	if page.pinCount.Load() != 0 {
		t.Fatalf("页面租约计数 = %d, want 0", page.pinCount.Load())
	}
}

func TestPageLeaseWithContentRejectsReleasedLease(t *testing.T) {
	page := NewPage(models.PageContent{Content: &spec.Content{}})
	lease, err := page.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	lease.Release()
	if err := lease.WithContent(func(*models.PageContent) error { return nil }); err == nil {
		t.Fatal("释放后的租约不应继续访问页面内容")
	}
}

func TestAcquireMarksStandalonePageLoaded(t *testing.T) {
	page := &Page{}
	lease, err := page.AcquireLease()
	if err != nil {
		t.Fatal(err)
	}
	lease.Release()
	if !page.loaded {
		t.Fatal("无文档页面 Acquire 后应标记为已加载")
	}
}

func TestPhysicalBoxReturnsValueCopy(t *testing.T) {
	page := NewPage(models.PageContent{Area: &spec.PageArea{PhysicalBox: spec.StBox{Width: 100, Height: 200}}})
	box, err := page.PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	box.Width = 999
	original, err := page.PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	if original.Width != 100 {
		t.Fatalf("页面物理区域被外部修改: %v", original.Width)
	}
}

func TestReadPagePhysicalBoxOnlyReadsArea(t *testing.T) {
	content := `<?xml version="1.0" encoding="UTF-8"?>
<Page>
  <Area><PhysicalBox>0 0 100 200</PhysicalBox></Area>
  <Content><Layer><TextObject>This content must not be decoded.</TextObject></Layer></Content>
</Page>`
	fileCache, err := container.OpenBytes(parserTestArchive(t, map[string]string{"Pages/Page_0/Content.xml": content}))
	if err != nil {
		t.Fatal(err)
	}
	defer fileCache.Close()

	box, err := readPagePhysicalBox(fileCache, spec.StLoc("Pages/Page_0/Content.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if box != (spec.StBox{Width: 100, Height: 200}) {
		t.Fatalf("页面尺寸 = %+v, want 100 x 200", box)
	}
}
