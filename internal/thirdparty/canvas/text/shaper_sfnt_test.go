package text

import (
	"reflect"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// 直接读取字体与重建 SFNT 的路径必须生成相同的字形及位置。
func TestShaperSFNTDataMatchesRebuiltFont(t *testing.T) {
	for _, data := range [][]byte{goregular.TTF, gobold.TTF} {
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
	}
}
