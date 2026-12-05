package text

import (
	"unicode/utf8"

	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/text/width"
)

// BuildSpan 按源坐标构造近似文字片段，不读取字体度量。定位遵循
// GB/T 33190—2016 §8.1.5、§11.3 表46；缺省字宽按 EM 估算，
// 仅供纯文本聚行和片段衔接，不用于绘制、搜索字符框或文档比较。
func BuildSpan(object spec.TextObject, code spec.TextCode, codePosition int) Layout {
	if !DirectionsZero(object) || len(object.CGTransform) != 0 ||
		(object.CTM != nil && (object.CTM[0] < 0 || object.CTM[1] != 0 || object.CTM[2] != 0 || object.CTM[3] < 0)) {
		layout := Build(nil, object, code, codePosition)
		layout.WidthEstimated = true
		return layout
	}
	for _, dy := range code.DeltaY {
		if dy != 0 {
			layout := Build(nil, object, code, codePosition)
			layout.WidthEstimated = true
			return layout
		}
	}
	height := object.Size
	if height <= 0 {
		height = object.Boundary.Height
	}
	x, y, sx, sy := code.X, code.Y, 1.0, 1.0
	if object.CTM != nil {
		x, y = object.CTM.Transform(x, y)
		sx, sy = object.CTM[0], object.CTM[3]
	}
	var spanWidth float64
	index := 0
	count := utf8.RuneCountInString(code.Value)
	for _, value := range code.Value {
		advance := estimatedAdvance(value, object.Size) * HScale(object)
		if index < count-1 && index < len(code.DeltaX) {
			advance = code.DeltaX[index]
		}
		spanWidth += advance
		index++
	}
	spanWidth *= sx
	estimated := true
	if len(object.TextCode) == 1 && len(code.DeltaX) == 0 &&
		len(code.DeltaY) == 0 && object.Boundary.Width > 0 {
		// 单个片段沿用对象声明宽度，保留颜色拆分对象间的几何衔接。
		spanWidth, estimated = object.Boundary.Width, false
	}
	return Layout{
		Text: code.Value, X: object.Boundary.X + x, Y: object.Boundary.Y + y - height*sy,
		Width: spanWidth, WidthEstimated: estimated, Height: height * sy, Size: object.Size * sy,
		Font: uint64(object.Font), Bold: object.Weight >= 650, Italic: object.Italic,
	}
}

func estimatedAdvance(value rune, size float64) float64 {
	kind := width.LookupRune(value).Kind()
	if kind == width.EastAsianWide || kind == width.EastAsianFullwidth {
		return size
	}
	return size * 0.5
}
