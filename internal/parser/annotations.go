package parser

import (
	"errors"
	"log/slog"
	"os"
	"strings"

	"github.com/zc310/ofd/pkg/spec"
)

func (p *Document) parseAnnotations() error {
	p.annotations = make(map[spec.StID]*spec.PageAnnot)
	p.annotationLocations = make(map[spec.StID]spec.StLoc)
	p.annotationLoaded = make(map[spec.StID]bool)
	if p.Annotations == nil {
		return nil
	}
	var annot spec.Annotations
	fileName := p.Annotations.Resolve(p.BaseLoc)
	if err := p.FileCache.ReadXML(fileName.String(), &annot); err != nil {
		// Annotations 在 Document.xsd 中是可选部件，索引文件本身也允许没有 Page。
		// 真实的 OFD 存在声明了 Annotations 却没有随包提供索引文件的情况，
		// 此时按“无注解”处理，注解是按需加载的，不影响页面渲染。
		if errors.Is(err, os.ErrNotExist) {
			slog.Warn("注解索引文件不存在，按无注解处理", "file", fileName.String())
			return nil
		}
		return err
	}
	dir := fileName.Dir()
	for _, page := range annot.Pages {
		location := page.FileLoc
		if !strings.HasPrefix(location.String(), "/") {
			location = spec.StLoc.Join(dir, location.String())
		}
		p.annotationLocations[spec.StID(page.PageID)] = location
	}
	return nil
}

// LoadAnnotation 按需读取指定页面的注解。
//
//nolint:nilnil // 未声明页面注解时返回 nil,nil，表示该可选部件不存在。
func (p *Document) LoadAnnotation(pageID spec.StID) (*spec.PageAnnot, error) {
	p.annotationMu.Lock()
	defer p.annotationMu.Unlock()
	if p.annotations == nil {
		p.annotations = make(map[spec.StID]*spec.PageAnnot)
	}
	if p.annotationLoaded == nil {
		p.annotationLoaded = make(map[spec.StID]bool)
	}
	if p.annotationErrors == nil {
		p.annotationErrors = make(map[spec.StID]error)
	}
	if p.annotationLoaded[pageID] {
		return p.annotations[pageID], p.annotationErrors[pageID]
	}
	p.annotationLoaded[pageID] = true
	location, ok := p.annotationLocations[pageID]
	if !ok {
		return nil, nil
	}
	var annot spec.PageAnnot
	if err := p.FileCache.ReadXML(location.String(), &annot); err != nil {
		p.annotationErrors[pageID] = err
		slog.Warn("读取页面注释失败", "file", location.String(), "page_id", pageID, "error", err)
		return nil, err
	}
	p.annotations[pageID] = &annot
	return &annot, nil
}

// AnnotationPageCount 返回声明了注解的页面数量（不读取注解内容）。
func (p *Document) AnnotationPageCount() int {
	if p == nil {
		return 0
	}
	p.annotationMu.Lock()
	defer p.annotationMu.Unlock()
	return len(p.annotationLocations)
}

// GetAnnotation 按需读取指定页面的注解，读取失败时返回 nil。
func (p *Document) GetAnnotation(pageID spec.StID) *spec.PageAnnot {
	value, _ := p.LoadAnnotation(pageID)
	return value
}
