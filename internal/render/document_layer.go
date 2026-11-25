package render

import (
	"github.com/zc310/ofd/internal/render/content"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
)

func visiblePageLayers(layers []*spec.Layer, hidden map[spec.StID]bool) []*spec.Layer {
	return content.VisibleLayers(layers, hidden)
}

func (p *Document) drawLayersWithBudget(ctx DrawContext, layers []*spec.Layer, pb spec.StBox, budget *renderBudget) {
	if len(layers) == 0 {
		return
	}
	for _, kind := range []string{spec.LayerBackground, spec.LayerBody, spec.LayerForeground} {
		p.drawLayerType(ctx, layers, kind, pb, budget)
	}
}

func (p *Document) drawLayerType(ctx DrawContext, layers []*spec.Layer, kind string, pb spec.StBox, budget *renderBudget) {
	for _, layer := range layers {
		if layer != nil && content.LayerType(layer) == kind {
			p.layer(ctx, layer, pb, budget)
		}
	}
}

func (p *Document) Layer(ctx DrawContext, layer *spec.Layer, pb spec.StBox) {
	if p.beginOperation() != nil {
		return
	}
	defer p.operations.Done()
	var budget renderBudget
	budget.reset()
	p.layer(ctx, layer, pb, &budget)
}

func (p *Document) layer(ctx DrawContext, layer *spec.Layer, pb spec.StBox, budget *renderBudget) {
	if layer == nil {
		return
	}
	var dp *spec.DrawParam
	if layer.DrawParam > 0 {
		dp = p.GetDrawParam(spec.StID(layer.DrawParam))
	}
	p.drawItems(ctx, layer.Items, dp, pb, budget)
}

// drawItems 按文档顺序绘制页面块中的图形对象。
func (p *Document) drawItems(ctx DrawContext, items []spec.PageItem, dp *spec.DrawParam, pb spec.StBox, budget *renderBudget) {
	p.drawItemsWithTransform(ctx, items, dp, pb, nil, budget.pageClip, 0, budget)
}

func (p *Document) drawItemsWithTransform(ctx DrawContext, items []spec.PageItem, dp *spec.DrawParam, pb spec.StBox, parentCTM *spec.CTM, parentClip *geom.Path, compositeDepth int, budget *renderBudget) {
	if parentCTM != nil && !parentCTM.IsFinite() {
		return
	}
	for _, item := range items {
		if !pageItemPresent(item) {
			budget.diagnose("missing_object", "图元种类缺少对应载荷", 0)
			continue
		}
		oldObject, oldResource := budget.ObjectID, budget.ResourceID
		budget.ObjectID = pageItemID(item)
		budget.ResourceID = 0
		if budget.Report != nil {
			budget.Report.Stats.ObjectsVisited++
		}
		switch item.Kind {
		case spec.PageItemPath:
			p.pathWithBudget(ctx, *item.Path, p.objectDrawParam(item.Path.DrawParam, dp), pb, parentCTM, parentClip, budget)
		case spec.PageItemImage:
			p.imageWithBudget(ctx, *item.Image, p.objectDrawParam(item.Image.DrawParam, dp), pb, parentCTM, parentClip, budget)
		case spec.PageItemText:
			p.textWithBudget(ctx, *item.Text, p.objectDrawParam(item.Text.DrawParam, dp), pb, parentCTM, parentClip, budget)
		case spec.PageItemBlock:
			p.drawItemsWithTransform(ctx, item.Block.Items, dp, pb, parentCTM, parentClip, compositeDepth, budget)
		case spec.PageItemComposite:
			p.compositeWithBudget(ctx, *item.Composite, p.objectDrawParam(item.Composite.DrawParam, dp), pb, parentCTM, parentClip, compositeDepth, budget)
		}
		budget.ObjectID, budget.ResourceID = oldObject, oldResource
	}
}

func (p *Document) objectDrawParam(id spec.StRefID, inherited *spec.DrawParam) *spec.DrawParam {
	if id > 0 {
		if dp := p.GetDrawParam(spec.StID(id)); dp != nil {
			return dp
		}
	}
	return inherited
}

// pageItemPresent 检查图元种类与载荷一致，缺失对象不参与绘制或文字收集。
func pageItemPresent(item spec.PageItem) bool {
	return content.Present(item)
}

func pageItemID(item spec.PageItem) spec.StID {
	return content.ItemID(item)
}
