package composite

import (
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/pathbuild"
	"github.com/zc310/ofd/pkg/spec"
)

// SingleFillPath 构建单条纯色填充路径，返回单元坐标中的墨迹范围（毫米）。
// 返回 nil 表示需要通用绘制或实测墨迹。路径非 nil 但范围为空表示路径没有面积。
// 返回的路径由调用方独占，可直接变换到页面坐标。
func SingleFillPath(unit *spec.CompositeGraphicUnit) (*geom.Path, spec.StBox) {
	if unit == nil || unit.Thumbnail != 0 || unit.Substitution != 0 || len(unit.Content.Items) != 1 {
		return nil, spec.StBox{}
	}
	item := unit.Content.Items[0]
	obj := item.Path
	if item.Kind != spec.PageItemPath || obj == nil || !obj.VisibleValue() || !obj.CTM.IsFinite() ||
		obj.Clips != nil || !obj.Fill || obj.Stroke.Value(true) {
		return nil, spec.StBox{}
	}
	fill := obj.FillColor
	if fill == nil || fill.Value == nil || fill.Pattern != nil || fill.AxialShd != nil || fill.RadialShd != nil ||
		fill.GouraudShd != nil || fill.LaGourandShd != nil || fill.LaGouraudShd != nil {
		return nil, spec.StBox{}
	}

	path := pathbuild.Object(*obj, nil)
	b := path.Bounds()
	// GB/T 33190—2016 §8.4 表34：超出子图元 Boundary 的墨迹不能参与裁边及放大。
	// 沿用渲染器对缺省或零宽高 Boundary 的兼容处理。
	box := obj.Boundary
	if box.IsFinite() && box.Width > 0 && box.Height > 0 {
		clip := geom.Rectangle(box.Width, box.Height).Translate(box.X, box.Y)
		if !geom.ClipContainsRect(clip, b) {
			return nil, spec.StBox{}
		}
	}
	if b.Empty() || b.W() <= 0 || b.H() <= 0 ||
		!finiteFloat(b.X0) || !finiteFloat(b.Y0) || !finiteFloat(b.X1) || !finiteFloat(b.Y1) {
		return path, spec.StBox{}
	}
	return path, spec.StBox{X: b.X0, Y: b.Y0, Width: b.W(), Height: b.H()}
}
