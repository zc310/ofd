package parser

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/pkg/spec"
)

var errEmptyDocument = errors.New("文档为空")

func (p *Document) parseResources() error {
	p.drawParams = make(map[spec.StID]*spec.DrawParam)
	p.res = make(map[spec.StID]*spec.MultiMedia)
	p.fontRes = make(map[spec.StID]*spec.Font)
	p.colorSpaces = make(map[spec.StID]*spec.ColorSpace)
	p.compositeUnits = make(map[spec.StID]*spec.CompositeGraphicUnit)
	if err := p.parsePublicRes(); err != nil {
		slog.Error(err.Error())
	}
	if err := p.parseDocumentRes(); err != nil {
		return err
	}
	// 页面资源会临时覆盖动态索引中的同 ID 条目；保留文档级基线，供稳定枚举和
	// 页面淘汰后恢复使用。
	p.baseRes = cloneResourceMap(p.res)
	p.baseFontRes = cloneResourceMap(p.fontRes)
	p.baseDrawParams = cloneResourceMap(p.drawParams)
	p.baseColorSpaces = cloneResourceMap(p.colorSpaces)
	p.baseCompositeUnits = cloneResourceMap(p.compositeUnits)
	return nil
}

func (p *Document) parsePublicRes() error {
	if len(p.CommonData.PublicRes) == 0 {
		return nil
	}
	p.publicRes = make([]*spec.Res, len(p.CommonData.PublicRes))
	for i, res := range p.CommonData.PublicRes {
		pr, err := p.parseResourceFile(res, true)
		if err != nil {
			return err
		}
		p.publicRes[i] = pr
	}
	return nil
}

func (p *Document) parseDocumentRes() error {
	if len(p.CommonData.DocumentRes) == 0 {
		return nil
	}
	p.documentRes = make([]*spec.Res, len(p.CommonData.DocumentRes))
	for i, res := range p.CommonData.DocumentRes {
		pr, err := p.parseResourceFile(res, true)
		if err != nil {
			return err
		}
		p.documentRes[i] = pr
	}
	return nil
}

// parseResourceFile 解析单个资源文件，并把其中的图片、复合图元、绘制参数与字体登记到
// 对应表中。resolveMedia 控制是否按资源文件的 BaseLoc 解析图片路径。
func (p *Document) parseResourceFile(res spec.StLoc, resolveMedia bool) (*spec.Res, error) {
	return p.parseResourceFilePath(res.Resolve(p.BaseLoc), resolveMedia)
}

func (p *Document) parseResourceFilePath(path spec.StLoc, resolveMedia bool) (*spec.Res, error) {
	data, err := p.FileCache.Read(path.String())
	if err != nil {
		return nil, err
	}
	pr, err := models.ParseResXML(data)
	if err != nil {
		return nil, err
	}
	p.collectResource(pr, path, resolveMedia, nil)
	return pr, nil
}

// resourceBase 返回资源文件中相对路径的基准目录：资源文件所在目录加上资源自身的
// BaseLoc。空 BaseLoc 与 "." 都会落在资源文件所在目录上，交给 path.Join 清理。
func resourceBase(filePath spec.StLoc, baseLoc spec.StLoc) spec.StLoc {
	return filePath.Dir().Join(string(baseLoc))
}

