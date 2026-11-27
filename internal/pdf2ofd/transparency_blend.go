package pdf2ofd

import (
	"math"

	"github.com/zc310/ofd/pkg/creator"
)

// pdfBlendDiagnostic 随图形状态保存来源；同一次 gs 的多次绘制只报告一次。
type pdfBlendDiagnostic struct {
	source   Diagnostic
	reported bool
}

// darkenKeepsSource 只接受显式的纯黑 RGB 填充或描边，不推断图片和复杂颜色。
// ISO 32000-1 11.3.5 表 136：Darken(Cb, 0)=0，因此任意背景及源 alpha 下
// 均等价于 Normal。颜色 alpha 继续使用 GB/T 33190—2016 8.3.2 表 26 表达。
// 半透明填充与描边组合仍需合成，避免 OFD 分别绘制时在重叠区重复叠色。
func darkenKeepsSource(item creator.Item) bool {
	black := func(c *creator.Color) bool {
		return c != nil && c.R == 0 && c.G == 0 && c.B == 0 &&
			len(c.Components) == 0 && c.ColorSpace == 0 && c.Index == nil &&
			c.Axial == nil && c.Radial == nil && c.Gouraud == nil &&
			c.LaGouraud == nil && c.Pattern == nil
	}
	opaque := func(c *creator.Color) bool {
		return c != nil && (c.Alpha == nil || *c.Alpha == 255)
	}
	switch v := item.(type) {
	case creator.Path:
		return v.DrawParam == "" && (v.Fill || v.Stroke) &&
			(!v.Fill || !v.Stroke || ((v.Alpha == nil || *v.Alpha == 255) && opaque(v.FillColor) && opaque(v.StrokeColor))) &&
			(!v.Fill || black(v.FillColor)) && (!v.Stroke || black(v.StrokeColor))
	case creator.Text:
		fill := v.Fill == nil || *v.Fill
		return v.DrawParam == "" && (fill || v.Stroke) &&
			(!fill || !v.Stroke || (opaque(v.FillColor) && opaque(v.StrokeColor))) &&
			(!fill || black(v.FillColor)) && (!v.Stroke || black(v.StrokeColor))
	}
	return false
}

func (p *pdfInterpreter) reportDarkenBlend() {
	d := p.state.blendDiagnostic
	if p.state.blendMode != "Darken" || d == nil || d.reported {
		return
	}
	d.reported = true
	previous := p.source
	p.source = d.source
	p.report("graphics.blend", "混合模式 Darken 以 300dpi 在 RGB 空间局部合成")
	p.source = previous
}

// 按 PDF 32000 在工作 RGB 空间计算可分离与不可分离混合函数；
// 不透明度由调用方独立处理，不参与颜色函数计算。
func supportedPDFBlend(mode string) bool {
	switch mode {
	case "", "Normal", "Compatible", "Multiply", "Screen", "Overlay", "Darken", "Lighten", "ColorDodge", "ColorBurn", "HardLight", "SoftLight", "Difference", "Exclusion", "Hue", "Saturation", "Color", "Luminosity":
		return true
	}
	return false
}

func pdfBlendColor(mode string, b, s [3]float64) [3]float64 {
	switch mode {
	case "Hue":
		return blendSetLum(blendSetSat(s, blendSat(b)), blendLum(b))
	case "Saturation":
		return blendSetLum(blendSetSat(b, blendSat(s)), blendLum(b))
	case "Color":
		return blendSetLum(s, blendLum(b))
	case "Luminosity":
		return blendSetLum(b, blendLum(s))
	}
	var result [3]float64
	for i := range result {
		x, y := b[i], s[i]
		switch mode {
		case "Multiply":
			result[i] = x * y
		case "Screen":
			result[i] = x + y - x*y
		case "Overlay":
			result[i] = blendHardLight(y, x)
		case "Darken":
			result[i] = math.Min(x, y)
		case "Lighten":
			result[i] = math.Max(x, y)
		case "ColorDodge":
			if x == 0 {
				result[i] = 0
			} else if y == 1 {
				result[i] = 1
			} else {
				result[i] = math.Min(1, x/(1-y))
			}
		case "ColorBurn":
			if x == 1 {
				result[i] = 1
			} else if y != 0 {
				result[i] = 1 - math.Min(1, (1-x)/y)
			}
		case "HardLight":
			result[i] = blendHardLight(x, y)
		case "SoftLight":
			if y <= .5 {
				result[i] = x - (1-2*y)*x*(1-x)
			} else {
				d := math.Sqrt(x)
				if x <= .25 {
					d = ((16*x-12)*x + 4) * x
				}
				result[i] = x + (2*y-1)*(d-x)
			}
		case "Difference":
			result[i] = math.Abs(x - y)
		case "Exclusion":
			result[i] = x + y - 2*x*y
		default:
			result[i] = y
		}
	}
	return result
}

func blendHardLight(b, s float64) float64 {
	if s <= .5 {
		return 2 * b * s
	}
	return 1 - 2*(1-b)*(1-s)
}

func blendLum(c [3]float64) float64 { return .3*c[0] + .59*c[1] + .11*c[2] }
func blendSat(c [3]float64) float64 {
	return math.Max(c[0], math.Max(c[1], c[2])) - math.Min(c[0], math.Min(c[1], c[2]))
}

func blendSetLum(c [3]float64, lum float64) [3]float64 {
	d := lum - blendLum(c)
	for i := range c {
		c[i] += d
	}
	l := blendLum(c)
	n, x := math.Min(c[0], math.Min(c[1], c[2])), math.Max(c[0], math.Max(c[1], c[2]))
	if n < 0 {
		for i := range c {
			c[i] = l + (c[i]-l)*l/(l-n)
		}
	}
	if x > 1 {
		for i := range c {
			c[i] = l + (c[i]-l)*(1-l)/(x-l)
		}
	}
	return c
}

func blendSetSat(c [3]float64, sat float64) [3]float64 {
	indices := [3]int{0, 1, 2}
	if c[indices[0]] > c[indices[1]] {
		indices[0], indices[1] = indices[1], indices[0]
	}
	if c[indices[1]] > c[indices[2]] {
		indices[1], indices[2] = indices[2], indices[1]
	}
	if c[indices[0]] > c[indices[1]] {
		indices[0], indices[1] = indices[1], indices[0]
	}
	lo, mid, hi := indices[0], indices[1], indices[2]
	if c[hi] > c[lo] {
		c[mid] = (c[mid] - c[lo]) * sat / (c[hi] - c[lo])
		c[hi] = sat
	} else {
		c[mid], c[hi] = 0, 0
	}
	c[lo] = 0
	return c
}
