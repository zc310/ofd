package render

import (
	"errors"

	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/content"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
)

var (
	errPageContentEmpty                = errors.New("页面内容为空")
	errVectorSurfaceFactoryUnavailable = errors.New("未注册矢量表面工厂（请空白导入 internal/render/backends/canvas 或注册自定义工厂）")
)

// Draw 将页面绘制到上下文；渲染文档已关闭时返回错误。
func (p *Document) Draw(ctx DrawContext, page *parser.Page) error {
	return p.drawWithReport(ctx, page, nil)
}

// DrawWithReport 绘制并返回有界诊断报告；报告只属于本次调用。
func (p *Document) DrawWithReport(ctx DrawContext, page *parser.Page) (Report, error) {
	report := &renderReportBuilder{}
	err := p.drawWithReport(ctx, page, report)
	return report.Snapshot(), err
}

func (p *Document) drawWithReport(ctx DrawContext, page *parser.Page, report *renderReportBuilder) error {
	if err := p.beginOperation(); err != nil {
		return err
	}
	defer p.operations.Done()
	lease, err := page.AcquireLease()
	if err != nil {
		return err
	}
	defer lease.Release()
	var budget renderBudget
	budget.reset()
	budget.Report = report
	if report != nil {
		report.PageID = page.ID
	}
	pageContent := lease.Content()
	if pageContent == nil {
		return errPageContentEmpty
	}
	p.drawPage(ctx, page, pageContent, &budget)
	return nil
}

func (p *Document) Page(page *parser.Page) (VectorSurface, error) {
	return p.PageWithVisibility(page, PageVisibility{})
}

// PageVisibility 是一次页面输出的过滤设置；正文层与模板引用分别标识，避免 ID 混淆。
// 同一模板在其他页面的引用不受影响。
type PageVisibility = content.Visibility

// PageWithVisibility 过滤目标页正文图层及模板引用，保留注解和签章。
// 过滤状态属于本次绘制，不修改共享页面或文档渲染上下文。
// 渲染文档已关闭时返回错误。
func (p *Document) PageWithVisibility(page *parser.Page, visibility PageVisibility) (VectorSurface, error) {
	return p.pageWithReport(page, visibility, nil, false)
}

// PDFPage 仅供 PDF 写入器消费。引用外部字体时允许使用不含轮廓的度量视图。
func (p *Document) PDFPage(page *parser.Page, options PDFOptions) (VectorSurface, error) {
	return p.pageWithReport(page, PageVisibility{}, nil, !options.EmbedExternalFonts)
}

// PageWithReport 创建矢量页面并返回绘制诊断，不调用用户回调或持有共享报告。
func (p *Document) PageWithReport(page *parser.Page, visibility PageVisibility) (VectorSurface, Report, error) {
	report := &renderReportBuilder{}
	surface, err := p.pageWithReport(page, visibility, report, false)
	return surface, report.Snapshot(), err
}

func (p *Document) pageWithReport(page *parser.Page, visibility PageVisibility, report *renderReportBuilder, referenceFonts bool) (VectorSurface, error) {
	if err := p.beginOperation(); err != nil {
		return nil, err
	}
	defer p.operations.Done()
	lease, err := page.AcquireLease()
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	var budget renderBudget
	budget.reset()
	budget.visibility = visibility
	budget.Report = report
	if report != nil {
		report.PageID = page.ID
	}
	pageContent := lease.Content()
	if pageContent == nil {
		return nil, errPageContentEmpty
	}
	factory := drawing.VectorSurfaceFactory()
	if factory == nil {
		return nil, errVectorSurfaceFactoryUnavailable
	}
	box := pageContent.Area.PhysicalBox
	return factory(box.Width, box.Height, func(ctx DrawContext) {
		if recorder, ok := ctx.(interface{ ReserveLayers(count int) }); ok && pageContent.Content != nil {
			// 背景和可见图层的顶层对象通常各产生一条记录，嵌套对象按需增长。
			const limit = 4096
			count := 1
			for _, layer := range pageContent.Content.Layer {
				if layer != nil && !visibility.HiddenLayers[layer.ID] {
					count += min(limit-count, len(layer.Items))
					if count == limit {
						break
					}
				}
			}
			// 一个文字对象可能拆成多个绘制片段，给密集页面留出少量余量。
			recorder.ReserveLayers(min(limit, count+count/2))
		}
		if referenceFonts {
			budget.enablePDFReferenceText(ctx)
		}
		p.drawPage(ctx, page, pageContent, &budget)
	}), nil
}

// drawPage 绘制页面背景及全部内容，供 Draw 与 Page 复用。
func (p *Document) drawPage(ctx DrawContext, page *parser.Page, pageContent *models.PageContent, budget *renderBudget) {
	p.drawPageBackground(ctx, pageContent.Area.PhysicalBox)
	p.drawPageContent(ctx, page, pageContent, true, budget)
}

