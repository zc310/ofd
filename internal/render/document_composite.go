package render

import (
	"image"

	"github.com/zc310/ofd/internal/render/content"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/imageops"
	compositelayout "github.com/zc310/ofd/internal/render/layout/composite"
	imagelayout "github.com/zc310/ofd/internal/render/layout/image"
	"github.com/zc310/ofd/pkg/spec"
)

// maxCompositeDepth 限制复合图元的递归嵌套深度，防止循环引用导致无限递归。
const maxCompositeDepth = content.MaxDepth

// rasterizeCompositeUnit 在 canvasBox 指定的离屏画布上绘制复合单元内容。
// canvasBox 可以只覆盖单元画布的一部分（tight 为 true），此时先平移坐标系，
// 让内容按原单元坐标绘制并落到画布左上方。逻辑坐标系始终是完整的 w×h，
// 因此无论画布是否收缩，内容的相对位置都不变。
func (p *Document) rasterizeCompositeUnit(unit *spec.CompositeGraphicUnit, dp *spec.DrawParam,
	canvasBox spec.StBox, tight bool, w, h, dpi float64,
	compositeDepth int, budget *renderBudget) image.Image {
	surface := newOffscreenSurface(canvasBox.Width, canvasBox.Height, geom.DPI(dpi))
	if surface == nil {
		budget.diagnose("composite_raster_unavailable", "无法创建复合图元离屏画布", budget.ResourceID)
		return nil
	}
	if tight {
		surface.Push()
		surface.Translate(-canvasBox.X, -canvasBox.Y)
		defer surface.Pop()
	}
	p.drawItemsWithTransform(surface, unit.Content.Items, dp,
		spec.StBox{Width: w, Height: h}, nil, nil, compositeDepth+1, budget)
	img := surface.Raster()
	if img == nil || img.Bounds().Empty() {
		budget.diagnose("composite_raster_unavailable", "复合图元离屏画布未返回像素", budget.ResourceID)
		return nil
	}
	return img
}

// compositeInk 返回像素空间的墨迹范围，供裁图、重采样和文字定位共用。
func compositeInk(raster image.Image) geom.Rect {
	if raster == nil {
		return geom.Rect{}
	}
	x0, y0, x1, y1 := contentImageBounds(raster)
	return geom.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
}

// Composite 绘制复合图元（CompositeObject）。
//
// CompositeGraphicUnit 的内容位于自身的 [0,Width]x[0,Height] 坐标系中，
// 先渲染完整单元，再使用 CompositeObject 的 Boundary 和 CTM 映射到页面，
// 保留单元内部坐标，不根据透明像素重新裁剪内容。
func (p *Document) Composite(ctx DrawContext, object spec.CompositeObject, dp *spec.DrawParam, pb spec.StBox) {
	if p.beginOperation() != nil {
		return
	}
	defer p.operations.Done()
	var budget renderBudget
	budget.reset()
	p.compositeWithBudget(ctx, object, dp, pb, nil, nil, 0, &budget)
}

