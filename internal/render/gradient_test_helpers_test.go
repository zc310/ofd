package render

import (
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/rasterizer"
	"github.com/zc310/ofd/pkg/spec"
)

// testGradientStops 生成显式指定 0、1 位置的双色色标。
func testGradientStops(start, end color.RGBA) []spec.Segment {
	return []spec.Segment{
		{Position: 0, PositionSet: true, Color: basicMeshColor(start)},
		{Position: 1, PositionSet: true, Color: basicMeshColor(end)},
	}
}

// testAxialShading 生成覆盖 start 到 end 的双色轴向渐变。
func testAxialShading(start, end spec.StPos, extend int, startColor, endColor color.RGBA) *spec.CTAxialShd {
	return &spec.CTAxialShd{
		StartPoint: start,
		EndPoint:   end,
		Extend:     extend,
		Segment:    testGradientStops(startColor, endColor),
	}
}

// testAxialColor 把 testAxialShading 包装成填充或描边颜色。
func testAxialColor(start, end spec.StPos, extend int, startColor, endColor color.RGBA) *spec.CTColor {
	return &spec.CTColor{AxialShd: testAxialShading(start, end, extend, startColor, endColor)}
}

// testRadialShading 生成覆盖 startRadius 到 endRadius 的双色径向渐变。
func testRadialShading(start, end spec.StPos, startRadius, endRadius float64, extend int, startColor, endColor color.RGBA) *spec.CTRadialShd {
	return &spec.CTRadialShd{
		StartPoint:  start,
		StartRadius: startRadius,
		EndPoint:    end,
		EndRadius:   endRadius,
		Extend:      extend,
		Segment:     testGradientStops(startColor, endColor),
	}
}

// testTriangleMesh 返回三控制点的 Gouraud 网格。
func testTriangleMesh() []spec.GouraudPoint {
	return []spec.GouraudPoint{
		{X: 0, Y: 0, Color: basicMeshColor(color.RGBA{R: 255, A: 255})},
		{X: 10, Y: 0, Color: basicMeshColor(color.RGBA{G: 255, A: 255})},
		{X: 0, Y: 10, Color: basicMeshColor(color.RGBA{B: 255, A: 255})},
	}
}

// testFourPointMesh 返回覆盖 10×10 区域的四控制点 Gouraud 网格。
func testFourPointMesh() []spec.GouraudPoint {
	return []spec.GouraudPoint{
		{X: 0, Y: 0, EdgeFlag: 1, Color: basicMeshColor(color.RGBA{R: 255, A: 255})},
		{X: 10, Y: 0, EdgeFlag: 2, Color: basicMeshColor(color.RGBA{G: 255, A: 255})},
		{X: 0, Y: 10, EdgeFlag: 2, Color: basicMeshColor(color.RGBA{B: 255, A: 255})},
		{X: 10, Y: 10, EdgeFlag: 2, Color: basicMeshColor(color.RGBA{R: 255, B: 255, A: 255})},
	}
}

// testRectPath 生成以原点为左上角的矩形路径。
func testRectPath(width, height float64) spec.PathData {
	return spec.PathData{
		{Type: spec.MoveTo, Points: []spec.StPos{{X: 0, Y: 0}}},
		{Type: spec.LineTo, Points: []spec.StPos{{X: width, Y: 0}}},
		{Type: spec.LineTo, Points: []spec.StPos{{X: width, Y: height}}},
		{Type: spec.LineTo, Points: []spec.StPos{{X: 0, Y: height}}},
		{Type: spec.Close},
	}
}

// testRasterizePath 按指定 DPI 将路径对象栅格化，供像素断言使用。
func testRasterizePath(t *testing.T, object spec.PathObject, width, height, dpi float64) *image.RGBA {
	t.Helper()
	c := canvas.New(width, height)
	ctx := canvas.NewContext(c)
	var document Document
	document.Path(newCanvasBackend(ctx), object, nil, spec.StBox{Width: width, Height: height})
	return rasterizer.Draw(c, canvas.DPI(dpi), canvas.DefaultColorSpace)
}