// collectResource 把资源文件里的图片、复合图元、绘制参数、字体和颜色空间登记到
// 文档级索引；collected 非 nil 时同时登记到页面级索引，供页面淘汰时按归属撤销。
// resolveMedia 控制是否把图片的相对路径转换为绝对路径（Public 资源不需要）。
func (p *Document) collectResource(resource *spec.Res, filePath spec.StLoc, resolveMedia bool, collected *pageResources) {
	if resource == nil {
		return
	}
	base := resourceBase(filePath, resource.BaseLoc)
	if resource.MultiMedias != nil {
		for _, media := range resource.MultiMedias.MultiMedia {
			// 同一资源文件会被多个页面及页面重载复用，路径解析不能改写缓存原件。
			resolved := *media
			if resolveMedia {
				resolved.MediaFile = media.MediaFile.Resolve(base)
			}
			p.res[media.ID] = &resolved
			if collected != nil {
				collected.media[media.ID] = &resolved
			}
		}
	}
	if resource.CompositeGraphicUnits != nil {
		for _, unit := range resource.CompositeGraphicUnits.CompositeGraphicUnit {
			u := unit
			p.compositeUnits[u.ID] = &u
			if collected != nil {
				collected.composites[u.ID] = &u
			}
		}
	}
	if resource.DrawParams != nil {
		for _, param := range resource.DrawParams.DrawParam {
			p.drawParams[param.ID] = param
			if collected != nil {
				collected.drawParams[param.ID] = param
			}
		}
	}
	if resource.Fonts != nil {
		for _, font := range resource.Fonts.Font {
			if font.FontFile != "" {
				font.FontFile = font.FontFile.Resolve(base)
			}
			p.fontRes[font.ID] = &font
			if collected != nil {
				collected.fonts[font.ID] = &font
			}
		}
	}
	if resource.ColorSpaces != nil {
		for _, space := range resource.ColorSpaces.ColorSpace {
			s := space
			if s.Profile != "" {
				s.Profile = s.Profile.Resolve(base)
			}
			p.colorSpaces[s.ID] = &s
			if collected != nil {
				collected.colorSpaces[s.ID] = &s
			}
		}
	}
}

func resourceSize(resource *spec.Res) int64 {
	if resource == nil {
		return 1
	}
	size := int64(1)
	if resource.MultiMedias != nil {
		size += int64(len(resource.MultiMedias.MultiMedia))
	}
	if resource.Fonts != nil {
		size += int64(len(resource.Fonts.Font))
	}
	if resource.ColorSpaces != nil {
		size += int64(len(resource.ColorSpaces.ColorSpace))
	}
	if resource.DrawParams != nil {
		size += int64(len(resource.DrawParams.DrawParam))
	}
	if resource.CompositeGraphicUnits != nil {
		size += int64(len(resource.CompositeGraphicUnits.CompositeGraphicUnit))
	}
	return size
}

// PublicResourceList 返回公共资源文件的快照。
func (p *Document) PublicResourceList() []*spec.Res {
	result := make([]*spec.Res, len(p.publicRes))
	copy(result, p.publicRes)
	return result
}

// DocumentResourceList 返回文档资源文件的快照。
func (p *Document) DocumentResourceList() []*spec.Res {
	result := make([]*spec.Res, len(p.documentRes))
	copy(result, p.documentRes)
	return result
}

// resourceEntry 是遍历资源表时的快照条目：回调期间不持有锁，只能读到拷贝。
type resourceEntry[K comparable, V any] struct {
	id    K
	value V
}

// snapshotEntries 复制资源表，让调用方在释放读锁后遍历。
func snapshotEntries[K comparable, V any](source map[K]V) []resourceEntry[K, V] {
	entries := make([]resourceEntry[K, V], 0, len(source))
	for id, value := range source {
		entries = append(entries, resourceEntry[K, V]{id: id, value: value})
	}
	return entries
}

func cloneResourceMap[K comparable, V any](source map[K]V) map[K]V {
	result := make(map[K]V, len(source))
	maps.Copy(result, source)
	return result
}

// DeclaredResources 返回文档级和全部页面级字体、媒体声明的稳定快照。
// 返回的映射可修改，其中的模型指针只读；读取页面失败时返回对应错误。
func (p *Document) DeclaredResources() (map[spec.StID]*spec.Font, map[spec.StID]*spec.MultiMedia, error) {
	fonts := make(map[spec.StID]*spec.Font)
	media := make(map[spec.StID]*spec.MultiMedia)
	if p == nil {
		return fonts, media, errEmptyDocument
	}
	p.resourcesMu.RLock()
	maps.Copy(fonts, p.baseFontRes)
	maps.Copy(media, p.baseRes)
	p.resourcesMu.RUnlock()

	for index, page := range p.Pages {
		if page == nil {
			continue
		}
		lease, err := page.AcquireLease()
		if err != nil {
			return nil, nil, fmt.Errorf("加载第 %d 页资源失败: %w", index, err)
		}
		page.mu.Lock()
		for id, font := range page.resources.fonts {
			if _, exists := fonts[id]; !exists {
				fonts[id] = font
			}
		}
		for id, item := range page.resources.media {
			if _, exists := media[id]; !exists {
				media[id] = item
			}
		}
		page.mu.Unlock()
		lease.Release()
	}
	return fonts, media, nil
}

