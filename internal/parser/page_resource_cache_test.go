package parser

import (
	"testing"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

func TestPageArchiveSizeIncludesUniqueResourceXML(t *testing.T) {
	entries := map[string]string{
		"Doc_0/Pages/Page_0/Content.xml": "page-content",
		"Doc_0/Pages/Page_0/Res.xml":     "resource",
	}
	fileCache, err := container.OpenBytes(parserTestArchive(t, entries))
	if err != nil {
		t.Fatal(err)
	}
	defer fileCache.Close()
	pagePath := spec.StLoc("Doc_0/Pages/Page_0/Content.xml")
	resourceSize := int64(len("resource"))
	want := int64(len("page-content")) + resourceSize
	resourcePath := spec.StLoc("Doc_0/Pages/Page_0/Res.xml")
	if got := pageArchiveSize(fileCache, pagePath, []spec.StLoc{resourcePath, resourcePath}); got != want {
		t.Fatalf("页面归档权重 = %d, want %d", got, want)
	}
}

func TestPageCacheEvictsPageResources(t *testing.T) {
	doc := &Document{pageCacheSize: 1, pageCacheBytes: 1 << 20}
	media := &spec.MultiMedia{}
	page := &Page{
		document: doc,
		load: func(page *Page) error {
			page.pageContent = models.PageContent{Content: &spec.Content{}}
			page.resources.media = map[spec.StID]*spec.MultiMedia{1: media}
			doc.res = map[spec.StID]*spec.MultiMedia{1: media}
			return nil
		},
	}
	other := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	doc.Pages = []*Page{page, other}
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := other.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.res[1]; ok {
		t.Fatal("页面淘汰后资源仍在文档资源表中")
	}
}

func TestPageCacheKeepsSharedPageResources(t *testing.T) {
	doc := &Document{pageCacheSize: 1, pageCacheBytes: 1 << 20}
	media := &spec.MultiMedia{}
	load := func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		page.resources.media = map[spec.StID]*spec.MultiMedia{1: media}
		doc.res[1] = media
		return nil
	}
	doc.res = make(map[spec.StID]*spec.MultiMedia)
	page := &Page{document: doc, load: load}
	other := &Page{document: doc, load: load}
	doc.Pages = []*Page{page, other}
	if err := page.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := other.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.res[1]; !ok {
		t.Fatal("共享资源被页面淘汰错误删除")
	}
}

func TestPageCacheRestoresResourcesWithDuplicateIDs(t *testing.T) {
	doc := &Document{pageCacheSize: 2, pageCacheBytes: 1 << 20}
	doc.fontRes = make(map[spec.StID]*spec.Font)
	doc.compositeUnits = make(map[spec.StID]*spec.CompositeGraphicUnit)
	doc.drawParams = make(map[spec.StID]*spec.DrawParam)
	doc.res = make(map[spec.StID]*spec.MultiMedia)
	doc.colorSpaces = make(map[spec.StID]*spec.ColorSpace)
	fontOne := &spec.Font{ID: 7, FontName: "first"}
	fontTwo := &spec.Font{ID: 7, FontName: "second"}
	unitOne := &spec.CompositeGraphicUnit{ID: 8}
	unitTwo := &spec.CompositeGraphicUnit{ID: 8}
	paramOne := &spec.DrawParam{ID: 9}
	paramTwo := &spec.DrawParam{ID: 9}
	mediaOne := &spec.MultiMedia{ID: 10, MediaFile: "first.png"}
	mediaTwo := &spec.MultiMedia{ID: 10, MediaFile: "second.png"}
	spaceOne := &spec.ColorSpace{ID: 11, Type: "RGB"}
	spaceTwo := &spec.ColorSpace{ID: 11, Type: "GRAY"}
	makePage := func(font *spec.Font, unit *spec.CompositeGraphicUnit, param *spec.DrawParam, media *spec.MultiMedia, space *spec.ColorSpace) *Page {
		return &Page{document: doc, load: func(page *Page) error {
			page.pageContent = models.PageContent{Content: &spec.Content{}}
			page.resources = pageResources{
				fonts:       map[spec.StID]*spec.Font{font.ID: font},
				composites:  map[spec.StID]*spec.CompositeGraphicUnit{unit.ID: unit},
				drawParams:  map[spec.StID]*spec.DrawParam{param.ID: param},
				media:       map[spec.StID]*spec.MultiMedia{media.ID: media},
				colorSpaces: map[spec.StID]*spec.ColorSpace{space.ID: space},
			}
			doc.fontRes[font.ID] = font
			doc.compositeUnits[unit.ID] = unit
			doc.drawParams[param.ID] = param
			doc.res[media.ID] = media
			doc.colorSpaces[space.ID] = space
			return nil
		}}
	}
	first := makePage(fontOne, unitOne, paramOne, mediaOne, spaceOne)
	second := makePage(fontTwo, unitTwo, paramTwo, mediaTwo, spaceTwo)
	third := &Page{document: doc, load: func(page *Page) error {
		page.pageContent = models.PageContent{Content: &spec.Content{}}
		return nil
	}}
	// 尚未加载的页面必须被跳过，不能把它缺少的资源当作有效替代项。
	doc.Pages = []*Page{{document: doc}, first, second, third}
	if err := first.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := second.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := first.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if err := third.EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if doc.GetFont(7) != fontOne || doc.GetCompositeUnit(8) != unitOne || doc.drawParams[9] != paramOne {
		t.Fatal("淘汰重复 ID 资源后未恢复存活页面的资源")
	}
	if doc.GetMedia(10) != mediaOne || doc.GetColorSpace(11) != spaceOne {
		t.Fatal("淘汰重复 ID 资源后未恢复存活页面的图片和颜色空间")
	}
}