func (p *Document) compositeWithBudget(ctx DrawContext, object spec.CompositeObject, dp *spec.DrawParam, pb spec.StBox, parentCTM *spec.CTM, parentClip *geom.Path, compositeDepth int, budget *renderBudget) {
	if !drawableGraphicUnit(object.VisibleValue(), object.CTM, parentCTM, object.Boundary, pb) {
		return
	}
	if compositeDepth >= maxCompositeDepth {
		budget.diagnose("composite_depth", "复合图元嵌套超过上限", spec.StID(object.ResourceID))
		return
	}
	unit := p.GetCompositeUnit(spec.StID(object.ResourceID))
	if unit == nil {
		budget.diagnose("missing_composite", "找不到复合图元资源", spec.StID(object.ResourceID))
		return
	}
	budget.ResourceID = spec.StID(object.ResourceID)
	if !budget.AllowComposite(spec.StID(object.ResourceID)) {
		return
	}

	w, h := unit.Width, unit.Height
	box := object.Boundary
	if w <= 0 || h <= 0 || box.Width <= 0 || box.Height <= 0 || !finiteFloat(w) || !finiteFloat(h) {
		return
	}

	// 复合单元声明的 Width/Height 与 Boundary/CTM 反推出的内容范围严重不符时，
	// 声明尺寸不可信：部分生产方按对象 CTM 的倒数写出单元坐标系尺寸。此时按
	// 反推范围作为内容画布，并且不按透明像素裁剪，否则单元里的小图元会被拉伸
	// 铺满整个 Boundary（y.ofd 每个单元只有一个字，裁剪后整页变成黑块）。
	cropToInk := true
	if unit.Thumbnail != 0 || unit.Substitution != 0 {
		cropToInk = false
	}
	if extentW, extentH, ok := compositelayout.ContentExtent(object); ok && unit.Thumbnail == 0 && unit.Substitution == 0 &&
		(compositelayout.ExtentMismatch(w, extentW) || compositelayout.ExtentMismatch(h, extentH)) {
		w, h = extentW, extentH
		cropToInk = false
	}
	if object.DrawParam > 0 {
		if objectDP := p.GetDrawParam(spec.StID(object.DrawParam)); objectDP != nil {
			dp = objectDP
		}
	}
	// §13 表50：缩略图用于低像素需求输出，需求超过缩略图时尝试高分辨率替代图。
	// 两者都不足或损坏时保留矢量内容，不用低清预览取代本可清晰输出的矢量图。
	if p.renderCompositePreview(ctx, object, unit, dp, pb, parentCTM, parentClip, budget) {
		return
	}

	if p.renderSimpleCompositeVector(ctx, object, unit, dp, pb, parentCTM, parentClip) {
		return
	}
	if p.renderCompositeVector(ctx, object, unit, dp, pb, parentCTM, parentClip, cropToInk, w, h, compositeDepth, budget) {
		return
	}
	// 半透明纯矢量组独立合成后，文字层也使用最终裁边区域映射。
	semanticGroup := parentCTM == nil && parentClip == nil && object.Clips == nil &&
		graphicOpacity(object.Alpha) > 0 && graphicOpacity(object.Alpha) < 255

	// 在创建离屏画布前扣除预算，避免异常尺寸先完成分配再被限制。
	outputDPI := p.dpi.DPI()
	if semanticGroup {
		// 此分支原本输出矢量；新引入的透明度合成按目标密度采样，
		// PDF/SVG至少保留300DPI，避免以默认96DPI烘焙文字。
		outputDPI = p.paintResolution(ctx).DPI()
	}
	dpi := outputDPI * box.Width / w
	if dpi <= 0 {
		dpi = defaultRenderDPI
	}
	if dpi > 1200 {
		dpi = 1200
	}
	if dpi < 10 {
		dpi = 10
	}
	// 按内容包围盒收缩离屏画布。声明坐标系常常远大于实际内容：y.ofd 的
	// 每个单元只画一行字，却按整页尺寸分配位图（每单元约 7.5M 像素），
	// 离屏像素预算每页画满约 26 个单元就耗尽，后续单元被静默丢弃，
	// 表现为 PDF 中整段文字消失。cropToInk 分支依赖“裁掉透明边后铺满
	// Boundary”的语义，收缩画布会改变最终映射，因此只在按内容范围
	// 建画布时收缩。
	canvasBox := spec.StBox{Width: w, Height: h}
	tight := false
	if !cropToInk {
		if rect, ok := compositelayout.InkRect(unit, w, h); ok {
			canvasBox, tight = rect, true
		}
	}
	if !budget.AllowOffscreenPixels(canvasBox.Width, canvasBox.Height, dpi) {
		return
	}

	raster := p.rasterizeCompositeUnit(unit, dp, canvasBox, tight, w, h, dpi, compositeDepth, budget)
	if raster == nil {
		return
	}
	if tight && compositeInk(raster).Empty() {
		// 包围盒推断与实际绘制范围不符时，收缩后的画布会整幅空白。回退到
		// 整幅画布重新栅格化，保证收缩只是优化而不会丢内容。
		canvasBox, tight = spec.StBox{Width: w, Height: h}, false
		if !budget.AllowOffscreenPixels(w, h, dpi) {
			return
		}
		raster = p.rasterizeCompositeUnit(unit, dp, canvasBox, false, w, h, dpi, compositeDepth, budget)
		if raster == nil {
			return
		}
	}
	source := spec.StBox{Width: w, Height: h}
	if cropToInk {
		ink := compositeInk(raster)
		if ink.Empty() {
			return
		}
		if resampled, croppedSource, ok := p.resampleCompositeUnitSource(unit, dp, ink, w, h, dpi,
			object.Boundary, outputDPI, compositeDepth, budget); ok {
			raster, source = resampled, croppedSource
		} else {
			source = inkBoxMM(ink, dpi)
			raster = cropImage(raster, int(ink.X0), int(ink.Y0), int(ink.X1), int(ink.Y1))
		}
	}

	if p.placeCompositeImage(ctx, object, raster, canvasBox, tight, w, h, parentCTM, parentClip, budget) && semanticGroup {
		if items, ok := copyCompositeVectorItems(unit.Content.Items, nil, 0); ok {
			p.drawCompositeSemanticText(ctx, object, items, dp, pb, w, h, source, budget)
		}
	}
}

