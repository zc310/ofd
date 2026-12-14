package parser

import (
	"slices"
	"sync"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

func (p *Document) clearCaches() {
	p.pageCacheMu.Lock()
	p.closing = true
	cond := p.pageLeaseConditionLocked()
	for p.hasPageLeases() {
		cond.Wait()
	}
	for _, page := range p.Pages {
		if page == nil {
			continue
		}
		page.metadataMu.Lock()
		page.metadataLoaded = false
		page.metadataBox = spec.StBox{}
		page.metadataErr = nil
		page.metadataMu.Unlock()
		page.mu.Lock()
		page.pageContent = models.PageContent{}
		page.pageResPath = nil
		page.cacheSize.Store(0)
		page.resources = pageResources{}
		page.loaded = false
		page.loadErr = nil
		page.mu.Unlock()
	}
	p.pageCache = nil
	p.resourcePages = nil
	p.pageCacheMu.Unlock()

	p.resourceCacheMu.Lock()
	p.resourceCache = nil
	p.resourceErrors = nil
	p.resourceCacheMu.Unlock()

	p.templateMu.Lock()
	p.templateCache = nil
	p.templates = nil
	p.templateResources = nil
	p.templateErrors = nil
	p.templateLocations = nil
	p.templateAreas = nil
	p.templateMu.Unlock()

	p.resourcesMu.Lock()
	p.drawParams = nil
	p.res = nil
	p.fontRes = nil
	p.baseRes = nil
	p.baseFontRes = nil
	p.baseDrawParams = nil
	p.baseColorSpaces = nil
	p.baseCompositeUnits = nil
	p.colorSpaces = nil
	p.compositeUnits = nil
	p.publicRes = nil
	p.documentRes = nil
	p.resourcesMu.Unlock()

	p.annotationMu.Lock()
	p.annotations = nil
	p.annotationLocations = nil
	p.annotationLoaded = nil
	p.annotationErrors = nil
	p.annotationMu.Unlock()

	p.attachmentsMu.Lock()
	p.attachments = nil
	p.attachmentsPath = ""
	p.attachmentsLoaded = false
	p.attachmentsErr = nil
	p.attachmentsMu.Unlock()

	p.metadataMu.Lock()
	p.customTags = nil
	p.customTagsPath = ""
	p.customTagsLoaded = false
	p.customTagsErr = nil
	p.extensions = nil
	p.extensionsPath = ""
	p.extensionsLoaded = false
	p.extensionsErr = nil
	p.versions = nil
	p.versionLocations = nil
	p.versionLoaded = nil
	p.versionErrors = nil
	p.metadataMu.Unlock()

	p.signatureMu.Lock()
	p.signs = nil
	p.signedValues = nil
	p.signedValueErrors = nil
	p.digestResults = nil
	p.verificationResults = nil
	p.verificationErrors = nil
	p.seals = nil
	p.signatureMu.Unlock()
}

func (p *Document) pageLeaseConditionLocked() *sync.Cond {
	if p.pageLeaseCond == nil {
		p.pageLeaseCond = sync.NewCond(&p.pageCacheMu)
	}
	return p.pageLeaseCond
}

func (p *Document) hasPageLeases() bool {
	for _, page := range p.Pages {
		if page != nil && page.pinCount.Load() > 0 {
			return true
		}
	}
	return false
}

func (p *Document) acquirePage(page *Page) error {
	p.pageCacheMu.Lock()
	defer p.pageCacheMu.Unlock()
	if p.closing {
		return categorized(ErrDocumentClosed, "文档已关闭")
	}
	page.mu.Lock()
	if page.loaded {
		if page.loadErr != nil {
			page.mu.Unlock()
			return page.loadErr
		}
		page.pinCount.Add(1)
		page.mu.Unlock()
		if p.pageCache != nil {
			_, _ = p.pageCache.Get(page)
		}
		return page.loadErr
	}
	page.pinCount.Add(1)
	if page.load != nil {
		page.loadErr = page.load(page)
	}
	page.loaded = true
	if page.loadErr != nil {
		page.pinCount.Add(-1)
		page.mu.Unlock()
		return page.loadErr
	}
	page.pageContent.EnsurePhysicalBox()
	page.mu.Unlock()
	p.addPageToCacheLocked(page)
	return nil
}

func (p *Document) addPageToCacheLocked(page *Page) {
	// 只记录成功加载且持有页资源的页面；淘汰查找不再扫描文档的全部页面。
	page.mu.Lock()
	resources := page.resources
	page.mu.Unlock()
	if !resources.empty() {
		index, _ := slices.BinarySearchFunc(p.resourcePages, page.ordinal, func(owner pageResourceOwner, ordinal int) int {
			return owner.page.ordinal - ordinal
		})
		p.resourcePages = slices.Insert(p.resourcePages, index, pageResourceOwner{page: page, resources: resources})
	}
	maxWeight := p.pageCacheBytes
	if maxWeight <= 0 {
		maxWeight = 64 << 20
	}
	capacity := p.pageCacheSize
	if capacity <= 0 {
		capacity = defaultPageCacheSize
	}
	if p.pageCache == nil {
		p.pageCache = cache.NewWeightedLRU[*Page, int64](capacity, maxWeight, func(victim *Page, _ int64) {
			p.forgetPageResources(victim)
			victim.mu.Lock()
			victim.pageContent = models.PageContent{}
			victim.loaded = false
			victim.loadErr = nil
			victim.mu.Unlock()
		}, func(victim *Page, _ int64) bool {
			return victim.pinCount.Load() == 0
		})
	}
	size := pageSize(page)
	p.pageCache.AddWeighted(page, size, size)
}

func (p *Document) ensurePageLoaded(page *Page) error {
	p.pageCacheMu.Lock()
	defer p.pageCacheMu.Unlock()
	if p.closing {
		return categorized(ErrDocumentClosed, "文档已关闭")
	}
	page.mu.Lock()
	if page.loaded {
		err := page.loadErr
		page.mu.Unlock()
		if p.pageCache != nil {
			_, _ = p.pageCache.Get(page)
		}
		return err
	}
	if page.load != nil {
		page.loadErr = page.load(page)
	}
	page.loaded = true
	err := page.loadErr
	if err == nil {
		page.pageContent.EnsurePhysicalBox()
	}
	page.mu.Unlock()
	if err != nil {
		return err
	}
	p.addPageToCacheLocked(page)
	return nil
}
