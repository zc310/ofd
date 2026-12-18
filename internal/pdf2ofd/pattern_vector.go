package pdf2ofd

import (
	"math"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/pkg/spec"
)

// 平铺单元作为带 BBox 的 Form 执行，保留单元内的路径、文字与渐变。
// PDF Reference 1.7 §4.6.2：图块先按图案矩阵和步长定位，再与填充路径求交。
func (p *pdfInterpreter) emitVectorTiling(pattern *pdfTilingPattern, commands []pdfPathCommand, bounds [4]float64, rule string) bool {
	if p.parseDepth >= int(p.control.options.Limits.MaxDepth) {
		return false
	}
	xstep, ystep := math.Abs(pattern.xstep), math.Abs(pattern.ystep)
	box := pattern.bbox
	if xstep == 0 || ystep == 0 || box[2] <= box[0] || box[3] <= box[1] {
		return false
	}
	k := pdfPointToMillimeter
	m := pattern.matrix
	toPage := [6]float64{k * m[0], -k * m[1], k * m[2], -k * m[3], k * (m[4] - p.info.minX), k * (p.info.maxY - m[5])}
	inverse, ok := invertAffineMatrix(toPage)
	if !ok {
		return false
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, point := range [][2]float64{{bounds[0], bounds[1]}, {bounds[2], bounds[1]}, {bounds[0], bounds[3]}, {bounds[2], bounds[3]}} {
		x, y := transformPDFPoint(point[0], point[1], inverse)
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}
	firstX, lastX := math.Floor((minX-box[2])/xstep)+1, math.Ceil((maxX-box[0])/xstep)-1
	firstY, lastY := math.Floor((minY-box[3])/ystep)+1, math.Ceil((maxY-box[1])/ystep)-1
	countX, countY := lastX-firstX+1, lastY-firstY+1
	if math.IsNaN(countX) || math.IsNaN(countY) || countX <= 0 || countY <= 0 || countX > maxTilingPatternTiles || countY > maxTilingPatternTiles || countX*countY > maxTilingPatternTiles {
		return false
	}
	if math.Abs(firstX) > 1e9 || math.Abs(firstY) > 1e9 || math.Abs(lastX) > 1e9 || math.Abs(lastY) > 1e9 {
		return false
	}
	stream := &types.StreamDict{Dict: types.Dict{
		"BBox":      types.Array{types.Float(box[0]), types.Float(box[1]), types.Float(box[2]), types.Float(box[3])},
		"Resources": pattern.resources,
	}, Raw: pattern.content}
	parent := p.state
	parentBase := p.patternBase
	defer func() { p.state, p.patternBase = parent, parentBase }()
	for ix := int(firstX); ix <= int(lastX); ix++ {
		for iy := int(firstY); iy <= int(lastY); iy++ {
			if err := p.control.consumeOperations(1); err != nil {
				return true
			}
			translation := [6]float64{1, 0, 0, 1, float64(ix) * xstep, float64(iy) * ystep}
			tileMatrix := multiplyPDFMatrix(pattern.matrix, translation)
			p.state = parent
			p.state.ctm = tileMatrix
			p.state.fillPaint, p.state.strokePaint = nil, nil
			p.state.stroke = parent.fill
			p.state.strokeAlpha = parent.fillAlpha
			p.state.clips = append(append([]pdfClipRegion(nil), parent.clips...), pdfClipRegion{
				commands: closeSubpathsForFill(commands), evenOdd: rule == spec.FillRuleEvenOdd,
			})
			p.patternBase = &tileMatrix
			if err := p.paintFormXObject(stream, pattern.resources, p.parseDepth); err != nil {
				_ = p.control.fail(err)
				return true
			}
		}
	}
	return true
}
