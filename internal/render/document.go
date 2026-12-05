// Package render 将解析后的 OFD 文档渲染为图形内容。
package render

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/imageasset"
	"github.com/zc310/ofd/internal/render/paint"
	"github.com/zc310/ofd/pkg/spec"
)

type Document struct {
	*parser.Document

	background         color.Color
	dpi                geom.Resolution
	fonts              FontEngine
	fontOwner          *sharedFontEngine
	fallbacks          []string
	fallbackMu         sync.RWMutex
	assets             imageasset.Store
	sealMu             sync.Mutex
	sealDocs           *cache.LRU[[32]byte, *sealDocEntry]
	sealClosed         bool
	closeOnce          sync.Once
	operationMu        sync.Mutex
	operations         sync.WaitGroup
	colors             paint.Resolver
	templateScenesMu   sync.Mutex
	templateScenes     *cache.LRU[templateSceneKey, *templateScene]
	templateBuilds     map[templateSceneKey]*templateSceneBuild
	templateGeneration uint64
	templateScopesMu   sync.Mutex
	templateScopes     *cache.LRU[templateScopeKey, *templateScopeEntry]
	// closed 在关闭开始时置位，各资源缓存持有自己的锁时检查，防止在途构建重新发布。
	closed atomic.Bool
	// textOnly 只提取源文字与近似坐标，不加载字体或栅格化复合图元。
	textOnly bool
}

const defaultRenderDPI = 96

var errDocumentClosed = errors.New("渲染文档已关闭")

// Close 释放文档持有的渲染期资源，最重要的是字体。
//
// 字体是这里最重的资源：一个 CJK 字体的轮廓约 50 MB，远大于文档本身。不显式
// 释放时，包级字体缓存会一直持有它，浏览多个文档的会话里这些内存会累积。
//
// 幂等；拒绝新操作并等待在途绘制、布局与资源访问结束后释放资源。
// 不得在本文档的绘制或遍历回调内同步调用 Close，否则会等待当前操作自身。
func (p *Document) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.operationMu.Lock()
		p.closed.Store(true)
		p.operationMu.Unlock()
		p.operations.Wait()
		p.colors.Close()
		p.assets.Close()
		p.templateScopesMu.Lock()
		if p.templateScopes != nil {
			for _, entry := range p.templateScopes.Values() {
				entry.release()
			}
			p.templateScopes = nil
		}
		p.templateScopesMu.Unlock()
		p.sealMu.Lock()
		p.sealClosed = true
		var seals []*sealDocEntry
		if p.sealDocs != nil {
			seals = p.sealDocs.Values()
		}
		p.sealDocs = nil
		p.sealMu.Unlock()
		for _, entry := range seals {
			entry.close()
		}
		if p.fontOwner != nil {
			p.fontOwner.release()
		} else if p.fonts != nil {
			p.fonts.Close()
		}
		p.templateScenesMu.Lock()
		p.templateScenes = nil
		p.templateBuilds = nil
		p.templateScenesMu.Unlock()
	})
}

// NewDocument 创建带有输出分辨率的渲染文档；dpi <= 0 时使用默认 96 DPI。
// dpi 用于离屏栅格化及记录矢量表面时的替代图像选择，不改变页面物理尺寸。
// 后续以不同分辨率 Rasterize 同一表面不会重新选择图像资源。
func NewDocument(background color.Color, doc *parser.Document, dpi geom.Resolution) *Document {
	fonts := NewFontEngine(doc)
	return newDocumentView(background, doc, dpi, &sharedFontEngine{engine: fonts, refs: 1})
}

// NewView 创建独立的 DPI/背景视图，复用同一文档的字体解析、映射和整形缓存。
// 每个视图都需 Close；最后一个视图关闭时才释放共享字体。
// 任一视图调用 UseFallbackFont/RemoveFallbackFont 都会更新共享字体引擎，影响所有
// 视图；各 Document 的 fallbacks 列表从创建时复制，之后仅由本视图的方法更新，
// 不随其他视图同步，不能将其当作共享字体引擎的实时快照。
func (p *Document) NewView(background color.Color, dpi geom.Resolution) (*Document, error) {
	if p == nil || p.fontOwner == nil {
		return nil, errors.New("文档没有可共享的字体上下文")
	}
	owner := p.fontOwner
	owner.mu.Lock()
	if p.closed.Load() || owner.refs == 0 {
		owner.mu.Unlock()
		return nil, errors.New("渲染文档已关闭")
	}
	owner.refs++
	owner.mu.Unlock()
	view := newDocumentView(background, p.Document, dpi, owner)
	view.fallbacks = p.fallbackFontFamilies()
	return view, nil
}

