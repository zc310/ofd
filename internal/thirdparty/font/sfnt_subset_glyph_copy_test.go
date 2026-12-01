package font

import (
	"reflect"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

// 子集化直接复制简单字形的原始数据时，必须保持轮廓、指令及标志与源字体一致。
func TestSubsetSimpleGlyphKeepsOriginalOutlines(t *testing.T) {
	source, err := ParseSFNT(goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	glyphs := make([]uint16, 1, 10)
	for _, r := range "ABCgjpqéÁ" {
		glyphs = append(glyphs, source.GlyphIndex(r))
	}
	subset, err := source.Subset(glyphs, SubsetOptions{Tables: KeepMinTables})
	if err != nil {
		t.Fatal(err)
	}
	subset, err = ParseSFNT(subset.Write(), 0)
	if err != nil {
		t.Fatalf("重新解析子集字体: %v", err)
	}
	for index, glyphID := range glyphs {
		// 子集把 .notdef 置空以减少无关数据。
		if glyphID == 0 || source.Glyf.IsComposite(glyphID) {
			continue
		}
		want, err := source.Glyf.Contour(glyphID)
		if err != nil {
			t.Fatalf("解析源字体字形 %d: %v", glyphID, err)
		}
		got, err := subset.Glyf.Contour(uint16(index))
		if err != nil {
			t.Fatalf("解析子集字形 %d: %v", index, err)
		}
		// 子集按出现顺序重排字形编号，其余轮廓字段应逐项一致。
		want.GlyphID = got.GlyphID
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("字形 %d 的子集轮廓与源字体不一致", glyphID)
		}
	}
}