func inkBoxMM(ink geom.Rect, dpi float64) spec.StBox {
	step := 25.4 / dpi
	return spec.StBox{X: ink.X0 * step, Y: ink.Y0 * step, Width: ink.W() * step, Height: ink.H() * step}
}

// resampleCompositeUnitSource 按首遍量到的可见范围重画一遍复合单元，返回裁到
// 可见范围的离屏图及其覆盖的单元区域（OFD 左上原点），供文字与链接共用映射。
//
// 离屏 DPI 由「输出 DPI × Boundary 宽 ÷ 单元宽」推得，前提是单元内容铺满整个
// 单元坐标系。生产方经常不满足：一枚 30×20mm 的发票监制章被放进声明为整张 A4
// 的 CompositeGraphicUnit 里，于是这个前提不成立，DPI 塌到四十左右，章在离屏画布
// 上只有五十像素宽，再拉伸到输出分辨率就是一团糊——同一枚章直接画在页面上则完全
// 清晰，差别只在写法。
//
// 这里用首遍栅格化实测的可见范围替代声明尺寸：画布收缩到该范围（离屏像素同时
// 大幅下降），DPI 相应提高，使可见内容在页面上正好达到输出分辨率。首遍量到的范围
// 来自真实绘制结果，因此带旋转 CTM、带描边的单元同样适用——compositelayout.InkRect 对
// 这些情况直接放弃推断，正是它接不了的活。
//
// contentImageBounds 与 canvasBox 均从左上角量取，仅需按 DPI 换算像素与毫米。
func (p *Document) resampleCompositeUnitSource(unit *spec.CompositeGraphicUnit, dp *spec.DrawParam,
	ink geom.Rect, w, h, dpi float64, box spec.StBox, outDPI float64,
	compositeDepth int, budget *renderBudget) (image.Image, spec.StBox, bool) {
	canvasBounds, next, ok := compositelayout.Resample(ink, w, h, dpi, box, outDPI)
	if !ok {
		return nil, spec.StBox{}, false
	}
	canvasBox := spec.StBox{X: canvasBounds.X0, Y: canvasBounds.Y0, Width: canvasBounds.W(), Height: canvasBounds.H()}
	// 预算按两遍合计计费：首遍已经扣过一次，这里再扣收缩后这一遍。
	if !budget.AllowOffscreenPixels(canvasBox.Width, canvasBox.Height, next) {
		return nil, spec.StBox{}, false
	}
	out := p.rasterizeCompositeUnit(unit, dp,
		canvasBox, true, w, h, next, compositeDepth, budget)
	// 裁到重画后的实际可见范围：调用方按整块 Boundary 贴图，多余的透明边会让
	// 内容整体缩小。
	finalInk := compositeInk(out)
	if finalInk.Empty() {
		return nil, spec.StBox{}, false
	}
	source := inkBoxMM(finalInk, next)
	source.X += canvasBounds.X0
	source.Y += canvasBounds.Y0
	return cropImage(out, int(finalInk.X0), int(finalInk.Y0), int(finalInk.X1), int(finalInk.Y1)), source, true
}