// drawPageBackground 绘制页面背景。
func (p *Document) drawPageBackground(ctx DrawContext, box spec.StBox) {
	ctx.SetFillColor(p.background)
	// 页面尺寸换算成栅格像素通常不是整数，栅格画布会向上取整。只填充页面
	// 大小会让最后一行/列只被部分覆盖，留下半透明边缘；在深色阅读背景上
	// 会显示为黑线。向四周多填充一个设备像素，超出画布的部分会被裁掉。
	padding := 0.0
	if p.dpi.DPMM() > 0 {
		padding = 1.0 / p.dpi.DPMM()
	}
	ctx.DrawPath(-padding, -padding, geom.Rectangle(box.Width+2*padding, box.Height+2*padding))
}

func (p *Document) PageContent(ctx DrawContext, page *parser.Page, seal bool) {
	if p.beginOperation() != nil {
		return
	}
	defer p.operations.Done()
	var budget renderBudget
	budget.reset()
	p.pageContent(ctx, page, seal, &budget)
}

func (p *Document) pageContent(ctx DrawContext, page *parser.Page, seal bool, budget *renderBudget) {
	if page == nil {
		return
	}
	lease, err := page.AcquireLease()
	if err != nil {
		budget.diagnose("page_load_failed", err.Error(), 0)
		return
	}
	defer lease.Release()
	p.drawPageContent(ctx, page, lease.Content(), seal, budget)
}

// drawPageContent 使用调用方租约保护的页面，直至本次同步绘制结束。
func (p *Document) drawPageContent(ctx DrawContext, page *parser.Page, pageContent *models.PageContent, seal bool, budget *renderBudget) {
	if pageContent == nil || pageContent.Area == nil {
		budget.diagnose("page_content_invalid", "页面缺少内容或物理区域", 0)
		return
	}
	// 页面专属资源可能改变模板引用的字体、图片或绘制参数，不跨页复用。
	budget.templateCacheable = len(pageContent.PageRes) == 0
	// 登记本页（含模板与注释）的 Unicode→字形映射，使缺少 Unicode cmap 的
	// 内嵌子集字体也能按原始文本渲染，保留 PDF 文字可复制性。
	if p.fonts != nil {
		p.fonts.RegisterPageGlyphs(p.Document, page, pageContent)
	}
	pb := pageContent.Area.PhysicalBox
	// 显示区域与图元共用左上原点、Y 向下的页面坐标。
	budget.pageClip = content.ApplicationClip(pageContent.Area)
	if budget.pageClip != nil {
		if budget.pageClip.Empty() {
			return
		}
		if clipContainsRect(budget.pageClip, geom.RectFromSize(0, 0, pb.Width, pb.Height)) {
			// 页面表面自身已限制物理尺寸，整页显示区无需让模板、SVG 和文字降级。
			budget.pageClip = nil
		} else {
			budget.templateCacheable = false
		}
	}
	annots, annotErr := p.LoadAnnotation(page.ID)
	if annotErr != nil {
		budget.diagnose("annotation_load_failed", annotErr.Error(), 0)
	}
	for _, template := range pageContent.Template {
		if !budget.visibility.HiddenTemplates[spec.StID(template.TemplateID)] && !p.TemplateForeground(template) {
			p.template(ctx, template, pb, budget)
		}
	}
	// Watermark 水印注解位于背景模板之后、页面内容之前。
	if annots != nil {
		for _, item := range annots.Annots {
			if item != nil && item.Type == spec.AnnotTypeWatermark {
				p.annotWithBudget(ctx, item, pb, budget)
			}
		}
	}
	var layers []*spec.Layer
	if pageContent.Content != nil {
		layers = pageContent.Content.Layer
		if len(budget.visibility.HiddenLayers) > 0 {
			layers = visiblePageLayers(layers, budget.visibility.HiddenLayers)
		}
		p.drawLayerType(ctx, layers, spec.LayerBackground, pb, budget)
		p.drawLayerType(ctx, layers, spec.LayerBody, pb, budget)
	}
	for _, template := range pageContent.Template {
		if !budget.visibility.HiddenTemplates[spec.StID(template.TemplateID)] && p.TemplateForeground(template) {
			p.template(ctx, template, pb, budget)
		}
	}
	p.drawLayerType(ctx, layers, spec.LayerForeground, pb, budget)
	if seal {
		p.drawSealsWithBudget(ctx, page.ID, pb, budget)
	}

	// 其余类型注解（印章、链接、路径、高亮等）绘制在最上层。
	if annots != nil {
		for _, item := range annots.Annots {
			if item != nil && item.Type != spec.AnnotTypeWatermark {
				p.annotWithBudget(ctx, item, pb, budget)
			}
		}
	}
}
