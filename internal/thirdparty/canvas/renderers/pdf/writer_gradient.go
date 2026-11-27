package pdf

import (
	"bytes"
	"fmt"
	"image/color"
	"reflect"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// pdfPatternKey 是渐变 pattern 的去重键：只由渐变类型、几何、色标和变换矩阵
// 决定，全部为可比较值类型，避免每次填充都对嵌套 pdfDict 做 reflect.DeepEqual。
type pdfPatternKey struct {
	kind   int
	geom   [6]float64
	matrix [6]float64
	extend [2]bool
	stops  [8]canvas.Stop
	nStops int
}

// pdfPatternKeyOf 从渐变和矩阵构造去重键；色标过多等无法用定长键表示时返回 false。
func pdfPatternKeyOf(gradient canvas.Gradient, m canvas.Matrix) (pdfPatternKey, bool) {
	key := pdfPatternKey{
		matrix: [6]float64{m[0][0], m[1][0], m[0][1], m[1][1], m[0][2], m[1][2]},
	}
	var grad canvas.Grad
	switch g := gradient.(type) {
	case *canvas.LinearGradient:
		key.kind = 2
		key.geom = [6]float64{g.Start.X, g.Start.Y, g.End.X, g.End.Y, 0, 0}
		key.extend = g.Extend
		grad = g.Grad
	case *canvas.RadialGradient:
		key.kind = 3
		key.geom = [6]float64{g.C0.X, g.C0.Y, g.R0, g.C1.X, g.C1.Y, g.R1}
		key.extend = g.Extend
		grad = g.Grad
	default:
		return pdfPatternKey{}, false
	}
	if len(grad) > len(key.stops) {
		return pdfPatternKey{}, false
	}
	key.nStops = len(grad)
	copy(key.stops[:], grad)
	return key, true
}

func (w *pdfPageWriter) getPattern(gradient canvas.Gradient, m canvas.Matrix) pdfName {
	// TODO: support patterns/gradients with alpha channel
	key, keyed := pdfPatternKeyOf(gradient, m)
	if keyed {
		if name, ok := w.patterns[key]; ok {
			return name
		}
	}

	shading := pdfDict{
		"ColorSpace": pdfName("DeviceRGB"),
	}
	if g, ok := gradient.(*canvas.LinearGradient); ok {
		shading["ShadingType"] = 2
		shading["Coords"] = pdfArray{g.Start.X * ptPerMm, g.Start.Y * ptPerMm, g.End.X * ptPerMm, g.End.Y * ptPerMm}
		shading["Function"] = w.pdf.gradientFunction(g.Grad)
		shading["Extend"] = pdfArray{g.Extend[0], g.Extend[1]}
	} else if g, ok := gradient.(*canvas.RadialGradient); ok {
		shading["ShadingType"] = 3
		shading["Coords"] = pdfArray{g.C0.X * ptPerMm, g.C0.Y * ptPerMm, g.R0 * ptPerMm, g.C1.X * ptPerMm, g.C1.Y * ptPerMm, g.R1 * ptPerMm}
		shading["Function"] = w.pdf.gradientFunction(g.Grad)
		shading["Extend"] = pdfArray{g.Extend[0], g.Extend[1]}
	}
	pattern := pdfDict{
		"PatternType": 2,
		"Shading":     shading,
		"Matrix":      pdfArray{m[0][0], m[1][0], m[0][1], m[1][1], m[0][2] * ptPerMm, m[1][2] * ptPerMm},
	}

	if _, ok := w.resources["Pattern"]; !ok {
		w.resources["Pattern"] = pdfDict{}
	}
	if !keyed {
		// 无法构造定长键时退回内容比较，保证去重语义不变。
		for name, pat := range w.resources["Pattern"].(pdfDict) {
			if reflect.DeepEqual(pat, pattern) {
				return name
			}
		}
	}
	name := pdfName(fmt.Sprintf("P%d", len(w.resources["Pattern"].(pdfDict))))
	w.resources["Pattern"].(pdfDict)[name] = pattern
	if keyed {
		w.patterns[key] = name
	}
	return name
}

const (
	maxGradientFunctions     = 256
	maxGradientFunctionBytes = 1 << 20
)

// gradientFunction deduplicates the exact serialized PDF function dictionary,
// without quantizing coordinates or stops. Each Pattern retains its own Matrix,
// Coords and Extend; object references never escape the current document.
func (w *pdfWriter) gradientFunction(grad canvas.Grad) pdfRef {
	function := patternGradFunction(grad)

	var (
		encoded    bytes.Buffer
		serializer pdfWriter
	)

	serializer.w = &encoded
	serializer.writeVal(function)

	key := encoded.String()
	if ref, ok := w.gradientFunctions[key]; ok {
		return ref
	}

	ref := w.writeObject(function)
	// Bound both entry count and retained key bytes. Eviction does not invalidate
	// serialized objects. Oversized functions are written without retention.
	if len(key) <= maxGradientFunctionBytes {
		if w.gradientFunctions == nil || len(w.gradientFunctions) >= maxGradientFunctions ||
			w.gradientFunctionBytes > maxGradientFunctionBytes-len(key) {
			w.gradientFunctions = make(map[string]pdfRef)
			w.gradientFunctionBytes = 0
		}

		w.gradientFunctions[key] = ref
		w.gradientFunctionBytes += len(key)
	}

	return ref
}

func patternGradFunction(grad canvas.Grad) pdfDict {
	if len(grad) < 2 {
		return pdfDict{}
	}

	fs := pdfArray{}
	bounds := pdfArray{}
	encode := pdfArray{}
	for i := 0; i < len(grad)-1; i++ {
		fs = append(fs, patternStopFunction(grad[i], grad[i+1]))
		if i != 0 {
			bounds = append(bounds, grad[i].Offset)
		}
		encode = append(encode, 0, 1)
	}
	if len(fs) == 1 {
		f := fs[0].(pdfDict)
		f["Domain"] = pdfArray{grad[0].Offset, grad[len(grad)-1].Offset}
		return f
	}
	return pdfDict{
		"FunctionType": 3,
		"Domain":       pdfArray{grad[0].Offset, grad[len(grad)-1].Offset},
		"Bounds":       bounds,
		"Encode":       encode,
		"Functions":    fs,
	}
}

func patternStopFunction(s0, s1 canvas.Stop) pdfDict {
	return pdfDict{
		"FunctionType": 2,
		"Domain":       pdfArray{0, 1},
		"N":            1,
		"C0":           unpremultiplyStop(s0.Color),
		"C1":           unpremultiplyStop(s1.Color),
	}
}

// unpremultiplyStop converts a premultiplied stop color into the straight RGB
// triple a Type 2 function expects.
func unpremultiplyStop(c color.RGBA) pdfArray {
	a := float64(c.A) / 255.0
	if a == 0.0 {
		return pdfArray{0.0, 0.0, 0.0}
	}
	return pdfArray{float64(c.R) / 255.0 / a, float64(c.G) / 255.0 / a, float64(c.B) / 255.0 / a}
}
