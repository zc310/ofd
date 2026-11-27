package parser

import (
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

// buildPageResPackage 生成只含一个页面的最小 OFD 包：pageRes 为 Content.xml 中
// 的 PageRes 取值，entries 为额外的包内条目。
func buildPageResPackage(t *testing.T, pageRes string, entries map[string]string) []byte {
	t.Helper()
	content := `<?xml version="1.0" encoding="UTF-8"?>
<Page xmlns="http://www.ofdspec.org/2016">
  <PageRes>` + pageRes + `</PageRes>
  <Content><Layer ID="1"/></Content>
</Page>`
	files := map[string]string{
		"OFD.xml":                        `<?xml version="1.0" encoding="UTF-8"?><OFD xmlns="http://www.ofdspec.org/2016"><DocBody><DocRoot>Doc_0/Document.xml</DocRoot></DocBody></OFD>`,
		"Doc_0/Document.xml":             `<?xml version="1.0" encoding="UTF-8"?><Document xmlns="http://www.ofdspec.org/2016"><Pages><Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/></Pages></Document>`,
		"Doc_0/Pages/Page_0/Content.xml": content,
	}
	maps.Copy(files, entries)
	return parserTestArchive(t, files)
}

func openPageResDocument(t *testing.T, data []byte) *Document {
	t.Helper()
	ofd, err := NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ofd.Close() })
	if len(ofd.Documents) != 1 {
		t.Fatalf("document count = %d, want 1", len(ofd.Documents))
	}
	return ofd.Documents[0]
}

// 渲染链路上容忍把 PageRes 写成相对文档体目录的路径。
func TestPageResourceFallsBackToDocumentBase(t *testing.T) {
	entries := map[string]string{
		"Doc_0/Pages/Page_0/PageRes.xml": `<Res xmlns="http://www.ofdspec.org/2016"><DrawParams><DrawParam ID="7" LineWidth="0.5"/></DrawParams></Res>`,
	}
	doc := openPageResDocument(t, buildPageResPackage(t, "Pages/Page_0/PageRes.xml", entries))
	page := doc.Pages[0]
	if err := page.EnsureLoaded(); err != nil {
		t.Fatalf("页面资源回退后仍读取失败: %v", err)
	}
	locations := page.PageResourceLocations()
	if len(locations) != 1 || locations[0] != "Doc_0/Pages/Page_0/PageRes.xml" {
		t.Fatalf("页面资源路径 = %v, want [Doc_0/Pages/Page_0/PageRes.xml]", locations)
	}
}

// 页面目录下的资源文件优先于文档体目录下的同名文件。
func TestPageResourcePrefersPageDirectory(t *testing.T) {
	entries := map[string]string{
		"Doc_0/Pages/Page_0/PageRes.xml": `<Res xmlns="http://www.ofdspec.org/2016"><DrawParams><DrawParam ID="7" LineWidth="0.5"/></DrawParams></Res>`,
		"Doc_0/PageRes.xml":              `<Res xmlns="http://www.ofdspec.org/2016"><DrawParams><DrawParam ID="9" LineWidth="9"/></DrawParams></Res>`,
	}
	doc := openPageResDocument(t, buildPageResPackage(t, "PageRes.xml", entries))
	if err := doc.Pages[0].EnsureLoaded(); err != nil {
		t.Fatalf("页面资源读取失败: %v", err)
	}
	if got := doc.Pages[0].PageResourceLocations(); len(got) != 1 || got[0] != "Doc_0/Pages/Page_0/PageRes.xml" {
		t.Fatalf("页面资源路径 = %v, want 页面目录下的 PageRes.xml", got)
	}
	if doc.GetDrawParam(spec.StID(9)) != nil {
		t.Fatal("文档体目录下的同名资源不应被读入")
	}
}

// 两处都没有资源文件时按规范基准（页面目录）报错。
func TestPageResourceMissingKeepsPageDirectoryPath(t *testing.T) {
	doc := openPageResDocument(t, buildPageResPackage(t, "Pages/Page_0/PageRes.xml", nil))
	err := doc.Pages[0].EnsureLoaded()
	if err == nil {
		t.Fatal("缺失页面资源文件时应返回错误")
	}
	if !strings.Contains(err.Error(), "Doc_0/Pages/Page_0/Pages/Page_0/PageRes.xml") {
		t.Fatalf("错误信息 = %v, want 页面目录基准的路径", err)
	}
}

