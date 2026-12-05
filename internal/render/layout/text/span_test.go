package text

import (
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/spec"
)

func TestBuildSpanDoesNotAllocateCharactersForHorizontalText(t *testing.T) {
	code := spec.TextCode{Value: strings.Repeat("中文abc", 1000), X: 1, Y: 3}
	object := spec.TextObject{
		Boundary: spec.StBox{X: 10, Y: 20, Width: 50, Height: 5},
		CTM:      &spec.CTM{2, 0, 0, 3, 4, 5},
		Size:     3, TextCode: []spec.TextCode{code},
	}
	layout := BuildSpan(object, code, 0)
	if len(layout.Glyphs) != 0 || layout.Text != code.Value {
		t.Fatal("普通横排文字构造了字符数组或改变了源文字")
	}
	if layout.X != 16 || layout.Y != 25 || layout.Size != 9 || layout.Width != 50 {
		t.Fatalf("对象 CTM 或声明宽度错误：%+v", layout)
	}
}

func TestBuildSpanUsesExplicitDeltasAndEstimatesOnlyMissingWidth(t *testing.T) {
	code := spec.TextCode{Value: "甲a", DeltaX: spec.StArray[float64]{4}}
	object := spec.TextObject{Size: 2, TextCode: []spec.TextCode{code}}
	layout := BuildSpan(object, code, 0)
	if layout.Width != 5 || !layout.WidthEstimated || len(layout.Glyphs) != 0 {
		t.Fatalf("显式增量应保留，只估算最后一字宽度：%+v", layout)
	}
}

func TestBuildSpanKeepsDeclaredWidthForColoredTextWithDeltas(t *testing.T) {
	code := spec.TextCode{Value: "x ", DeltaX: spec.StArray[float64]{2.2228}}
	object := spec.TextObject{Boundary: spec.StBox{Width: 4.4457, Height: 4.2811},
		Size: 3.7042, TextCode: []spec.TextCode{code}}
	layout := BuildSpan(object, code, 0)
	if layout.Width != 4.4457 || layout.WidthEstimated || len(layout.Glyphs) != 0 {
		t.Fatalf("不应重新估算完整片段的声明宽度，否则会在高亮边界插入空格：%+v", layout)
	}
}

func TestBuildSpanIgnoresUnusedTrailingDeltaYWithoutCharacterArray(t *testing.T) {
	code := spec.TextCode{Value: "甲乙", X: 1, Y: 3,
		DeltaX: spec.StArray[float64]{2, -2}, DeltaY: spec.StArray[float64]{0, 6}}
	object := spec.TextObject{Boundary: spec.StBox{Width: 8, Height: 4}, Size: 3, TextCode: []spec.TextCode{code}}
	layout := BuildSpan(object, code, 0)
	if len(layout.Glyphs) != 0 || layout.Text != "甲乙" || layout.X != 1 || layout.Y != 0 || layout.Width != 6 {
		t.Fatalf("末尾未使用的换行增量不应构造字符布局或改变行框：%+v", layout)
	}
	code.DeltaY[0] = 6
	layout = BuildSpan(object, code, 0)
	if len(layout.Glyphs) != 2 || layout.Glyphs[1].Y-layout.Glyphs[0].Y != 6 {
		t.Fatalf("实际跨行增量未保留：%+v", layout)
	}
}

func TestBuildSpanCompactsGlyphMappingAndRotatedTextWithoutChangingGeometry(t *testing.T) {
	code := spec.TextCode{Value: "ab", X: 2, Y: 3, DeltaX: spec.StArray[float64]{3}}
	object := spec.TextObject{Boundary: spec.StBox{X: 5, Y: 6, Width: 8, Height: 4},
		Size: 3, TextCode: []spec.TextCode{code},
		CGTransform: []spec.CTCGTransform{{CodeCount: 2, GlyphCount: 2, Glyphs: spec.StArray[int]{4, 5, 6}}},
	}
	layout := BuildSpan(object, code, 0)
	if len(layout.Glyphs) != 0 || layout.Text != "ab" || layout.Width != 7 || layout.X != 7 || layout.Y != 6 {
		t.Fatalf("一对一字形映射改变了源片段或行框：%+v", layout)
	}
	object.CTM = &spec.CTM{0, 1, -1, 0, 10, 20}
	layout = BuildSpan(object, code, 0)
	if len(layout.Glyphs) != 0 || layout.Text != "ab" || layout.Width != 8 || layout.X != 12 || layout.Y != 25 {
		t.Fatalf("旋转文字改变了源片段或锚点：%+v", layout)
	}
}
