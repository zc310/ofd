package render

import (
	"strings"
	"unicode/utf8"

	"github.com/zc310/ofd/internal/parser"
	textlayout "github.com/zc310/ofd/internal/render/layout/text"
	"github.com/zc310/ofd/pkg/spec"
)

// GlyphLayout 描述一个文字字符在页面上的近似区域。坐标单位为毫米，
// 使用页面左上角作为原点。
type GlyphLayout = textlayout.Character

// TextLayout 描述一个 TextCode 及其字符级几何信息。
type TextLayout = textlayout.Layout

// TextQueryOptions 统一文字来源、可见性及 run 选择。RunIndices 为 nil 时选择全部，
// 非 nil 的空切片选择零个 run；索引始终基于相同可见性和来源策略的完整文字流。
type TextQueryOptions struct {
	Visibility PageVisibility
	Sources    TextOptions
	RunIndices []int
}

func selectedTextRuns(indices []int) map[int]struct{} {
	if indices == nil {
		return nil
	}
	selected := make(map[int]struct{}, len(indices))
	for _, index := range indices {
		if index >= 0 {
			selected[index] = struct{}{}
		}
	}
	return selected
}

// QueryTextLayouts 返回字符布局，并显式报告页面或模板加载错误。
func (p *Document) QueryTextLayouts(page *parser.Page, options TextQueryOptions) ([]TextLayout, error) {
	selected := selectedTextRuns(options.RunIndices)
	layouts := make([]TextLayout, 0)
	runIndex := 0
	err := p.walkPageText(page, options.Visibility, options.Sources, func(frame contentFrame, item spec.PageItem) {
		if item.Kind != spec.PageItemText || !item.Text.VisibleValue() {
			return
		}
		var local []TextLayout
		collectObjectTextLayouts(*item.Text, &local, frame.Scope.Document, selected, &runIndex)
		for _, layout := range local {
			if frame.TemplateID != 0 && frame.Scope.fonts != nil {
				layout.EmbeddedFontLoaded = frame.Scope.fonts.HasLoadedEmbeddedFont(spec.StRefID(layout.Font))
				layout.FallbackFontFamily = frame.Scope.fonts.FallbackFontFamily(spec.StRefID(layout.Font))
			}
			layouts = append(layouts, frame.MapLayout(layout))
		}
	})
	if err != nil {
		return nil, err
	}
	return layouts, nil
}

// QueryTextSpans 提取不依赖字体度量的文字片段。单行和旋转文字不构造字符数组，
// 跨行或非一对一定位复用无字体布局；使用独立视图，不改变调用方的字体和缓存。
func (p *Document) QueryTextSpans(page *parser.Page, options TextQueryOptions) ([]TextLayout, error) {
	var layouts []TextLayout
	err := p.WalkTextSpans(page, options, func(layout TextLayout) error {
		layouts = append(layouts, layout)
		return nil
	})
	return layouts, err
}

// WalkTextSpans 逐片段交付轻量坐标，不保留页面的中间布局切片。
func (p *Document) WalkTextSpans(page *parser.Page, options TextQueryOptions, visit func(TextLayout) error) error {
	if err := p.beginOperation(); err != nil {
		return err
	}
	defer p.operations.Done()
	if !p.textOnly {
		view := &Document{Document: p.Document, textOnly: true}
		defer view.Close()
		return view.WalkTextSpans(page, options, visit)
	}
	selected := selectedTextRuns(options.RunIndices)
	var visitErr error
	runIndex := 0
	err := p.walkPageText(page, options.Visibility, options.Sources, func(frame contentFrame, item spec.PageItem) {
		if visitErr != nil || item.Kind != spec.PageItemText || !item.Text.VisibleValue() {
			return
		}
		object := *item.Text
		position := 0
		for _, code := range object.TextCode {
			if code.Value != "" {
				if _, wanted := selected[runIndex]; selected == nil || wanted {
					layout := textlayout.BuildSpan(object, code, position)
					if font := frame.Scope.GetFont(spec.StID(object.Font)); font != nil {
						layout.FallbackFontFamily = font.FontName
						if strings.TrimSpace(layout.FallbackFontFamily) == "" {
							layout.FallbackFontFamily = font.FamilyName
						}
						layout.FallbackFontFamily = strings.TrimSpace(layout.FallbackFontFamily)
					}
					if visitErr = visit(frame.MapLayout(layout)); visitErr != nil {
						return
					}
				}
				runIndex++
			}
			if len(object.CGTransform) != 0 {
				position += utf8.RuneCountInString(code.Value)
			}
		}
	})
	if err != nil {
		return err
	}
	return visitErr
}

// NewTextView 借用解析文档创建独立的无字体视图，供一次转换跨页复用。
// 视图需 Close，但不关闭调用方的解析文档，也不共享字体或绘制缓存。
func (p *Document) NewTextView() (*Document, error) {
	if err := p.beginOperation(); err != nil {
		return nil, err
	}
	defer p.operations.Done()
	return &Document{Document: p.Document, textOnly: true}, nil
}

// QueryTextValues 返回文字值；与 QueryTextLayouts 使用相同来源、选择和遍历顺序。
func (p *Document) QueryTextValues(page *parser.Page, options TextQueryOptions) ([]string, error) {
	selected := selectedTextRuns(options.RunIndices)
	runIndex := 0
	values := make([]string, 0)
	err := p.walkPageText(page, options.Visibility, options.Sources, func(_ contentFrame, item spec.PageItem) {
		if item.Kind != spec.PageItemText || !item.Text.VisibleValue() {
			return
		}
		for _, code := range item.Text.TextCode {
			if code.Value != "" {
				if _, wanted := selected[runIndex]; selected == nil || wanted {
					values = append(values, code.Value)
				}
				runIndex++
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return values, nil
}

// 同一文字对象的全部 TextCode 使用相同字体选择，只在确实请求布局时创建一次
// 字体面并持锁度量；不跨对象复用，以保留按实际文字覆盖选择回退字体的语义。
func collectObjectTextLayouts(object spec.TextObject, layouts *[]TextLayout, document *Document, selected map[int]struct{}, runIndex *int) {
	var face FontFace
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
	position := 0
	for _, code := range object.TextCode {
		if code.Value != "" {
			_, wanted := selected[*runIndex]
			if selected == nil || wanted {
				if release == nil {
					face, release = loadTextLayoutFace(document, object)
				}
				*layouts = append(*layouts, textlayout.Build(face, object, code, position))
			}
			*runIndex = *runIndex + 1
		}
		position += len([]rune(code.Value))
	}
}

func loadTextLayoutFace(document *Document, object spec.TextObject) (FontFace, func()) {
	if document == nil || document.fonts == nil {
		return nil, func() {}
	}
	family, err := document.fonts.LoadFont(object.Font)
	if err != nil || family == nil {
		return nil, func() {}
	}
	face, family := document.fonts.FaceObject(family, object, nil)
	if face == nil {
		return nil, func() {}
	}
	lock := document.fonts.RenderLock(family)
	lock.Lock()
	return face, lock.Unlock
}

func buildTextLayout(document *Document, object spec.TextObject, code spec.TextCode, codePosition int) TextLayout {
	face, release := loadTextLayoutFace(document, object)
	defer release()
	return textlayout.Build(face, object, code, codePosition)
}
