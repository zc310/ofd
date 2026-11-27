package parser

import (
	"slices"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

type pageResources struct {
	media       map[spec.StID]*spec.MultiMedia
	drawParams  map[spec.StID]*spec.DrawParam
	fonts       map[spec.StID]*spec.Font
	colorSpaces map[spec.StID]*spec.ColorSpace
	composites  map[spec.StID]*spec.CompositeGraphicUnit
}

func (r pageResources) empty() bool {
	return len(r.media) == 0 && len(r.drawParams) == 0 && len(r.fonts) == 0 &&
		len(r.colorSpaces) == 0 && len(r.composites) == 0
}

type pageResourceOwner struct {
	page      *Page
	resources pageResources
}

func (p *Document) loadPageResourceFilePath(filePath spec.StLoc) (*spec.Res, error) {
	p.resourceCacheMu.Lock()
	defer p.resourceCacheMu.Unlock()
	if p.resourceCache == nil {
		p.resourceCache = cache.NewWeightedLRU[string, *spec.Res](64, 32<<20, nil)
	}
	if p.resourceErrors == nil {
		p.resourceErrors = cache.NewLRU[string, error](64, nil)
	}
	if cached, ok := p.resourceCache.Get(filePath.String()); ok {
		return cached, nil
	}
	if cachedErr, ok := p.resourceErrors.Get(filePath.String()); ok {
		return nil, cachedErr
	}
	data, err := p.FileCache.Read(filePath.String())
	if err != nil {
		p.resourceErrors.Add(filePath.String(), err)
		return nil, err
	}
	resource, err := models.ParseResXML(data)
	if err != nil {
		p.resourceErrors.Add(filePath.String(), err)
		return nil, err
	}
	weight := resourceSize(resource)
	if entry, ok := p.FileCache.Lookup(filePath.String()); ok && entry.UncompressedSize > 0 {
		weight = int64(entry.UncompressedSize)
	}
	p.resourceCache.AddWeighted(filePath.String(), resource, weight)
	return resource, nil
}

// pageArchiveSize 汇总页面内容文件与已解析的页面资源文件在包内占用的字节数。
// pageResources 必须是包内路径，由 resolvePageResourcePath 解析后传入。
func pageArchiveSize(fileCache *container.Package, pagePath spec.StLoc, pageResources []spec.StLoc) int64 {
	if fileCache == nil {
		return 0
	}
	paths := make(map[string]struct{}, len(pageResources)+1)
	paths[pagePath.String()] = struct{}{}
	for _, resource := range pageResources {
		paths[resource.String()] = struct{}{}
	}
	const maxInt64Uint = ^uint64(0) >> 1
	var size uint64
	for filePath := range paths {
		entry, ok := fileCache.Lookup(filePath)
		if !ok || entry.UncompressedSize == 0 {
			continue
		}
		if size > maxInt64Uint-entry.UncompressedSize {
			return int64(maxInt64Uint)
		}
		size += entry.UncompressedSize
	}
	return int64(size)
}

// resolvePageResourcePath 先按页面内容文件所在目录解析 PageRes，这是规范约定的
// 基准；该路径不存在时再回退到文档体目录，因为部分生产者把 PageRes 写成相对
// 文档体（Doc_N）的路径。两种写法都指向同一个文件时以页面目录为准。两者都不
// 存在时返回页面目录下的路径，让错误信息继续反映规范基准。
// 只在渲染与转换链路上回退，校验器与分析器仍按规范基准报错。
// 绝对路径按 GB/T 33190—2016 §7.3 表 2 的 ST_Loc 约定从包根节点解析。
func (p *Document) resolvePageResourcePath(pageDir spec.StLoc, resource spec.StLoc) spec.StLoc {
	resolved := resource.Resolve(pageDir)
	if resource.IsAbsolute() || p.FileCache == nil {
		return resolved
	}
	if p.FileCache.Has(resolved.String()) {
		return resolved
	}
	fallback := p.BaseLoc.Join(resource.String())
	if fallback != resolved && p.FileCache.Has(fallback.String()) {
		return fallback
	}
	return resolved
}

func (p *Document) forgetPageResources(page *Page) {
	if page == nil {
		return
	}
	page.mu.Lock()
	resources := page.resources
	page.resources = pageResources{}
	page.mu.Unlock()
	for index, owner := range p.resourcePages {
		if owner.page == page {
			p.resourcePages = slices.Delete(p.resourcePages, index, index+1)
			break
		}
	}
	p.forgetResourceOwnership(resources)
}

//nolint:forcetypeassert // pageResourceReplacement 按固定资源种类返回对应指针，不接受外部类型。
func (p *Document) forgetResourceOwnership(resources pageResources) {
	if resources.empty() {
		return
	}
	p.resourcesMu.Lock()
	defer p.resourcesMu.Unlock()
	for id, value := range resources.media {
		if p.res[id] == value {
			if replacement, ok := pageResourceReplacement(p.resourcePages, "media", id); ok {
				p.res[id] = replacement.(*spec.MultiMedia)
			} else if replacement := p.baseRes[id]; replacement != nil {
				p.res[id] = replacement
			} else {
				delete(p.res, id)
			}
		}
	}
	for id, value := range resources.drawParams {
		if p.drawParams[id] == value {
			if replacement, ok := pageResourceReplacement(p.resourcePages, "drawParams", id); ok {
				p.drawParams[id] = replacement.(*spec.DrawParam)
			} else if replacement := p.baseDrawParams[id]; replacement != nil {
				p.drawParams[id] = replacement
			} else {
				delete(p.drawParams, id)
			}
		}
	}
	for id, value := range resources.fonts {
		if p.fontRes[id] == value {
			if replacement, ok := pageResourceReplacement(p.resourcePages, "fonts", id); ok {
				p.fontRes[id] = replacement.(*spec.Font)
			} else if replacement := p.baseFontRes[id]; replacement != nil {
				p.fontRes[id] = replacement
			} else {
				delete(p.fontRes, id)
			}
		}
	}
	for id, value := range resources.colorSpaces {
		if p.colorSpaces[id] == value {
			if replacement, ok := pageResourceReplacement(p.resourcePages, "colorSpaces", id); ok {
				p.colorSpaces[id] = replacement.(*spec.ColorSpace)
			} else if replacement := p.baseColorSpaces[id]; replacement != nil {
				p.colorSpaces[id] = replacement
			} else {
				delete(p.colorSpaces, id)
			}
		}
	}
	for id, value := range resources.composites {
		if p.compositeUnits[id] == value {
			if replacement, ok := pageResourceReplacement(p.resourcePages, "composites", id); ok {
				p.compositeUnits[id] = replacement.(*spec.CompositeGraphicUnit)
			} else if replacement := p.baseCompositeUnits[id]; replacement != nil {
				p.compositeUnits[id] = replacement
			} else {
				delete(p.compositeUnits, id)
			}
		}
	}
}

func pageResourceReplacement(owners []pageResourceOwner, kind string, id spec.StID) (any, bool) {
	for _, owner := range owners {
		resource := owner.resources
		// 在转换成接口之前判空，避免接口中的空指针被误认为有效资源。
		switch kind {
		case "media":
			if candidate := resource.media[id]; candidate != nil {
				return candidate, true
			}
		case "drawParams":
			if candidate := resource.drawParams[id]; candidate != nil {
				return candidate, true
			}
		case "fonts":
			if candidate := resource.fonts[id]; candidate != nil {
				return candidate, true
			}
		case "colorSpaces":
			if candidate := resource.colorSpaces[id]; candidate != nil {
				return candidate, true
			}
		case "composites":
			if candidate := resource.composites[id]; candidate != nil {
				return candidate, true
			}
		}
	}
	return nil, false
}
