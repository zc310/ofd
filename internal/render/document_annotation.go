package render

import (
	"github.com/zc310/ofd/internal/render/content"
	"github.com/zc310/ofd/pkg/spec"
)

// annotationVisible 判断注解是否可见。OFD 未指定 Visible 时默认为可见。
func annotationVisible(annot *spec.Annot) bool {
	return content.AnnotationVisible(annot)
}

func (p *Document) Annot(ctx DrawContext, annot *spec.Annot, pb spec.StBox) {
	if p.beginOperation() != nil {
		return
	}
	defer p.operations.Done()
	p.annot(ctx, annot, pb)
}

func (p *Document) annot(ctx DrawContext, annot *spec.Annot, pb spec.StBox) {
	p.annotWithBudget(ctx, annot, pb, nil)
}

func (p *Document) annotWithBudget(ctx DrawContext, annot *spec.Annot, pb spec.StBox, parent *renderBudget) {
	if !annotationVisible(annot) || annot.Appearance == nil || annot.Appearance.Boundary == nil {
		return
	}
	// 页面内的所有注解和正文共享额度；独立 Annot 调用才新建预算。
	budget := parent
	if budget == nil {
		budget = &renderBudget{}
		budget.reset()
	}
	box := *annot.Appearance.Boundary
	highlight := annot.Type == spec.AnnotTypeHighlight
	for _, item := range annot.Appearance.Items {
		p.annotItem(ctx, item, box, pb, highlight, budget)
	}
}

// annotItem 绘制注解外观中的一个图元。外观内各图元的 Boundary 相对
// Appearance.Boundary 左上角，这里按 box 平移后再绘制；复合图元（如手写签名
// 的矢量笔迹）与嵌套块同样要绘制，不能像以前那样被直接跳过。
// budget 由 annot 创建并在整个外观的图元与嵌套块之间共享。
func (p *Document) annotItem(ctx DrawContext, item spec.PageItem, box spec.StBox, pb spec.StBox, highlight bool, budget *renderBudget) {
	if !pageItemPresent(item) {
		return
	}
	oldObject, oldResource := budget.ObjectID, budget.ResourceID
	budget.ObjectID = pageItemID(item)
	budget.ResourceID = 0
	defer func() { budget.ObjectID, budget.ResourceID = oldObject, oldResource }()
	if budget.Report != nil {
		budget.Report.Stats.ObjectsVisited++
	}
	switch item.Kind {
	case spec.PageItemImage:
		object := *item.Image
		object.Boundary = object.Boundary.CopyAndShift(&box)
		object.Alpha = highlightAnnotationAlpha(object.Alpha, highlight)
		p.imageWithBudget(ctx, object, p.objectDrawParam(object.DrawParam, nil), pb, nil, budget.pageClip, budget)
	case spec.PageItemPath:
		object := *item.Path
		object.Boundary = object.Boundary.CopyAndShift(&box)
		object.Alpha = highlightAnnotationAlpha(object.Alpha, highlight)
		p.pathWithBudget(ctx, object, p.objectDrawParam(object.DrawParam, nil), pb, nil, budget.pageClip, budget)
	case spec.PageItemText:
		object := *item.Text
		object.Boundary = object.Boundary.CopyAndShift(&box)
		object.Alpha = highlightAnnotationAlpha(object.Alpha, highlight)
		p.textWithBudget(ctx, object, p.objectDrawParam(object.DrawParam, nil), pb, nil, budget.pageClip, budget)
	case spec.PageItemComposite:
		object := *item.Composite
		object.Boundary = object.Boundary.CopyAndShift(&box)
		object.Alpha = highlightAnnotationAlpha(object.Alpha, highlight)
		p.compositeWithBudget(ctx, object, p.objectDrawParam(object.DrawParam, nil), pb, nil, budget.pageClip, 0, budget)
	case spec.PageItemBlock:
		if item.Block == nil {
			return
		}
		// 块与子图元共用父级坐标系，因此仍以同一个 box 平移。
		for _, child := range item.Block.Items {
			p.annotItem(ctx, child, box, pb, highlight, budget)
		}
	}
}

// Highlight 注解的外观默认要透出正文；显式设置的较低不透明度保持不变。
func highlightAnnotationAlpha(alpha *uint8, highlight bool) *uint8 {
	if !highlight || (alpha != nil && *alpha != 255) {
		return alpha
	}
	defaultOpacity := uint8(128)
	return &defaultOpacity
}
