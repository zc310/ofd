package canvas

import (
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

func TestTextRenderingBorrowsOutlinesButToPathRemainsIndependent(t *testing.T) {
	family := NewFontFamily(t.Name())
	if err := family.LoadFont(goregular.TTF, 0, FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	face := family.Face(18, Black)
	value := "Read Ω only"
	glyphs := face.Glyphs(value)
	shared, _ := face.readOnlyPath(glyphs, face.PPEM(DefaultResolution))
	before := shared.String()
	outline, _ := face.ToPath(value)
	outline.Translate(30, 40)
	line := NewTextLine(face, value, Left)
	for range 2 {
		line.RenderTo(New(80, 30), Identity.Translate(10, 15), DefaultResolution)
	}
	face.Deco = []FontDecorator{FontUnderline, FontStroke(.2, Red)}
	NewTextLine(face, value, Left).RenderTo(New(80, 30), Identity.Translate(10, 15), DefaultResolution)
	again, _ := face.readOnlyPath(glyphs, face.PPEM(DefaultResolution))
	if again != shared || shared.String() != before {
		t.Fatal("普通绘制、装饰线或外部 ToPath 修改了共享轮廓")
	}
}

func TestUndecoratedTextSkipsOutlineLoading(t *testing.T) {
	family := NewFontFamily(t.Name())
	if err := family.LoadFont(goregular.TTF, 0, FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	face := family.Face(18, Black)
	scene := New(80, 30)
	line := NewTextLine(face, "Native text", Left)
	line.RenderDecorationsTo(scene, Identity, 0)
	if !scene.Empty() {
		t.Fatal("没有装饰线的文字产生了绘制操作")
	}
	if cache := face.Font.glyphCache.lru; cache != nil && cache.Len() != 0 {
		t.Fatal("没有装饰线的文字仍然加载了轮廓")
	}

	face.Deco = []FontDecorator{FontUnderline}
	NewTextLine(face, "Underlined text", Left).RenderDecorationsTo(scene, Identity, 0)
	if scene.Empty() {
		t.Fatal("跳过普通文字轮廓时丢失了下划线")
	}
}
