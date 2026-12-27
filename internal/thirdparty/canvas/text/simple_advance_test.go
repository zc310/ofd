//go:build !harfbuzz || js

package text

import (
	"reflect"
	"testing"

	"github.com/go-text/typesetting/harfbuzz"
	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestSimpleAdvanceMatchesFullShaping(t *testing.T) {
	mappings := []fontrepair.GlyphMapping{{Rune: '汉', Glyph: 36}}
	for r := ' '; r <= '~'; r++ {
		mappings = append(mappings, fontrepair.GlyphMapping{Rune: r, Glyph: uint16(r - ' ' + 3)})
	}
	data, err := fontrepair.RepairWithGlyphs(goregular.TTF, mappings)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewShaper(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Destroy()
	if gid, ok := s.font.Face().NominalGlyph('汉'); !ok || gid != 36 {
		t.Fatal("测试字体未包含指定汉字映射")
	}
	full := s
	full.simpleAdvance = false
	s.simpleAdvance = true
	check := func(value string, direction Direction) {
		t.Helper()
		got := s.Shape(value, 12, direction, 0, "", "", "")
		want := full.Shape(value, 12, direction, 0, "", "", "")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q 方向 %d: 单字优化 %+v，完整整形 %+v", value, direction, got, want)
		}
	}
	for r := ' '; r <= '~'; r++ {
		check(string(r), 0)
	}
	for _, value := range []string{"", "汉", "缺", "fi", "A\u0301", "\u200d", "("} {
		check(value, LeftToRight)
		check(value, RightToLeft)
	}
}

func TestBitmapShaperDefersFullFontUntilComplexText(t *testing.T) {
	data, err := fontrepair.RepairWithGlyphs(goregular.TTF, []fontrepair.GlyphMapping{{Rune: '汉', Glyph: 36}})
	if err != nil {
		t.Fatal(err)
	}
	sfnt, err := font.ParseSFNT(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	// 构造无点阵字号记录的表，测试分流和完整字体的复用。
	delete(sfnt.Tables, "GPOS")
	sfnt.Tables["EBLC"] = []byte{0, 2, 0, 0, 0, 0, 0, 0}
	sfnt.Tables["EBDT"] = make([]byte, 1<<20)
	data = sfnt.Write()
	sfnt, err = font.ParseSFNT(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewShaperSFNTData(sfnt, data, 0)
	if err != nil || s.fullFont == nil {
		t.Fatalf("未启用延迟加载：%v", err)
	}
	defer s.Destroy()
	full := s.fullFont
	calls := 0
	s.fullFont = func() *harfbuzz.Font {
		calls++
		return full()
	}
	plain := s.Shape("汉汉", 12, LeftToRight, Han, "", "", "")
	if calls != 0 {
		t.Fatal("普通横排汉字不应加载完整点阵表")
	}
	s.Shape("汉", 12, TopToBottom, Han, "", "", "")
	verticalFont := full()
	s.Shape("汉\u0301", 12, LeftToRight, Han, "", "", "")
	if calls != 2 || verticalFont == s.font || verticalFont != full() {
		t.Fatal("竖排和组合文字应共用单独构造的完整字体")
	}
	s.font, s.fullFont = full(), nil
	if !reflect.DeepEqual(plain, s.Shape("汉汉", 12, LeftToRight, Han, "", "", "")) {
		t.Fatal("延迟加载改变了横排汉字整形结果")
	}
}
