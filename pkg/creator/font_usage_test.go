package creator

import "testing"

func TestPruneUnusedFontsKeepsReferencesInAllTypedResources(t *testing.T) {
	names := []string{"body", "template", "clip", "pattern", "annotation", "composite", "unused"}
	fonts := make([]Font, len(names))
	for i, name := range names {
		fonts[i] = Font{Name: name}
	}
	pattern := &Pattern{Items: []Item{Text{Font: "pattern", Value: "Pattern"}}}
	doc := Document{Fonts: fonts,
		Templates:   []TemplatePage{{Items: []Item{Text{Font: "template", Value: "Template"}}}},
		Annotations: []AnnotationPage{{Items: []Annotation{{Items: []Item{Text{Font: "annotation", Value: "Annotation"}}}}}},
		Composites: []CompositeGraphicUnit{{Items: []Item{
			Text{Font: "composite", Value: "Composite"},
		}}},
		Pages: []Page{{Items: []Item{
			PageBlock{Items: []Item{Text{Font: "body", Value: "Body"}}},
			Path{FillColor: &Color{Pattern: pattern}, Clips: &Clips{Items: []Clip{{Areas: []ClipArea{{Text: &ClipText{Font: "clip", Value: "Clip"}}}}}}},
		}}},
	}
	doc.PruneUnusedFonts()
	if len(doc.Fonts) != len(names)-1 {
		t.Fatalf("字体引用收集不完整: got=%d want=%d", len(doc.Fonts), len(names)-1)
	}
	for i, font := range doc.Fonts {
		if font.Name != names[i] {
			t.Fatalf("字体被误删或改变顺序: index=%d name=%q want=%q", i, font.Name, names[i])
		}
	}
	if len(fonts) != len(names) || fonts[len(fonts)-1].Name != "unused" {
		t.Fatal("清理修改了调用方的原始切片")
	}
}

func TestPruneUnusedFontsPreservesProviderAndRawResourceInputs(t *testing.T) {
	for _, doc := range []Document{
		{},
		{Pages: []Page{{}}, PublicRes: []PublicResource{{Name: "Public.xml", Data: []byte(`<Res/>`)}}},
		{Pages: []Page{{Resources: []PageResource{{Data: []byte(`<Res/>`)}}}}},
	} {
		doc.Fonts = []Font{{Name: "first"}, {Name: "second"}}
		doc.PruneUnusedFonts()
		if len(doc.Fonts) != 2 || doc.Fonts[0].Name != "first" || doc.Fonts[1].Name != "second" {
			t.Fatal("没有完整页面或存在原始资源时更改了字体注册顺序")
		}
	}
}

func TestFontUsageDeduplicatesUnmappedRunesInFirstUseOrder(t *testing.T) {
	used := map[string]*fontUsage{"A": {}, "B": {}}
	collectTextFontUsage("A", "ignored", []TextCode{{Value: "甲乙"}, {Value: "甲丙"}},
		[]CGTransform{{CodePosition: 1, CodeCount: 1, Glyphs: []int{9}}}, used)
	collectTextFontUsage("A", "丙乙乙甲", nil, nil, used)
	collectTextFontUsage("B", "乙甲乙", nil, nil, used)
	if got := string(used["A"].runes); got != "甲丙乙" {
		t.Fatalf("显式映射影响了后续同字的收集顺序：%q", got)
	}
	if got := string(used["B"].runes); got != "乙甲" {
		t.Fatalf("跨字体去重：%q", got)
	}
	if glyphs := used["A"].glyphs; len(glyphs) != 1 || glyphs[0] != 9 {
		t.Fatalf("显式字形丢失：%v", glyphs)
	}
}
