package text

import (
	"unicode"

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
			walkPositionedText(face, object, code, nil, visit)
			return
		}
	} else if len(object.CGTransform) == 1 && DirectionsZero(object) &&
		canWalkMappedText(face, code.Value, object.CGTransform[0], codePosition) {
		walkPositionedText(face, object, code, object.CGTransform[0].Glyphs, visit)
		return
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

// 仅在整个 TextCode 一字一形且 CodeGlyphs 会逐字选用原文时省去字形数组。
// CFF、组合符号及私有字形地址仍交给完整的字形选择流程。
func canWalkMappedText(face Face, value string, tr spec.CTCGTransform, position int) bool {
	if tr.CodePosition != position || tr.CodeCount != tr.GlyphCount || tr.GlyphCount != len(tr.Glyphs) || face.IsCFF() {
		return false
	}
	i := 0
	for _, r := range value {
		if i >= len(tr.Glyphs) || tr.Glyphs[i] < 0 || tr.Glyphs[i] > 0xffff ||
			!RenderableRune(r) || unicode.IsMark(r) || r >= fontrepair.GlyphRune(0) || !CanRenderRune(face, r) {
			return false
		}
		i++
	}
	return i == tr.CodeCount
}

// 普通横排文字的每个码位恰好消费一个定位增量。直接按 UTF-8 边界切段，
// 复用源字符串，省去构造字形数组和重新拼接文字。
func walkPositionedText(face Face, object spec.TextObject, code spec.TextCode, ids []int, visit func(Run)) {
	mapped, _ := face.(interface {
		MappedWidth(value string, id uint16) (float64, bool)
	})
	x, y := code.X, code.Y
	runX, runY := x, y
	start, previous, step := 0, 0, 0
	for boundary := range code.Value {
		if boundary == 0 {
			continue
		}
		// GB/T 33190—2016 §11.4 表48：Glyphs 为字形索引。仅在一字一形
		// 且当前字体确认映射一致时跳过宽度缓存和整形结果分配。
		value := code.Value[previous:boundary]
		var width float64
		var ok bool
		if mapped != nil && step < len(ids) {
			width, ok = mapped.MappedWidth(value, uint16(ids[step]))
		}
		if !ok {
			width = face.TextWidth(value)
		}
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
