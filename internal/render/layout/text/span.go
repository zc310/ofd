package text

import (
	"math"
	"unicode/utf8"

	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/text/width"
)

// BuildSpan 按源坐标构造近似文字片段，不读取字体度量。定位遵循
// GB/T 33190—2016 §8.1.5、§11.3 表46；缺省字宽按 EM 估算，
// 仅供纯文本聚行和片段衔接，不用于绘制、搜索字符框或文档比较。
func BuildSpan(object spec.TextObject, code spec.TextCode, codePosition int) Layout {
	count := 0
	if len(code.DeltaY) != 0 || len(object.CGTransform) != 0 {
		count = utf8.RuneCountInString(code.Value)
	}
	angle := CharDirection(object)
	if object.CTM != nil {
		angle += object.CTM.RotationAngleDegrees()
	}
	directional := object.ReadDirection != 0 || math.Abs(angle) > 1
	if !directional {
		// 表46的增量只用于相邻字符；生产方追加在末尾的换行增量不参与定位。
		// 非一对一的字形定位和真正跨行的片段仍使用完整坐标计算。
		characterLayout := object.CTM != nil && object.CTM[1] != 0
		for _, transform := range object.CGTransform {
			glyphCount := len(transform.Glyphs)
			if transform.GlyphCount > 0 {
				glyphCount = min(glyphCount, transform.GlyphCount)
			}
			characterLayout = characterLayout || max(1, transform.CodeCount) != glyphCount
		}
		for _, dy := range code.DeltaY[:min(len(code.DeltaY), max(0, count-1))] {
			characterLayout = characterLayout || dy != 0
		}
		if characterLayout {
			layout := Build(nil, object, code, codePosition)
			layout.WidthEstimated = true
			return layout
		}
	}
	if directional || len(object.CGTransform) != 0 || len(code.DeltaY) != 0 ||
		(object.CTM != nil && (object.CTM[0] < 0 || object.CTM[1] != 0 || object.CTM[2] != 0 || object.CTM[3] < 0)) {
		if !directional && count == 0 {
			count = utf8.RuneCountInString(code.Value)
		}
		return flatSpan(object, code, count, directional)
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
	// 单个片段沿用对象声明宽度，不扫描文字估算随后会被覆盖的宽度。
	spanWidth, estimated := object.Boundary.Width, false
	if len(object.TextCode) != 1 || len(code.DeltaY) != 0 || !(object.Boundary.Width > 0) {
		spanWidth, estimated = 0, true
		count = utf8.RuneCountInString(code.Value)
		index := 0
		for _, value := range code.Value {
			if index < count-1 && index < len(code.DeltaX) {
				spanWidth += code.DeltaX[index]
			} else {
				spanWidth += estimatedAdvance(value, object.Size) * HScale(object)
			}
			index++
		}
		spanWidth *= sx
	}
	return Layout{
		Text: code.Value, X: object.Boundary.X + x, Y: object.Boundary.Y + y - height*sy,
		Width: spanWidth, WidthEstimated: estimated, Height: height * sy, Size: object.Size * sy,
		Font: uint64(object.Font), Bold: object.Weight >= 650, Italic: object.Italic,
	}
}

// flatSpan 聚合原无字体布局的行框，不保存逐字符数组，保留其锚点和宽度。
func flatSpan(object spec.TextObject, code spec.TextCode, count int, directional bool) Layout {
	height := object.Size
	if height <= 0 {
		height = object.Boundary.Height
	}
	x, y, sx, sy := code.X, code.Y, 1.0, 1.0
	if object.CTM != nil {
		x, y = object.CTM.Transform(x, y)
		sx, sy = math.Hypot(object.CTM[0], object.CTM[1]), object.CTM.YScale()
	}
	layout := Layout{
		Text: code.Value, X: object.Boundary.X + x, Y: object.Boundary.Y + y - height*sy,
		Width: object.Boundary.Width, WidthEstimated: true, Height: height * sy,
		Size: object.Size * sy, Font: uint64(object.Font),
		ReadDirection: object.ReadDirection, CharDirection: object.CharDirection,
		Bold: object.Weight >= 650, Italic: object.Italic,
	}
	if directional || count == 0 {
		return layout
	}
	width := object.Boundary.Width / float64(count)
	if sx > 0 {
		width /= sx
	}
	posX, posY, right := code.X, code.Y, layout.X
	for index := range count {
		x := posX
		if object.CTM != nil {
			x, _ = object.CTM.Transform(posX, posY)
		}
		right = math.Max(right, object.Boundary.X+x+width*HScale(object)*sx)
		dx, dy := Advance(width, object, code, index)
		posX, posY = posX+dx, posY+dy
	}
	layout.Width = right - layout.X
	return layout
}

func estimatedAdvance(value rune, size float64) float64 {
	kind := width.LookupRune(value).Kind()
	if kind == width.EastAsianWide || kind == width.EastAsianFullwidth {
		return size
	}
	return size * 0.5
}