func TestPageResourceEvictionDoesNotLockUnloadedPages(t *testing.T) {
	doc := openPageResDocument(t, buildPageResPackage(t, "Res.xml", map[string]string{
		"Doc_0/Document.xml": `<Document><Pages><Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/>
<Page ID="2" BaseLoc="Other.xml"/><Page ID="3" BaseLoc="Unused.xml"/></Pages></Document>`,
		"Doc_0/Pages/Page_0/Res.xml": `<Res><MultiMedias><MultiMedia ID="7" Type="Image"><MediaFile>image.png</MediaFile></MultiMedia></MultiMedias></Res>`,
		"Doc_0/Other.xml":            `<Page><Content/></Page>`,
	}))
	doc.pageCacheSize = 1
	if err := doc.Pages[0].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	unused := doc.Pages[2]
	unused.mu.Lock()
	done := make(chan error, 1)
	go func() { done <- doc.Pages[1].EnsureLoaded() }()
	select {
	case err := <-done:
		unused.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		unused.mu.Unlock()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		t.Fatal("淘汰页资源等待了未加载页面的锁")
	}
	if doc.GetMedia(7) != nil || len(doc.resourcePages) != 0 {
		t.Fatal("淘汰后仍持有页资源")
	}
}

func TestPageResourceReplacementKeepsDocumentOrderAfterReverseLoading(t *testing.T) {
	files := map[string]string{
		"OFD.xml": `<OFD><DocBody><DocRoot>Document.xml</DocRoot></DocBody></OFD>`,
		"Document.xml": `<Document><Pages><Page ID="1" BaseLoc="One.xml"/><Page ID="2" BaseLoc="Two.xml"/>
<Page ID="3" BaseLoc="Three.xml"/><Page ID="4" BaseLoc="Empty.xml"/></Pages></Document>`,
		"One.xml":      `<Page><PageRes>OneRes.xml</PageRes></Page>`,
		"Two.xml":      `<Page><PageRes>TwoRes.xml</PageRes></Page>`,
		"Three.xml":    `<Page><PageRes>ThreeRes.xml</PageRes></Page>`,
		"Empty.xml":    `<Page><Content/></Page>`,
		"OneRes.xml":   `<Res><MultiMedias><MultiMedia ID="7" Type="Image"><MediaFile>one.png</MediaFile></MultiMedia></MultiMedias></Res>`,
		"TwoRes.xml":   `<Res><MultiMedias><MultiMedia ID="7" Type="Image"><MediaFile>two.png</MediaFile></MultiMedia></MultiMedias></Res>`,
		"ThreeRes.xml": `<Res><MultiMedias><MultiMedia ID="7" Type="Image"><MediaFile>three.png</MediaFile></MultiMedia></MultiMedias></Res>`,
	}
	ofd, err := NewOFD(parserTestArchive(t, files), Options{PageCacheCapacity: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := ofd.Documents[0]
	for _, index := range []int{2, 1, 0, 2, 1, 3} {
		if err := doc.Pages[index].EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
	}
	if got := doc.GetMedia(7); got == nil || got.MediaFile != "two.png" {
		t.Fatalf("重复 ID 资源未按文档顺序恢复：%+v", got)
	}
	if err := ofd.Close(); err != nil {
		t.Fatal(err)
	}
	if len(doc.resourcePages) != 0 {
		t.Fatal("文档关闭后仍保留页资源归属")
	}
}

func TestFailedPageResourcesDoNotPublishContentOrOverrideDocumentResources(t *testing.T) {
	for _, mode := range []string{"lease", "ensure_loaded"} {
		for _, broken := range []string{"missing", "malformed"} {
			t.Run(mode+"/"+broken, func(t *testing.T) {
				files := map[string]string{
					"OFD.xml":          `<OFD><DocBody><DocRoot>Doc/Document.xml</DocRoot></DocBody></OFD>`,
					"Doc/Document.xml": `<Document><CommonData><DocumentRes>Base.xml</DocumentRes></CommonData><Pages><Page ID="1" BaseLoc="Page.xml"/><Page ID="2" BaseLoc="Good.xml"/></Pages></Document>`,
					"Doc/Base.xml": `<Res><DrawParams><DrawParam ID="1" LineWidth="1"/></DrawParams>
<Fonts><Font ID="2" FontName="document"/></Fonts><ColorSpaces><ColorSpace ID="3" Type="RGB"/></ColorSpaces>
<MultiMedias><MultiMedia ID="4" Type="Image"><MediaFile>document.png</MediaFile></MultiMedia></MultiMedias>
<CompositeGraphicUnits><CompositeGraphicUnit ID="5" Width="5" Height="5"><Content/></CompositeGraphicUnit></CompositeGraphicUnits></Res>`,
					"Doc/First.xml": `<Res><DrawParams><DrawParam ID="1" LineWidth="9"/></DrawParams>
<Fonts><Font ID="2" FontName="page"/></Fonts><ColorSpaces><ColorSpace ID="3" Type="GRAY"/></ColorSpaces>
<MultiMedias><MultiMedia ID="4" Type="Image"><MediaFile>partial.png</MediaFile></MultiMedia></MultiMedias>
<CompositeGraphicUnits><CompositeGraphicUnit ID="5" Width="9" Height="9"><Content/></CompositeGraphicUnit></CompositeGraphicUnits></Res>`,
					"Doc/Page.xml": `<Page><PageRes>First.xml</PageRes><PageRes>Broken.xml</PageRes><Content><Layer ID="6"/></Content></Page>`,
					"Doc/Good.xml": `<Page><Content/></Page>`,
				}
				if broken == "malformed" {
					files["Doc/Broken.xml"] = `<Res><Fonts></Res>`
				}
				ofd, err := NewOFD(parserTestArchive(t, files), Options{PageCacheCapacity: 1})
				if err != nil {
					t.Fatal(err)
				}
				defer ofd.Close()
				doc := ofd.Documents[0]
				page := doc.Pages[0]
				var firstErr error
				for attempt := range 2 {
					var loadErr error
					if mode == "lease" {
						lease, err := page.AcquireLease()
						loadErr = err
						if lease != nil {
							lease.Release()
							t.Fatal("失败页面不应返回租约")
						}
					} else {
						loadErr = page.EnsureLoaded()
					}
					if loadErr == nil || (attempt > 0 && !errors.Is(loadErr, firstErr)) {
						t.Fatalf("页面加载应缓存原始错误：%v，首次 %v", loadErr, firstErr)
					}
					firstErr = loadErr
				}
				if broken == "missing" && !errors.Is(firstErr, os.ErrNotExist) {
					t.Fatalf("未保留资源不存在错误：%v", firstErr)
				}
				if !reflect.DeepEqual(page.pageContent, models.PageContent{}) || len(page.pageResPath) != 0 ||
					!reflect.DeepEqual(page.resources, pageResources{}) || page.pinCount.Load() != 0 || page.cacheSize.Load() != 0 {
					t.Fatal("失败页面仍持有正文、资源或租约")
				}
				if doc.GetFont(2) != doc.baseFontRes[2] || doc.GetMedia(4) != doc.baseRes[4] ||
					doc.GetColorSpace(3) != doc.baseColorSpaces[3] || doc.GetCompositeUnit(5) != doc.baseCompositeUnits[5] ||
					doc.GetDrawParam(1).LineWidth != 1 {
					t.Fatal("部分页面资源覆盖了文档资源")
				}
				if err := doc.Pages[1].WithPageContent(func(*models.PageContent) error { return nil }); err != nil {
					t.Fatalf("失败页面影响了其他页面加载：%v", err)
				}
			})
		}
	}
}

func TestPageResourceLocationsStayStableAcrossEvictions(t *testing.T) {
	input := buildPageResPackage(t, "First.xml", map[string]string{
		"Doc_0/Document.xml": `<Document xmlns="http://www.ofdspec.org/2016"><Pages>
  <Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/>
  <Page ID="2" BaseLoc="Pages/Page_1/Content.xml"/>
  <Page ID="3" BaseLoc="Pages/Page_2/Content.xml"/>
</Pages></Document>`,
		"Doc_0/Pages/Page_0/Content.xml": `<Page xmlns="http://www.ofdspec.org/2016">
  <PageRes>First.xml</PageRes><PageRes>Second.xml</PageRes><Content/>
</Page>`,
		"Doc_0/Pages/Page_1/Content.xml": `<Page xmlns="http://www.ofdspec.org/2016">
  <PageRes>../Page_0/Second.xml</PageRes><Content/>
</Page>`,
		"Doc_0/Pages/Page_2/Content.xml": `<Page xmlns="http://www.ofdspec.org/2016"><Content/></Page>`,
		"Doc_0/Pages/Page_0/First.xml":   `<Res xmlns="http://www.ofdspec.org/2016"/>`,
		"Doc_0/Pages/Page_0/Second.xml":  `<Res xmlns="http://www.ofdspec.org/2016"/>`,
	})
	ofd, err := NewOFD(input, Options{PageCacheCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	want := [][]spec.StLoc{
		{"Doc_0/Pages/Page_0/First.xml", "Doc_0/Pages/Page_0/Second.xml"},
		{"Doc_0/Pages/Page_0/Second.xml"},
		nil,
	}
	doc := ofd.Documents[0]
	for round := 0; round < 4; round++ {
		for index, page := range doc.Pages {
			if err := page.EnsureLoaded(); err != nil {
				t.Fatal(err)
			}
			for read := 0; read < 2; read++ {
				if got := page.PageResourceLocations(); !slices.Equal(got, want[index]) {
					t.Fatalf("第 %d 轮页面 %d 的资源路径 = %v，期望 %v", round+1, index, got, want[index])
				}
			}
		}
	}
}

// GB/T 33190—2016 §7.3 表 2 规定 ST_Loc 的 / 表示包根节点；
// §7.7 表 12 规定 PageRes 的类型为 ST_Loc。
func TestAbsolutePageResourceResolvesFromPackageRoot(t *testing.T) {
	for _, test := range []struct {
		name     string
		resource string
		want     spec.StLoc
	}{
		{name: "document_directory", resource: "/Doc_0/PageRes.xml", want: "/Doc_0/PageRes.xml"},
		{name: "shared_directory", resource: "/Shared/PageRes.xml", want: "/Shared/PageRes.xml"},
		{name: "normalized_path", resource: "/Shared/Res/../PageRes.xml", want: "/Shared/PageRes.xml"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entryPath := strings.TrimPrefix(test.want.String(), "/")
			entries := map[string]string{
				entryPath:                         `<Res xmlns="http://www.ofdspec.org/2016"><DrawParams><DrawParam ID="7" LineWidth="0.5"/></DrawParams></Res>`,
				"Doc_0/Pages/Page_0/" + entryPath: `<Res xmlns="http://www.ofdspec.org/2016"><DrawParams><DrawParam ID="9" LineWidth="9"/></DrawParams></Res>`,
			}
			doc := openPageResDocument(t, buildPageResPackage(t, test.resource, entries))
			if err := doc.Pages[0].EnsureLoaded(); err != nil {
				t.Fatal(err)
			}
			locations := doc.Pages[0].PageResourceLocations()
			if len(locations) != 1 || locations[0] != test.want {
				t.Fatalf("页面资源路径 = %v，期望 [%s]", locations, test.want)
			}
			if param := doc.GetDrawParam(7); param == nil || param.LineWidth != 0.5 {
				t.Fatalf("包根节点下的页面资源未加载: %+v", param)
			}
			if doc.GetDrawParam(9) != nil {
				t.Fatal("绝对路径错误加载了页面目录下的同名资源")
			}
		})
	}
}

func TestMissingAbsolutePageResourceDoesNotUsePageDirectory(t *testing.T) {
	entries := map[string]string{
		"Doc_0/Pages/Page_0/Shared/PageRes.xml": `<Res xmlns="http://www.ofdspec.org/2016"/>`,
	}
	doc := openPageResDocument(t, buildPageResPackage(t, "/Shared/PageRes.xml", entries))
	err := doc.Pages[0].EnsureLoaded()
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("缺失绝对路径资源时的错误 = %v，期望文件不存在", err)
	}
	if !strings.Contains(err.Error(), "Shared/PageRes.xml") || strings.Contains(err.Error(), "Pages/Page_0") {
		t.Fatalf("错误未指向包根节点下的资源: %v", err)
	}
}

func TestSharedPageMediaPathsStayStableAfterReload(t *testing.T) {
	input := buildPageResPackage(t, "PageRes.xml", map[string]string{
		"Doc_0/Document.xml": `<Document xmlns="http://www.ofdspec.org/2016"><Pages>
  <Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/>
  <Page ID="2" BaseLoc="Pages/Page_1/Content.xml"/>
</Pages></Document>`,
		"Doc_0/Pages/Page_1/Content.xml": `<Page xmlns="http://www.ofdspec.org/2016">
  <PageRes>../Page_0/PageRes.xml</PageRes><Content/>
</Page>`,
		"Doc_0/Pages/Page_0/PageRes.xml": `<Res xmlns="http://www.ofdspec.org/2016" BaseLoc="Res"><MultiMedias>
  <MultiMedia ID="7" Type="Image"><MediaFile>image.png</MediaFile></MultiMedia>
  <MultiMedia ID="8" Type="Audio"><MediaFile>audio.mp3</MediaFile></MultiMedia>
  <MultiMedia ID="9" Type="Video"><MediaFile>/Doc_0/video.mp4</MediaFile></MultiMedia>
</MultiMedias></Res>`,
		"Doc_0/Pages/Page_0/Res/image.png": "image",
		"Doc_0/Pages/Page_0/Res/audio.mp3": "audio",
		"Doc_0/video.mp4":                  "video",
	})
	ofd, err := NewOFD(input, Options{PageCacheCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := ofd.Documents[0]
	wantPaths := map[spec.StID]spec.StLoc{
		7: "Doc_0/Pages/Page_0/Res/image.png",
		8: "Doc_0/Pages/Page_0/Res/audio.mp3",
		9: "/Doc_0/video.mp4",
	}
	previous := make(map[spec.StID]*spec.MultiMedia)
	for _, pageIndex := range []int{0, 1, 0} {
		if err := doc.Pages[pageIndex].EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
		for id, want := range wantPaths {
			if media := previous[id]; media != nil && media.MediaFile != want {
				t.Errorf("加载第 %d 页后，先前媒体 %d 的路径被修改为 %q", pageIndex, id, media.MediaFile)
			}
			media := doc.GetMedia(id)
			if media == nil {
				t.Fatalf("加载第 %d 页后媒体 %d 丢失", pageIndex, id)
			}
			if media.MediaFile != want {
				t.Errorf("加载第 %d 页后媒体 %d 的路径 = %q，期望 %q", pageIndex, id, media.MediaFile, want)
			}
			if _, err := doc.FileCache.Read(media.MediaFile.String()); err != nil {
				t.Errorf("加载第 %d 页后媒体 %d 不可读取: %v", pageIndex, id, err)
			}
			previous[id] = media
		}
	}
}

// GB/T 33190—2016 §7 表18：公共资源文件的 BaseLoc 指定其数据文件的默认存储路径。
func TestPublicMediaPathUsesResourceBaseLoc(t *testing.T) {
	input := buildPageResPackage(t, "", map[string]string{
		"Doc_0/Document.xml":  `<Document xmlns="http://www.ofdspec.org/2016"><CommonData><PublicRes>PublicRes.xml</PublicRes></CommonData><Pages><Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/></Pages></Document>`,
		"Doc_0/PublicRes.xml": `<Res xmlns="http://www.ofdspec.org/2016" BaseLoc="Res"><MultiMedias><MultiMedia ID="7" Type="Image"><MediaFile>image.png</MediaFile></MultiMedia></MultiMedias></Res>`,
		"Doc_0/Res/image.png": "image",
	})
	doc := openPageResDocument(t, input)
	media := doc.GetMedia(7)
	if media == nil {
		t.Fatal("公共资源媒体未登记")
	}
	if want := spec.StLoc("Doc_0/Res/image.png"); media.MediaFile != want {
		t.Fatalf("公共资源媒体路径 = %q，期望 %q", media.MediaFile, want)
	}
	if _, err := doc.FileCache.Read(media.MediaFile.String()); err != nil {
		t.Fatalf("公共资源媒体不可读取: %v", err)
	}
}

func TestPagesWithoutPageResourcesKeepDocumentResourcesAcrossEvictions(t *testing.T) {
	input := buildPageResPackage(t, "", map[string]string{
		"Doc_0/Document.xml": `<Document><CommonData><DocumentRes>Res.xml</DocumentRes></CommonData><Pages>
  <Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/>
  <Page ID="2" BaseLoc="Pages/Page_1/Content.xml"/>
</Pages></Document>`,
		"Doc_0/Res.xml":                  `<Res><DrawParams><DrawParam ID="7" LineWidth="0.5"/></DrawParams></Res>`,
		"Doc_0/Pages/Page_0/Content.xml": `<Page><Content/></Page>`,
		"Doc_0/Pages/Page_1/Content.xml": `<Page><Content/></Page>`,
	})
	ofd, err := NewOFD(input, Options{PageCacheCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := ofd.Documents[0]
	for _, index := range []int{0, 1, 0} {
		if err := doc.Pages[index].EnsureLoaded(); err != nil {
			t.Fatal(err)
		}
		if got := doc.GetDrawParam(7); got == nil || got.LineWidth != 0.5 {
			t.Fatalf("加载页面 %d 后文档资源丢失：%+v", index, got)
		}
	}
}

func TestPageCacheRestoresShadowedDocumentResources(t *testing.T) {
	input := buildPageResPackage(t, "PageRes.xml", map[string]string{
		"Doc_0/Document.xml": `<Document><CommonData><DocumentRes>Res.xml</DocumentRes></CommonData><Pages>
  <Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/><Page ID="2" BaseLoc="Pages/Page_1/Content.xml"/>
</Pages></Document>`,
		"Doc_0/Res.xml": `<Res><DrawParams><DrawParam ID="1" LineWidth="1"/></DrawParams>
  <Fonts><Font ID="2" FontName="document"/></Fonts>
  <ColorSpaces><ColorSpace ID="3" Type="RGB"/></ColorSpaces>
  <MultiMedias><MultiMedia ID="4" Type="Image"><MediaFile>document.bin</MediaFile></MultiMedia></MultiMedias>
  <CompositeGraphicUnits><CompositeGraphicUnit ID="5" Width="5" Height="5"><Content/></CompositeGraphicUnit></CompositeGraphicUnits>
</Res>`,
		"Doc_0/Pages/Page_0/PageRes.xml": `<Res><DrawParams><DrawParam ID="1" LineWidth="9"/></DrawParams>
  <Fonts><Font ID="2" FontName="page"/></Fonts>
  <ColorSpaces><ColorSpace ID="3" Type="GRAY"/></ColorSpaces>
  <MultiMedias><MultiMedia ID="4" Type="Image"><MediaFile>page.bin</MediaFile></MultiMedia></MultiMedias>
  <CompositeGraphicUnits><CompositeGraphicUnit ID="5" Width="9" Height="9"><Content/></CompositeGraphicUnit></CompositeGraphicUnits>
</Res>`,
		"Doc_0/Pages/Page_1/Content.xml": `<Page><Content/></Page>`,
	})
	ofd, err := NewOFD(input, Options{PageCacheCapacity: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := ofd.Documents[0]
	if err := doc.Pages[0].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if got := doc.GetFont(2); got == nil || got.FontName != "page" {
		t.Fatalf("页面资源未覆盖文档字体: %+v", got)
	}
	if err := doc.Pages[1].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if got := doc.GetDrawParam(1); got == nil || got.LineWidth != 1 {
		t.Errorf("文档绘制参数未恢复: %+v", got)
	}
	if got := doc.GetFont(2); got == nil || got.FontName != "document" {
		t.Errorf("文档字体未恢复: %+v", got)
	}
	if got := doc.GetColorSpace(3); got == nil || got.Type != "RGB" {
		t.Errorf("文档颜色空间未恢复: %+v", got)
	}
	if got := doc.GetMedia(4); got == nil || got.MediaFile != "Doc_0/document.bin" {
		t.Errorf("文档媒体未恢复: %+v", got)
	}
	if got := doc.GetCompositeUnit(5); got == nil || got.Width != 5 {
		t.Errorf("文档复合图元未恢复: %+v", got)
	}
}