// placeCompositeImage 把已栅格化的复合单元内容按 CompositeObject 的 Boundary
// 贴回页面：计算放置矩阵、应用裁剪区与整体透明度，最后经
// RenderImage 绘制。放置矩阵不可用时放弃该复合图元，返回 false。
//
// canvasBox/tight 描述离屏画布覆盖单元画布的范围：tight 为真时画布只覆盖
// canvasBox 子区域，离屏图必须映射回该子区域对应的 Boundary 矩形，否则内容
// 会整体偏移。
func (p *Document) placeCompositeImage(ctx DrawContext, object spec.CompositeObject, img image.Image,
	canvasBox spec.StBox, tight bool, w, h float64,
	parentCTM *spec.CTM, parentClip *geom.Path, budget *renderBudget) bool {
	box := object.Boundary
	// 离屏画布收缩到内容包围盒后，离屏图只代表单元画布的 canvasBox 子区域，
	// 必须映射回该子区域对应的 Boundary 矩形，否则内容会整体偏移。
	drawBox := box
	if tight {
		drawBox = spec.StBox{
			X:      box.X + box.Width*canvasBox.X/w,
			Y:      box.Y + box.Height*canvasBox.Y/h,
			Width:  box.Width * canvasBox.Width / w,
			Height: box.Height * canvasBox.Height / h,
		}
	}
	// 顶层 CompositeObject 的 Boundary 已经定义了页面尺寸；其 CTM 是
	// 复合单元内容使用的内部变换，不能再次作为离屏图片的整体缩放。
	m := imagelayout.BoundaryMatrix(drawBox, float64(img.Bounds().Dx()), float64(img.Bounds().Dy()), parentCTM)
	if !finiteMatrix(m) {
		return false
	}
	// Clip 的 Area/Path 坐标经过自身 CTM 后位于页面坐标系。buildImageClip
	// 会依据 TransFlag 决定是否叠加 CompositeObject 的 CTM，避免在 false
	// 时重复缩放裁剪区域，同时保留 true 时的对象变换。
	clipCTM := spec.IdentityCTM()
	if object.CTM != nil {
		if !object.CTM.IsFinite() {
			return false
		}
		clipCTM = *object.CTM
	}
	if parentCTM != nil {
		clipCTM = *parentCTM.Multiply(&clipCTM)
		if !clipCTM.IsFinite() {
			return false
		}
	}
	clip := p.buildImageClip(object.Clips, box.X, box.Y, clipCTM)
	clip = intersectClips(clip, parentClip)
	clip = intersectClips(clip, graphicBoundaryClip(box, parentCTM))
	localClip := imagelayout.Clip(clip, m, img.Bounds().Dx(), img.Bounds().Dy())
	if localClip != nil && localClip.Empty() {
		return true
	}
	var ok bool
	img, ok = compositeImageWithClipAlpha(img, localClip, graphicOpacity(object.Alpha), budget)
	if !ok {
		return false
	}
	m = ctx.CurrentMatrix().Mul(m)
	if !finiteMatrix(m) {
		return false
	}
	ctx.RenderImage(img, m)
	return true
}

