package canvas

import (
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestMostCommonFontFacePreservesUniformAndMixedStyles(t *testing.T) {
	family := NewFontFamily(t.Name())
	if err := family.LoadFont(goregular.TTF, 0, FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	base := family.Face(12, Black)
	styled := family.Face(18, Red)
	styled.Style, styled.Variant = FontBold|FontItalic, FontSmallcaps
	same := *styled
	for _, tt := range []struct {
		name  string
		faces []*FontFace
		want  *FontFace
	}{
		{"单个片段", []*FontFace{styled}, styled},
		{"相同样式的不同对象", []*FontFace{styled, &same}, styled},
		{"混合样式", []*FontFace{base, styled, &same}, styled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value := &Text{}
			for _, face := range tt.faces {
				value.lines = append(value.lines, line{spans: []TextSpan{{Face: face}}})
			}
			got := value.MostCommonFontFace()
			if got.Font != tt.want.Font || !Equal(got.Size, tt.want.Size) ||
				got.Style != tt.want.Style || got.Variant != tt.want.Variant || !got.Fill.Equal(tt.want.Fill) {
				t.Fatalf("最常用字体样式错误：%+v，期望 %+v", got, tt.want)
			}
		})
	}
	if got := (&Text{}).MostCommonFontFace(); got != nil {
		t.Fatalf("空文字的字体样式应为 nil：%+v", got)
	}
}
