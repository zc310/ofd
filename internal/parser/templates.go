package parser

import (
	"fmt"
	"log/slog"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

func (p *Document) parseTemplates() error {
	p.templates = make(map[spec.StID]*models.PageContent)
	p.templateErrors = make(map[spec.StID]error)
	p.templateAreas = make(map[spec.StID]*spec.PageArea)
	p.templateLocations = make(map[spec.StID]spec.StLoc, len(p.CommonData.TemplatePages))
	for _, page := range p.CommonData.TemplatePages {
		p.templateLocations[page.ID] = page.BaseLoc.Resolve(p.BaseLoc)
	}
	return nil
}

// inheritedPageArea 按 §7.7 表12选择页面区域，返回副本以免规范化污染共享声明。
// 多模板按引用顺序取首个显式 Area；模板自身的 Template 引用按表12无效，不递归。
func (p *Document) inheritedPageArea(area *spec.PageArea, refs []spec.Template) (*spec.PageArea, error) {
	if area != nil {
		result := *area
		return &result, nil
	}
	for _, ref := range refs {
		value, err := p.templateArea(spec.StID(ref.TemplateID))
		if err != nil {
			return nil, fmt.Errorf("读取模板 %d 页面区域失败: %w", ref.TemplateID, err)
		}
		if value != nil {
			result := *value
			if value.ApplicationBox != nil {
				result.ApplicationBox = new(*value.ApplicationBox)
			}
			if value.ContentBox != nil {
				result.ContentBox = new(*value.ContentBox)
			}
			if value.BleedBox != nil {
				result.BleedBox = new(*value.BleedBox)
			}
			return &result, nil
		}
	}
	result := p.CommonData.PageArea
	return &result, nil
}

// 每个已声明模板只读一次区域，nil 表示模板未声明 Area。
func (p *Document) templateArea(id spec.StID) (*spec.PageArea, error) {
	p.templateMu.Lock()
	defer p.templateMu.Unlock()
	location, declared := p.templateLocations[id]
	if area, cached := p.templateAreas[id]; cached || !declared {
		return area, nil
	}
	area, _, err := readPageAreaMetadata(p.FileCache, location)
	if err == nil {
		p.templateAreas[id] = area
	}
	return area, err
}

// LoadTemplate 按需读取并缓存指定模板页。
func (p *Document) LoadTemplate(id spec.StID) (*models.PageContent, error) {
	p.templateMu.Lock()
	defer p.templateMu.Unlock()
	return p.loadTemplateLocked(id)
}

//nolint:nilnil // 未声明模板时返回 nil,nil，与可选部件的按需读取约定一致。
func (p *Document) loadTemplateLocked(id spec.StID) (*models.PageContent, error) {
	if content, ok := p.templates[id]; ok && content != nil {
		if p.templateCache != nil {
			_, _ = p.templateCache.Get(id)
		}
		return content, nil
	}
	if err, ok := p.templateErrors[id]; ok {
		return nil, err
	}
	location, ok := p.templateLocations[id]
	if !ok {
		return nil, nil
	}
	var entrySize uint64
	if entry, ok := p.FileCache.Lookup(location.String()); ok {
		entrySize = entry.UncompressedSize
	}
	content, err := readPageContentXML(p.FileCache, location.String(), xmlReadLimit(entrySize))
	if err != nil {
		p.templateErrors[id] = err
		slog.Warn("读取模板页失败", "template_id", id, "file", location.String(), "error", err)
		return nil, err
	}
	scope, resourceBytes, err := p.loadTemplateResources(content, location)
	if err != nil {
		p.templateErrors[id] = err
		return nil, err
	}
	if p.templateCache == nil {
		p.templateCache = cache.NewWeightedLRU[spec.StID, *models.PageContent](32, 32<<20, func(id spec.StID, _ *models.PageContent) {
			delete(p.templates, id)
			delete(p.templateResources, id)
		})
	}
	p.templates[id] = content
	if scope != nil {
		if p.templateResources == nil {
			p.templateResources = make(map[spec.StID]*Document)
		}
		p.templateResources[id] = scope
	}
	// 与普通页面一致，优先用 ZIP 解压大小记账，避免为估算权重序列化整页 JSON。
	weight := int64(min(entrySize, 1<<63-1))
	if weight == 0 {
		weight = pageContentSize(content)
	}
	weight += min(resourceBytes, (1<<63-1)-weight)
	p.templateCache.AddWeighted(id, content, weight)
	return content, nil
}

// GetTemplate 返回指定模板页，读取失败时返回 nil。
func (p *Document) GetTemplate(id spec.StID) *models.PageContent {
	content, _ := p.LoadTemplate(id)
	return content
}
