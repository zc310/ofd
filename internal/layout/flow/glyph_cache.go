package flow

import (
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
)

// GlyphCache 由单次排版或单个报告独占。零值可用，不支持并发访问。
// 字体面和字符共同标识缓存项；冲突时直接替换，容量不随内容增长。
type GlyphCache struct {
	buffer *sfnt.Buffer
	slots  [256]struct {
		face     *sfnt.Font
		char     rune
		glyph    sfnt.GlyphIndex
		advance  float64
		measured bool
	}
}

// Index 只查询字形，便于选择回退字体或判断缺字。
func (c *GlyphCache) Index(face *sfnt.Font, r rune) (sfnt.GlyphIndex, error) {
	slot := &c.slots[uint8(r)]
	if slot.face == face && slot.char == r {
		return slot.glyph, nil
	}
	if c.buffer == nil {
		c.buffer = &sfnt.Buffer{}
	}
	glyph, err := face.GlyphIndex(c.buffer, r)
	if err != nil {
		return 0, err
	}
	slot.face, slot.char, slot.glyph, slot.measured = face, r, glyph, false
	return glyph, nil
}

// Lookup 返回字形及以 em 为单位的推进量。缺字返回零字形，由调用方决定回退策略。
func (c *GlyphCache) Lookup(face *sfnt.Font, r rune) (sfnt.GlyphIndex, float64, error) {
	glyph, err := c.Index(face, r)
	if err != nil || glyph == 0 {
		return glyph, 0, err
	}
	slot := &c.slots[uint8(r)]
	if !slot.measured {
		slot.advance, err = c.Advance(face, glyph)
		if err != nil {
			return 0, 0, err
		}
		slot.measured = true
	}
	return glyph, slot.advance, nil
}

// Advance 以统一的度量字号取得指定字形（包括 .notdef）的推进量。
func (c *GlyphCache) Advance(face *sfnt.Font, glyph sfnt.GlyphIndex) (float64, error) {
	const scale = 64000
	w, err := face.GlyphAdvance(c.buffer, glyph, scale, font.HintingNone)
	return float64(w) / scale, err
}