func newDocumentView(background color.Color, doc *parser.Document, dpi geom.Resolution, fonts *sharedFontEngine) *Document {
	if dpi <= 0 {
		dpi = geom.DPI(defaultRenderDPI)
	}
	return &Document{
		background: background,
		dpi:        dpi,
		fonts:      fonts.engine,
		fontOwner:  fonts,
		Document:   doc,
	}
}

// UseFallbackFont 使当前文档缺失字体时使用已全局注册的回退字体族。
func (p *Document) UseFallbackFont(family string) error {
	if err := p.beginOperation(); err != nil {
		return err
	}
	defer p.operations.Done()
	if p.fonts == nil {
		return fmt.Errorf("字体上下文为空")
	}
	if err := p.fonts.UseFallbackFont(family); err != nil {
		return err
	}
	p.fallbackMu.Lock()
	defer p.fallbackMu.Unlock()
	if slices.Contains(p.fallbacks, family) {
		return nil
	}
	p.fallbacks = append(p.fallbacks, family)
	return nil
}

// RemoveFallbackFont 取消先前通过 UseFallbackFont 登记的回退字体族，使缺失字体
// 恢复为内嵌或默认字体。
func (p *Document) RemoveFallbackFont(family string) {
	if p.beginOperation() != nil {
		return
	}
	defer p.operations.Done()
	if p.fonts == nil || family == "" {
		return
	}
	p.fonts.RemoveFallbackFont(family)
	p.fallbackMu.Lock()
	defer p.fallbackMu.Unlock()
	kept := p.fallbacks[:0]
	for _, value := range p.fallbacks {
		if value != family {
			kept = append(kept, value)
		}
	}
	p.fallbacks = kept
}

func (p *Document) fallbackFontFamilies() []string {
	if p == nil {
		return nil
	}
	p.fallbackMu.RLock()
	defer p.fallbackMu.RUnlock()
	families := make([]string, len(p.fallbacks))
	copy(families, p.fallbacks)
	return families
}

// FallbackFontFamily 返回为文档字体选择的外部字体族。
func (p *Document) FallbackFontFamily(id spec.StRefID) string {
	if p.beginOperation() != nil {
		return ""
	}
	defer p.operations.Done()
	if p.fonts == nil {
		return ""
	}
	return p.fonts.FallbackFontFamily(id)
}

// Background 返回文档渲染时使用的背景色。调用方可以据此判断能否复用已有的
// 渲染文档，避免为不同背景重复构建字体和图片缓存。
func (p *Document) Background() color.Color {
	if p == nil {
		return nil
	}
	return p.background
}

// HasLoadedEmbeddedFont 判断文档字体是否可以作为内嵌字体族提供给浏览器。
func (p *Document) HasLoadedEmbeddedFont(id spec.StRefID) bool {
	if p.beginOperation() != nil {
		return false
	}
	defer p.operations.Done()
	if p.fonts == nil {
		return false
	}
	return p.fonts.HasLoadedEmbeddedFont(id)
}

func (p *Document) checkOpen() error {
	if p == nil || p.closed.Load() {
		return errDocumentClosed
	}
	return nil
}

// beginOperation 只用于入口，内部嵌套绘制沿用外层租约。
// Add 与关闭标志在同一锁内，保证 Wait 开始后不会再增加在途操作。
func (p *Document) beginOperation() error {
	if p == nil {
		return errDocumentClosed
	}
	p.operationMu.Lock()
	defer p.operationMu.Unlock()
	if err := p.checkOpen(); err != nil {
		return err
	}
	p.operations.Add(1)
	return nil
}
