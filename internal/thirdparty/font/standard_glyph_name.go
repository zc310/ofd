package font

import (
	"sync"

	"github.com/benoitkugler/textlayout/fonts/glyphsnames"
)

//nolint:gochecknoglobals // 不可变的标准字形名表只构造一次。
var standardGlyphNames = sync.OnceValue(func() map[rune]string {
	names := make(map[rune]string, len(macintoshGlyphNames))
	for _, name := range macintoshGlyphNames {
		if r, ok := glyphsnames.GlyphToRune(name); ok {
			if _, exists := names[r]; !exists {
				names[r] = name
			}
		}
	}
	return names
})

// StandardGlyphName 返回常用 Unicode 字符的标准 PostScript 字形名。
func StandardGlyphName(r rune) string {
	return standardGlyphNames()[r]
}
