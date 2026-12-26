package canvas

import (
	"github.com/zc310/ofd/internal/render/backends/canvasconv"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// RenderClippedPath 按 GB/T 33190—2016 §8.4、§9.2 保留原填充规则，
// 直接扫描曲线并乘裁剪覆盖率，避免先整理 EvenOdd 轮廓再求几何交集。
func (r *adaptiveRasterizer) RenderClippedPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix, clip *canvas.Path) {
	r.clearIfNeeded()
	if path == nil || path.Empty() || clip == nil || clip.Empty() || canvas.Equal(matrix.Det(), 0) {
		return
	}
	style = canvasconv.MinimumStrokeStyle(style, matrix, geom.Resolution(r.resolution))
	// 矩形常用于无缝平铺底纹，边缘与裁剪重合时分别量化再相乘会出现接缝。
	// 保留矩形的精确几何交集；曲线和文字轮廓仍走覆盖率快路径。
	if _, ok := r.fastTarget(); !ok || style.Fill.IsPattern() || style.Stroke.IsPattern() || path.IsAxisAlignedRect() {
		canvas.NewContext(r.Rasterizer).RenderClippedPath(path, style, matrix, clip)
		return
	}
	clipped := newRasterTextClip(r, clip.Copy().Transform(matrix))
	clipped.sharedMask = &r.pathMask
	if style.HasFill() {
		fillStyle := style
		fillStyle.Stroke = canvas.Paint{}
		clipped.RenderPath(closedRasterFill(path), fillStyle, matrix)
	}
	if style.HasStroke() {
		stroke := path
		if style.IsDashed() {
			offset, dashes := canvas.ScaleDash(style.StrokeWidth, style.DashOffset, style.Dashes)
			stroke = stroke.Dash(offset, dashes...)
		}
		stroke = stroke.Stroke(style.StrokeWidth, style.StrokeCapper, style.StrokeJoiner, canvas.PixelTolerance/r.resolution.DPMM())
		style.Fill, style.Stroke, style.FillRule = style.Stroke, canvas.Paint{}, canvas.NonZero
		clipped.RenderPath(stroke, style, matrix)
	}
}

// 填充隐式闭合所有子路径；只在存在未闭合子路径时分配副本。
func closedRasterFill(path *canvas.Path) *canvas.Path {
	parts := path.Split()
	closed := true
	for _, part := range parts {
		closed = closed && part.Closed()
	}
	if closed {
		return path
	}
	var result *canvas.Path
	for _, part := range parts {
		result = result.Append(part.Copy())
		result.Close()
	}
	return result
}
