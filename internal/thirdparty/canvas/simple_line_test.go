//go:build !harfbuzz || js

package canvas

import (
	"reflect"
	"testing"

	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/goregular"
)

func TestSimpleLinePreservesMappedGlyphsAndClusters(t *testing.T) {
	mappings := []fontrepair.GlyphMapping{
		{Rune: '汉', Glyph: 36}, {Rune: '字', Glyph: 37},
	}
	for r := ' '; r <= '~'; r++ {
		mappings = append(mappings, fontrepair.GlyphMapping{Rune: r, Glyph: uint16(r - ' ' + 3)})
	}
	data, err := fontrepair.RepairWithGlyphs(goregular.TTF, mappings)
	if err != nil {
		t.Fatal(err)
	}
	sfnt, err := font.ParseSFNT(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"GSUB", "GPOS", "GDEF", "kern"} {
		delete(sfnt.Tables, tag)
	}
	family := NewFontFamily(t.Name())
	if err := family.LoadFont(sfnt.Write(), 0, FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	face := family.Face(12, Black)
	for _, value := range []string{"汉字汉", "ABC 123", "fi", "A"} {
		if simpleLineGlyphs(face, value) == nil {
			t.Fatalf("%q 未直接生成字形", value)
		}
		got := NewTextLine(face, value, Left)
		// Justify 对单行保持原点，走完整分段和整形路径。
		want := NewTextLine(face, value, Justify)
		if !reflect.DeepEqual(got.lines, want.lines) || got.Height != want.Height || got.Width != want.lines[0].spans[0].Width {
			t.Fatalf("%q 的字形或位置与完整整形不一致：%+v / %+v", value, got.lines, want.lines)
		}
	}
	for _, value := range []string{"汉A", "A\nB", "A\u0301", "缺", ""} {
		if simpleLineGlyphs(face, value) != nil {
			t.Fatalf("%q 应回退到完整整形", value)
		}
	}
}
