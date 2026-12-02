package text

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// 直接读取字体与重建 SFNT 的路径必须生成相同的字形及位置。
func TestShaperSFNTDataMatchesRebuiltFont(t *testing.T) {
	apple := bytes.Clone(goregular.TTF)
	copy(apple, "true")
	for _, data := range [][]byte{goregular.TTF, gobold.TTF, apple} {
		before := bytes.Clone(data)
		sfnt, err := font.ParseSFNT(data, 0)
		if err != nil {
			t.Fatal(err)
		}
		original, err := NewShaperSFNT(sfnt)
		if err != nil {
			t.Fatal(err)
		}
		direct, err := NewShaperSFNTData(sfnt, data, 0)
		if err != nil {
			t.Fatal(err)
		}
		fallback, err := NewShaperSFNTData(sfnt, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []string{"Office affine", "AV To 123", "é Ω"} {
			want := original.Shape(value, 12, LeftToRight, Latin, "en", "", "")
			for _, shaper := range []Shaper{direct, fallback} {
				got := shaper.Shape(value, 12, LeftToRight, Latin, "en", "", "")
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("文字 %q 字形不一致: got=%+v want=%+v", value, got, want)
				}
			}
		}
		original.Destroy()
		direct.Destroy()
		fallback.Destroy()
		if !bytes.Equal(data, before) {
			t.Fatal("整形改写了共享的字体字节")
		}
	}
}

// 字形文本直接引用输入字符串的字节区间，拼接后必须还原原始文本，
// Cluster 也必须落在 UTF-8 字符边界上。
func TestShapeGlyphTextMatchesInput(t *testing.T) {
	sfnt, err := font.ParseSFNT(goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	shaper, err := NewShaperSFNTData(sfnt, goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer shaper.Destroy()

	for _, value := range []string{"Office", "AV To 123", "é Ω", "a\xffb"} {
		glyphs := shaper.Shape(value, 12, LeftToRight, Latin, "en", "", "")
		var text strings.Builder
		for _, glyph := range glyphs {
			if len(value) < int(glyph.Cluster) || (int(glyph.Cluster) < len(value) && !utf8.RuneStart(value[glyph.Cluster])) {
				t.Fatalf("文字 %q 的字形簇 %d 不是 UTF-8 边界", value, glyph.Cluster)
			}
			text.WriteString(glyph.Text)
		}
		if text.String() != value {
			t.Fatalf("文字 %q 的字形文本拼接为 %q", value, text.String())
		}
	}
}

// true 是合法的独立 TrueType 文件头，不应触发整份字体的重建分配。
func BenchmarkShaperAppleTrueTypeData(b *testing.B) {
	data := bytes.Clone(goregular.TTF)
	copy(data, "true")
	sfnt, err := font.ParseSFNT(data, 0)
	if err != nil {
		b.Fatal(err)
	}
	for _, rebuild := range []bool{false, true} {
		name := "direct"
		if rebuild {
			name = "rebuilt"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				input := data
				if rebuild {
					input = nil
				}
				shaper, err := NewShaperSFNTData(sfnt, input, 0)
				if err != nil {
					b.Fatal(err)
				}
				shaper.Destroy()
			}
		})
	}
}
