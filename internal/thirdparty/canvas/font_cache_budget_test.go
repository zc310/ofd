package canvas

import (
	"strings"
	"testing"
)

func TestGlyphCacheEvictsByBytesAndRejectsOversizedEntries(t *testing.T) {
	var cache glyphPathCacheStore
	first := glyphPathKey{glyphs: "first"}
	second := glyphPathKey{glyphs: "second"}
	// 两项各占预算一半以上，尚未接近条目上限就必须淘汰旧项。
	makeEntry := func() *glyphPathCacheEntry {
		return &glyphPathCacheEntry{path: &Path{d: make([]float64, 0, maxGlyphPathCacheBytes/16+1)}}
	}
	cache.store(first, makeEntry())
	cache.store(second, makeEntry())
	if _, ok := cache.load(first); ok {
		t.Fatal("轮廓字节预算没有淘汰最旧条目")
	}
	retained, ok := cache.load(second)
	if !ok || cache.weight > maxGlyphPathCacheBytes {
		t.Fatal("缓存没有保留最新且预算允许的轮廓")
	}
	cache.store(glyphPathKey{glyphs: "oversized-path"}, &glyphPathCacheEntry{path: &Path{d: make([]float64, 0, maxGlyphPathCacheBytes/8+1)}})
	cache.store(glyphPathKey{glyphs: strings.Repeat("x", maxGlyphPathCacheBytes)}, &glyphPathCacheEntry{path: &Path{}})
	got, ok := cache.load(second)
	if !ok || got != retained || cache.lru.Len() != 1 || cache.weight > maxGlyphPathCacheBytes {
		t.Fatal("超大轮廓或文字键冲掉了现有热缓存")
	}
}