// renderSimpleCompositeVector 将常见的单路径复合图元保持为矢量绘制。
// 裁剪、图像、渐变、嵌套复合图元以及其他需要独立绘制表面的情况，
// 仍然交由下面的栅格化回退逻辑处理。
func (p *Document) renderSimpleCompositeVector(ctx DrawContext, object spec.CompositeObject, unit *spec.CompositeGraphicUnit, dp *spec.DrawParam, pb spec.StBox, parentCTM *spec.CTM, parentClip *geom.Path) bool {
	if parentCTM != nil || parentClip != nil {
		return false
	}
	path, source := compositelayout.SingleFillPath(unit)
	if path == nil || source.Width == 0 {
		return false
	}
	// 与 compositeWithBudget 的兼容处理一致：声明尺寸不可信时保留完整内容
	// 坐标系，不能把单个小路径的墨迹包围盒拉伸铺满 Boundary。
	if extentW, extentH, ok := compositelayout.ContentExtent(object); ok &&
		(compositelayout.ExtentMismatch(unit.Width, extentW) || compositelayout.ExtentMismatch(unit.Height, extentH)) {
		source = spec.StBox{Width: extentW, Height: extentH}
	}

	matrix, ok := content.MapBox(source, object.Boundary)
	if !ok {
		return false
	}
	path.Transform(matrix)

	// Composite Alpha 表示复合图元整体透明度。当前情况只有一个纯色填充，
	// 合并到图元 Alpha，保留原始颜色指针供缓存复用。
	pathObject := *unit.Content.Items[0].Path
	pathObject.Alpha = compositeItemAlpha(pathObject.Alpha, object.Alpha)
	ctx.Push()
	defer ctx.Pop()
	// 该分支只处理纯填充路径，描边缩放不适用。
	p.updateCtPathStyle(ctx, &pathObject.CtPath, dp, 1)
	clip := p.graphicClip(object.CTGraphicUnit, nil, nil)
	if clipContainsRect(clip, path.Bounds()) {
		ctx.DrawPath(0, 0, path)
	} else {
		p.drawClippedPath(ctx, path, clip, pathObject)
	}
	return true
}

// renderCompositeVector 把纯矢量内容（文字、路径、嵌套块）的复合图元直接画进
// 页面矢量表面，使 PDF/SVG 保留真实文字与矢量轮廓，而不是烘焙成位图。
//
// y.ofd 的每个复合单元只有一行文字，火车票印章则是描边圆环加旋转文字并包在
// PageBlock 里。此前只有纯文字单元能走矢量分支，印章这类"路径+文字+块"的
// 内容全部走栅格化：离屏画布按声明尺寸分配，一枚 30mm 的章被放进 210mm 的
// 坐标系，DPI 塌到输出 DPI 的七分之一，缩放回页面就是一团糊。
//
// 位置映射与栅格化分支保持一致：单元画布 (0,0)-(w,h) 映射到 Boundary，因此
// 这里用同一矩阵变换页面上下文，再以完整单元坐标系绘制内容。图像与裁剪区
// 仍需独立绘制表面，交回栅格化回退。
func (p *Document) renderCompositeVector(ctx DrawContext, object spec.CompositeObject,
	unit *spec.CompositeGraphicUnit, dp *spec.DrawParam, pb spec.StBox,
	parentCTM *spec.CTM, parentClip *geom.Path, cropToInk bool, w, h float64, compositeDepth int, budget *renderBudget) bool {
	if unit == nil || len(unit.Content.Items) == 0 {
		return false
	}
	// 父级变换与父级裁剪、以及复合图元自身的裁剪，在矢量分支里需要单独还原；
	// 这些情况交回栅格化回退。
	if parentCTM != nil || parentClip != nil || object.Clips != nil {
		return false
	}
	// 表34的Alpha作用于复合对象整体；逐子对象乘Alpha会让重叠区域变深。
	// 后端没有透明度组时，交给离屏分支合成后只应用一次Alpha。
	if graphicOpacity(object.Alpha) < 255 {
		return false
	}
	// cropToInk 为真表示声明尺寸可信、内容铺满单元坐标系，栅格化分支会裁掉
	// 透明边后把可见面板拉伸铺满 Boundary（intro.ofd 依赖该行为）。矢量分支
	// 不做裁边缩放，直接按单元坐标系映射，这里交回栅格化保持原语义。
	if cropToInk {
		return false
	}
	items, ok := copyCompositeVectorItems(unit.Content.Items, nil, 0)
	if !ok {
		return false
	}

	box := object.Boundary
	matrix, valid := content.MapBox(spec.StBox{Width: w, Height: h}, spec.StBox{
		X: box.X, Y: box.Y, Width: box.Width, Height: box.Height,
	})
	if !valid {
		return false
	}
	ctx.Push()
	defer ctx.Pop()
	ctx.Transform(matrix)
	// 与离屏画布一致，矢量组的内容也不能溢出单元范围（表50）。
	p.drawItemsWithTransform(ctx, items, dp, spec.StBox{Width: w, Height: h}, nil, geom.Rectangle(w, h), compositeDepth+1, budget)
	return true
}

