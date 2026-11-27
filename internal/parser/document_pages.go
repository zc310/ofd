package parser

import (
	"fmt"
	"path"
	"strings"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

const maxPageXMLBytes = 64 << 20

// PageCount 返回文档页面数量。
func (p *Document) PageCount() int {
	return len(p.Pages)
}

// GetPage 返回指定索引的页面。
func (p *Document) GetPage(index int) (*Page, error) {
	if p == nil || index < 0 || index >= len(p.Pages) {
		return nil, categorized(ErrPageIndexOutOfRange, fmt.Sprintf("页面索引超出范围: %d", index))
	}
	return p.Pages[index], nil
}

// PageList 返回页面指针的快照。
func (p *Document) PageList() []*Page {
	if p == nil {
		return nil
	}
	pages := make([]*Page, len(p.Pages))
	copy(pages, p.Pages)
	return pages
}

// ForEachPage 按文档顺序遍历页面。
// 回调返回 false 时停止遍历。
func (p *Document) ForEachPage(fn func(index int, page *Page) bool) {
	if p == nil || fn == nil {
		return
	}
	for index, page := range p.Pages {
		if !fn(index, page) {
			return
		}
	}
}

// parsePages 只建立页面索引与按需读取入口，不加载正文和资源。
func (p *Document) parsePages() {
	p.Pages = make([]*Page, 0, len(p.Document.Pages.Pages))
	for ordinal, page := range p.Document.Pages.Pages {
		pageDef := page
		pagePath := resolvePagePath(p.BaseLoc, pageDef.BaseLoc)
		p.Pages = append(p.Pages, &Page{
			ID:      pageDef.ID,
			ordinal: ordinal,
			metadata: func() (spec.StBox, error) {
				return readPagePhysicalBox(p.FileCache, pagePath)
			},
			effectiveMetadata: func() (spec.StBox, error) {
				area, refs, err := readPageAreaMetadata(p.FileCache, pagePath)
				if err != nil {
					return spec.StBox{}, err
				}
				area, err = p.inheritedPageArea(area, refs)
				if err != nil {
					return spec.StBox{}, err
				}
				models.EnsurePhysicalBox(area)
				return area.PhysicalBox, nil
			},
			document: p,
			load: func(target *Page) error {
				return p.loadPage(target, pagePath)
			},
		})
	}
}

// loadPage 在全部资源可读取后发布页面正文和资源索引，由页面缓存持锁调用。
func (p *Document) loadPage(target *Page, pagePath spec.StLoc) error {
	target.cacheSize.Store(0)
	content, err := readPageContentXML(p.FileCache, pagePath.String(), maxPageXMLBytes)
	if err != nil {
		return err
	}
	content.Area, err = p.inheritedPageArea(content.Area, content.Template)
	if err != nil {
		return err
	}
	// 先完成所有资源的读取，失败时不发布页面正文或覆盖文档索引。
	paths := make([]spec.StLoc, 0, len(content.PageRes))
	resources := make([]*spec.Res, 0, len(content.PageRes))
	for _, resource := range content.PageRes {
		resourcePath := p.resolvePageResourcePath(pagePath.Dir(), resource)
		value, resourceErr := p.loadPageResourceFilePath(resourcePath)
		if resourceErr != nil {
			return resourceErr
		}
		paths = append(paths, resourcePath)
		resources = append(resources, value)
	}
	// 只使用文档资源的页面无需创建页面级资源索引。
	if len(resources) > 0 {
		target.resources = pageResources{
			media:       make(map[spec.StID]*spec.MultiMedia),
			drawParams:  make(map[spec.StID]*spec.DrawParam),
			fonts:       make(map[spec.StID]*spec.Font),
			colorSpaces: make(map[spec.StID]*spec.ColorSpace),
			composites:  make(map[spec.StID]*spec.CompositeGraphicUnit),
		}
		p.resourcesMu.Lock()
		for index, resource := range resources {
			p.collectResource(resource, paths[index], true, &target.resources)
		}
		p.resourcesMu.Unlock()
	}
	// 重载时重建路径列表，避免把上次加载的资源再次追加进来。
	target.pageContent = *content
	target.pageResPath = paths
	if size := pageArchiveSize(p.FileCache, pagePath, target.pageResPath); size > 0 {
		target.cacheSize.Store(size)
	}
	return nil
}

// resolvePagePath 与 StLoc.Resolve 保持相同的规范化语义，但相对路径只需
// 一次 path.Join。页面目录在打开时逐页解析，该路径避免每页重复创建 Join 参数切片。
func resolvePagePath(base, location spec.StLoc) spec.StLoc {
	value := location.String()
	if strings.HasPrefix(value, "/") {
		return spec.StLoc(path.Clean(value))
	}
	return spec.StLoc(strings.TrimPrefix(path.Join(base.String(), value), "./"))
}
