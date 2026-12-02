package text

import (
	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/pkg/spec"
)

// Run 是同一原点绘制的文字串。SemanticOnly 只保留映射字形对应的源文字，
// 不参与可见轮廓；PDF 输出可用它补充复制与搜索所需的不可见文字。
type Run struct {
	Value        string
	X, Y         float64
	SemanticOnly bool
}

// WalkRuns 按正文绘制规则定位并合并一个 TextCode 的字形，保持原来的分段顺序。
// object.CGTransform 应已展开对象内的位置；调用方负责字体锁，输入均视为只读。
func WalkRuns(face Face, object spec.TextObject, code spec.TextCode, codePosition int, visit func(Run)) {
	if face == nil || visit == nil || code.Value == "" {
		return
	}
	if len(object.CGTransform) == 0 && DirectionsZero(object) {
		value := VisibleText(code.Value)
		if len(code.DeltaX) == 0 && len(code.DeltaY) == 0 {
			if value != "" {
				visit(Run{Value: value, X: code.X, Y: code.Y})
			}
			return
		}
		if value == code.Value && !fontrepair.ContainsGlyphRune(value) {
			walkPositionedText(face, object, code, visit)
			return
		}
	}
	glyphs := CodeGlyphs(face, []rune(code.Value), object.CGTransform, codePosition)
	if len(glyphs) == 0 {
		return
	}
	glyphDeltas := UsesGlyphDeltas(code, glyphs)
	posX, posY := code.X, code.Y
	var run, semanticRun []rune
	runX, runY := posX, posY
	semanticX, semanticY := posX, posY
	flushRun := func() {
		if len(run) > 0 {
			visit(Run{Value: string(run), X: runX, Y: runY})
			run = run[:0]
		}
	}
	flushSemanticRun := func() {
		if len(semanticRun) > 0 {
			visit(Run{Value: string(semanticRun), X: semanticX, Y: semanticY, SemanticOnly: true})
			semanticRun = semanticRun[:0]
		}
	}
	for i, glyph := range glyphs {
		if i > 0 {
			prevWidth := face.TextWidth(glyphs[i-1].Value)
			dx, dy := PositionedAdvance(prevWidth, object, code, glyphs[i-1], glyph, glyphDeltas)
			posX, posY = posX+dx, posY+dy
			if len(run) > 0 && (CharDirection(object) != 0 || NeedsRunBreak(object, dx, dy, prevWidth*HScale(object))) {
				flushRun()
			}
		}
		// 不可绘制字符仍消费定位增量，避免后续字形向前漂移。
		if !Renderable(glyph.Value) {
			continue
		}
		if fontrepair.ContainsGlyphRune(glyph.Value) {
			flushRun()
			visit(Run{Value: glyph.Value, X: posX, Y: posY})
			if glyph.Semantic != "" {
				if len(semanticRun) == 0 {
					semanticX, semanticY = posX, posY
				}
				semanticRun = append(semanticRun, []rune(glyph.Semantic)...)
			}
			continue
		}
		flushSemanticRun()
		if len(run) == 0 {
			runX, runY = posX, posY
		}
		run = append(run, []rune(glyph.Value)...)
	}
	flushSemanticRun()
	flushRun()
}

// 普通横排文字的每个码位恰好消费一个定位增量。直接按 UTF-8 边界切段，
// 复用源字符串，省去构造字形数组和重新拼接文字。
func walkPositionedText(face Face, object spec.TextObject, code spec.TextCode, visit func(Run)) {
	x, y := code.X, code.Y
	runX, runY := x, y
	start, previous, step := 0, 0, 0
	for boundary := range code.Value {
		if boundary == 0 {
			continue
		}
		width := face.TextWidth(code.Value[previous:boundary])
		dx, dy := Advance(width, object, code, step)
		x, y = x+dx, y+dy
		if NeedsRunBreak(object, dx, dy, width*HScale(object)) {
			visit(Run{Value: code.Value[start:boundary], X: runX, Y: runY})
			start, runX, runY = boundary, x, y
		}
		previous = boundary
		step++
	}
	visit(Run{Value: code.Value[start:], X: runX, Y: runY})
}
