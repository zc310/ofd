package parser

import (
	"fmt"
	"path"
	"sync"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

// Document 保存文档声明、按需加载状态及各作用域的资源索引。
// 解析入口在本文件，页面、资源、模板、附属数据和签名处理按职责分文件实现。
type Document struct {
	spec.Document

	// DocInfo 来自同一文档体，供页面导出保留文档级元数据。
	DocInfo         spec.DocInfo
	BaseLoc         spec.StLoc
	FileCache       *container.Package
	Pages           []*Page
	pageCacheMu     sync.Mutex
	pageLeaseCond   *sync.Cond
	pageCache       *cache.LRU[*Page, int64]
	resourcePages   []pageResourceOwner // 由 pageCacheMu 保护，按文档顺序保存存活页面的资源。
	pageCacheSize   int
	pageCacheBytes  int64
	closing         bool
	resourceCacheMu sync.Mutex
	resourceCache   *cache.LRU[string, *spec.Res]
	resourceErrors  *cache.LRU[string, error]

	templateMu          sync.Mutex
	templateLocations   map[spec.StID]spec.StLoc
	templateAreas       map[spec.StID]*spec.PageArea
	templateCache       *cache.LRU[spec.StID, *models.PageContent]
	templates           map[spec.StID]*models.PageContent
	templateResources   map[spec.StID]*Document
	templateErrors      map[spec.StID]error
	drawParams          map[spec.StID]*spec.DrawParam
	res                 map[spec.StID]*spec.MultiMedia
	fontRes             map[spec.StID]*spec.Font
	baseRes             map[spec.StID]*spec.MultiMedia
	baseFontRes         map[spec.StID]*spec.Font
	baseDrawParams      map[spec.StID]*spec.DrawParam
	baseColorSpaces     map[spec.StID]*spec.ColorSpace
	baseCompositeUnits  map[spec.StID]*spec.CompositeGraphicUnit
	colorSpaces         map[spec.StID]*spec.ColorSpace
	compositeUnits      map[spec.StID]*spec.CompositeGraphicUnit
	publicRes           []*spec.Res
	documentRes         []*spec.Res
	signs               map[string]*models.Signature
	signedValues        map[string]*SignedValue
	signedValueErrors   map[string]error
	digestResults       map[string]*SignatureDigestResult
	verificationResults map[string]*SignatureVerificationResult
	verificationErrors  map[string]error
	seals               map[spec.StID][]*SealInfo
	annotations         map[spec.StID]*spec.PageAnnot
	annotationLocations map[spec.StID]spec.StLoc
	annotationLoaded    map[spec.StID]bool
	annotationErrors    map[spec.StID]error
	annotationMu        sync.Mutex
	attachments         *spec.Attachments
	attachmentsPath     spec.StLoc
	attachmentsLoaded   bool
	attachmentsErr      error
	attachmentsMu       sync.Mutex
	customTags          *spec.CustomTags
	customTagsPath      spec.StLoc
	customTagsLoaded    bool
	customTagsErr       error
	extensions          *spec.Extensions
	extensionsPath      spec.StLoc
	extensionsLoaded    bool
	extensionsErr       error
	versions            map[string]*spec.DocVersion
	versionLocations    map[string]spec.StLoc
	versionLoaded       map[string]bool
	versionErrors       map[string]error
	metadataMu          sync.Mutex
	signatureMu         sync.RWMutex
	resourcesMu         sync.RWMutex
}

func (p *Document) Init(fileCache *container.Package, dir spec.StLoc) {
	p.FileCache = fileCache
	p.BaseLoc = spec.StLoc(path.Dir(dir.String()))
}

func (p *Document) parse(body spec.DocBody) error {
	var err error
	docPath := body.DocRoot.Resolve("/").String()
	var docLimit int64
	if entry, ok := p.FileCache.Lookup(docPath); ok {
		docLimit = xmlReadLimit(entry.UncompressedSize)
	}
	docData, err := p.FileCache.ReadLimit(docPath, docLimit)
	if err != nil {
		return fmt.Errorf("读取 XML 文件失败: %w", err)
	}
	document, err := models.ParseDocumentXML(docData)
	if err != nil {
		return err
	}
	p.Document = *document
	p.DocInfo = body.DocInfo
	p.parsePages()
	if err = p.parseTemplates(); err != nil {
		return err
	}
	if err = p.parseResources(); err != nil {
		return err
	}
	if err = p.parseAnnotations(); err != nil {
		return err
	}
	if p.Document.Attachments != nil {
		p.attachmentsPath = p.Document.Attachments.Resolve(p.BaseLoc)
	}
	if p.Document.CustomTags != nil {
		p.customTagsPath = p.Document.CustomTags.Resolve(p.BaseLoc)
	}
	if p.Document.Extensions != nil {
		p.extensionsPath = p.Document.Extensions.Resolve(p.BaseLoc)
	}
	p.versions = make(map[string]*spec.DocVersion)
	p.versionLocations = make(map[string]spec.StLoc)
	p.versionLoaded = make(map[string]bool)
	p.versionErrors = make(map[string]error)
	if body.Versions != nil {
		for _, version := range body.Versions.VersionList {
			p.versionLocations[version.ID] = version.BaseLoc.Resolve("/")
		}
	}

	return nil
}