// copyCompositeVectorItems 复制复合单元里可矢量绘制的内容，供矢量分支直接
// 绘制，避免就地修改文档模型。图像、嵌套复合图元以及非法/不可见图元无法可靠
// 地并入父级绘制表面，返回 ok=false 交回栅格化。多图元透明度组不能逐图元
// 分摊Alpha；直接绘制与语义层调用均传nil，保留子图元自身透明度。
func copyCompositeVectorItems(items []spec.PageItem, alpha *uint8, depth int) ([]spec.PageItem, bool) {
	if depth > maxCompositeDepth {
		return nil, false
	}
	out := make([]spec.PageItem, 0, len(items))
	for _, item := range items {
		switch item.Kind {
		case spec.PageItemText:
			if item.Text == nil {
				return nil, false
			}
			text := *item.Text
			if !text.VisibleValue() || !text.CTM.IsFinite() || !text.Boundary.IsFinite() {
				return nil, false
			}
			text.Alpha = compositeItemAlpha(text.Alpha, alpha)
			out = append(out, spec.PageItem{Kind: spec.PageItemText, Text: &text})
		case spec.PageItemPath:
			if item.Path == nil {
				return nil, false
			}
			pathObject := *item.Path
			if !pathObject.VisibleValue() || !pathObject.CTM.IsFinite() || !pathObject.Boundary.IsFinite() {
				return nil, false
			}
			pathObject.Alpha = compositeItemAlpha(pathObject.Alpha, alpha)
			out = append(out, spec.PageItem{Kind: spec.PageItemPath, Path: &pathObject})
		case spec.PageItemBlock:
			if item.Block == nil {
				return nil, false
			}
			sub, ok := copyCompositeVectorItems(item.Block.Items, alpha, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, spec.PageItem{Kind: spec.PageItemBlock, Block: &spec.PageBlock{
				CTPageBlock: spec.CTPageBlock{Items: sub},
			}})
		default:
			return nil, false
		}
	}
	return out, true
}

// compositeItemAlpha 合并父子图元透明度，不复制颜色或修改资源模型。
func compositeItemAlpha(child, parent *uint8) *uint8 {
	if parent == nil {
		return child
	}
	alpha := uint8(uint16(graphicOpacity(child)) * uint16(*parent) / 255)
	return &alpha
}

// contentImageBounds 返回离屏复合单元中非透明内容的像素包围盒。
func contentImageBounds(img image.Image) (x0, y0, x1, y1 float64) {
	return imageops.ContentBounds(img)
}

func cropImage(img image.Image, x0, y0, x1, y1 int) image.Image {
	return imageops.Crop(img, x0, y0, x1, y1)
}

// applyImageAlpha 将整张图片的透明度统一乘以 alpha。
func applyImageAlpha(img image.Image, alpha uint8) image.Image {
	return imageops.ApplyAlpha(img, alpha)
}
