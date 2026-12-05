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
