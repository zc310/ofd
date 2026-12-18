package pdf2ofd

import (
	"bytes"
	"image"

	"github.com/zc310/ofd/pkg/spec"
)

// 将二值模板的水平连续像素转换为闭合路径，渐变仍由 OFD 矢量着色表示。
// 限制轮廓数量，避免恶意位图导致输出和内存无限增长。
func (p *pdfInterpreter) paintGradientImageMask(data []byte, ccitt bool) bool {
	paint := p.state.fillPaint
	if paint == nil || paint.shading == nil || (paint.shading.shadingType != 2 && paint.shading.shadingType != 3) ||
		p.state.softMask != nil || p.state.lumMask != nil || p.fillOpacity() != 1 || !isNormalBlendMode(p.state.blendMode) {
		return false
	}
	if p.shadingColor(paint.shading, 0, 0) == nil {
		return false
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width == 0 || height == 0 || p.control.consumeOperations(int64(width)*int64(height)) != nil {
		return false
	}
	const maxRuns = 100000
	type run struct{ x0, x1, y0, y1 int }
	type interval struct{ x0, x1 int }
	runs := make([]run, 0)
	active := make(map[interval]int)
	painted := func(x, y int) bool {
		r, _, _, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
		if ccitt {
			return r == 0
		}
		return a != 0
	}
	for y := range height {
		next := make(map[interval]int)
		for x := 0; x < width; {
			if !painted(x, y) {
				x++
				continue
			}
			start := x
			for x < width {
				if !painted(x, y) {
					break
				}
				x++
			}
			key := interval{start, x}
			if index, ok := active[key]; ok {
				runs[index].y1 = y + 1
				next[key] = index
			} else {
				runs = append(runs, run{start, x, y, y + 1})
				if len(runs) > maxRuns {
					return false
				}
				next[key] = len(runs) - 1
			}
		}
		active = next
	}
	originalPath := p.path
	defer func() { p.path = originalPath }()
	const batch = 512
	for start := 0; start < len(runs); start += batch {
		end := min(start+batch, len(runs))
		p.path = nil
		for _, r := range runs[start:end] {
			x0, x1 := float64(r.x0)/float64(width), float64(r.x1)/float64(width)
			y0, y1 := 1-float64(r.y1)/float64(height), 1-float64(r.y0)/float64(height)
			p.moveTo(x0, y0)
			p.lineTo(x1, y0)
			p.lineTo(x1, y1)
			p.lineTo(x0, y1)
			p.path = append(p.path, pdfPathCommand{op: "Z"})
		}
		commands := p.path
		if paint.shading.hasMeshBackground && !p.axialMaskInsideShading(paint.shading) {
			old := p.state.fill
			p.state.fill = paint.shading.meshBackground
			p.state.fillPaint = nil
			p.paintPath(false, true, spec.FillRuleNonZero)
			p.state.fill, p.state.fillPaint = old, paint
			p.path = commands
		}
		p.paintPath(false, true, spec.FillRuleNonZero)
	}
	return true
}

// 轴向渐变覆盖整个图像时无需先绘制背景；重复绘制会改变细密蒙版的边缘覆盖率。
func (p *pdfInterpreter) axialMaskInsideShading(shading *pdfShading) bool {
	if shading.shadingType != 2 || len(shading.coords) < 4 {
		return false
	}
	matrix := shading.matrix
	if !shading.pattern {
		matrix = multiplyPDFMatrix(p.state.ctm, matrix)
	}
	inverse, ok := invertAffineMatrix(matrix)
	if !ok {
		return false
	}
	x0, y0 := shading.coords[0], shading.coords[1]
	dx, dy := shading.coords[2]-x0, shading.coords[3]-y0
	length := dx*dx + dy*dy
	if length <= 0 {
		return false
	}
	for _, corner := range [][2]float64{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		x, y := transformPDFPoint(corner[0], corner[1], p.state.ctm)
		x, y = transformPDFPoint(x, y, inverse)
		t := ((x-x0)*dx + (y-y0)*dy) / length
		if t < -1e-9 || t > 1+1e-9 {
			return false
		}
	}
	return true
}