// ForEachMedia 遍历当前文档已登记的多媒体资源。
// 回调返回 false 时停止遍历。
func (p *Document) ForEachMedia(fn func(id spec.StID, media *spec.MultiMedia) bool) {
	if p == nil || fn == nil {
		return
	}
	p.resourcesMu.RLock()
	resources := snapshotEntries(p.res)
	p.resourcesMu.RUnlock()
	for _, resource := range resources {
		if !fn(resource.id, resource.value) {
			return
		}
	}
}

// GetMedia 返回指定 ID 的多媒体资源。
func (p *Document) GetMedia(id spec.StID) *spec.MultiMedia {
	p.resourcesMu.RLock()
	defer p.resourcesMu.RUnlock()
	return p.res[id]
}

// GetFont 返回指定 ID 的字体资源。
func (p *Document) GetFont(id spec.StID) *spec.Font {
	p.resourcesMu.RLock()
	defer p.resourcesMu.RUnlock()
	return p.fontRes[id]
}

// GetColorSpace 返回指定 ID 的颜色空间资源。
func (p *Document) GetColorSpace(id spec.StID) *spec.ColorSpace {
	p.resourcesMu.RLock()
	defer p.resourcesMu.RUnlock()
	return p.colorSpaces[id]
}

// GetCompositeUnit 返回指定 ID 的复合图元资源。
func (p *Document) GetCompositeUnit(id spec.StID) *spec.CompositeGraphicUnit {
	p.resourcesMu.RLock()
	defer p.resourcesMu.RUnlock()
	return p.compositeUnits[id]
}

// ForEachFont 遍历当前文档已登记的字体资源。
// 回调返回 false 时停止遍历。
func (p *Document) ForEachFont(fn func(id spec.StID, font *spec.Font) bool) {
	if p == nil || fn == nil {
		return
	}
	p.resourcesMu.RLock()
	fonts := snapshotEntries(p.fontRes)
	p.resourcesMu.RUnlock()
	for _, resource := range fonts {
		if !fn(resource.id, resource.value) {
			return
		}
	}
}

// Fonts 返回当前文档已登记字体资源的快照。
func (p *Document) Fonts() map[spec.StID]*spec.Font {
	result := make(map[spec.StID]*spec.Font)
	p.ForEachFont(func(id spec.StID, font *spec.Font) bool {
		result[id] = font
		return true
	})
	return result
}

// GetDrawParam 返回指定 ID 的绘制参数，并解析继承关系。
func (p *Document) GetDrawParam(id spec.StID) *spec.DrawParam {
	return p.resolveDrawParam(id, make(map[spec.StID]bool))
}

func (p *Document) resolveDrawParam(id spec.StID, resolving map[spec.StID]bool) *spec.DrawParam {
	p.resourcesMu.RLock()
	dp, ok := p.drawParams[id]
	p.resourcesMu.RUnlock()
	if !ok || resolving[id] {
		return nil
	}
	resolving[id] = true
	defer delete(resolving, id)

	result := spec.DrawParam{}
	if dp.Relative > 0 {
		if relative := p.resolveDrawParam(spec.StID(dp.Relative), resolving); relative != nil {
			result = *relative
		}
	}
	result.ID = dp.ID
	result.Relative = dp.Relative
	result.Override(dp)
	if !result.HasLineWidth() {
		result.LineWidth = 0.353
	}
	if result.Join == "" {
		result.Join = spec.LineJoinMiter
	}
	if result.Cap == "" {
		result.Cap = spec.LineCapButt
	}
	if !result.HasMiterLimit() {
		result.MiterLimit = 3.528
	}
	return &result
}
