package render

import (
	compositelayout "github.com/zc310/ofd/internal/render/layout/composite"
	"github.com/zc310/ofd/pkg/spec"
)

// 复用绘制分支的尺寸兼容与墨迹采样。§13 表50的单元坐标先映射到 Boundary；
// 对需要裁掉透明边的兼容文档，文字框和链接也必须使用同一裁边范围。
// 实际绘制及预算留在 render，content 只接收测量后的区域与逻辑画布尺寸。
func (p *Document) compositeContentSource(object spec.CompositeObject, unit *spec.CompositeGraphicUnit, dp *spec.DrawParam, depth int, budget *renderBudget) (spec.StBox, float64, float64, bool) {
	w, h := unit.Width, unit.Height
	if !object.Boundary.IsFinite() || !object.CTM.IsFinite() || w <= 0 || h <= 0 || !finiteFloat(w) || !finiteFloat(h) || object.Boundary.Width <= 0 || object.Boundary.Height <= 0 {
		return spec.StBox{}, 0, 0, false
	}
	// 带预览的资源以完整单元生成缩略图，语义映射不能裁去矢量内容透明边。
	if unit.Thumbnail != 0 || unit.Substitution != 0 {
		return spec.StBox{Width: w, Height: h}, w, h, true
	}
	if ew, eh, ok := compositelayout.ContentExtent(object); ok && (compositelayout.ExtentMismatch(w, ew) || compositelayout.ExtentMismatch(h, eh)) {
		return spec.StBox{Width: ew, Height: eh}, ew, eh, true
	}
	if path, ink := compositelayout.SingleFillPath(unit); path != nil {
		return ink, w, h, ink.Width > 0
	}
	if p.textOnly {
		// 纯文本按声明的单元坐标映射，不为兼容性墨迹裁边执行绘制。
		return spec.StBox{Width: w, Height: h}, w, h, true
	}
	dpi := min(1200, max(10, p.dpi.DPI()*object.Boundary.Width/w))
	if !budget.AllowOffscreenPixels(w, h, dpi) {
		return spec.StBox{}, 0, 0, false
	}
	raster := p.rasterizeCompositeUnit(unit, dp, spec.StBox{Width: w, Height: h}, false, w, h, dpi, depth, budget)
	ink := compositeInk(raster)
	if ink.Empty() {
		// 隐形热区或 OCR 文字可以没有可见墨迹，此时保留完整单元坐标。
		return spec.StBox{Width: w, Height: h}, w, h, true
	}
	if _, source, ok := p.resampleCompositeUnitSource(unit, dp, ink, w, h, dpi, object.Boundary, p.dpi.DPI(), depth, budget); ok {
		return source, w, h, true
	}
	return inkBoxMM(ink, dpi), w, h, true
}
