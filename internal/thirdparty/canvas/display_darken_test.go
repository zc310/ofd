package canvas

import (
	"image"
	"image/color"
	"testing"

	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

// 多级抗锯齿的颜色掩模互不相交，不应反复拆分之前的变色结果。
func TestDarkenImagePreparationGrowsLinearlyWithAlphaLevels(t *testing.T) {
	page := New(40, 30)
	style := DefaultStyle
	style.Fill.Color = White
	page.RenderPath(Rectangle(40, 30), style, Identity)
	ink := image.NewNRGBA(image.Rect(0, 0, 32, 10))
	for y := range 10 {
		for x := range 32 {
			ink.SetNRGBA(x, y, color.NRGBA{R: 231, G: 22, B: 27, A: uint8(x * 8)})
		}
	}
	page.RenderImage(&cimage.DarkenImage{Image: ink}, Identity.Translate(2, 2))
	display := page.PrepareVectorDisplay()
	if len(display.draws) > 34 || len(display.draws) < 30 {
		t.Fatalf("32 级透明度产生异常数量的图元：%d", len(display.draws))
	}
	if got := ink.NRGBAAt(31, 0); got.A != 248 {
		t.Fatal("准备显示记录修改了源图片")
	}
}

func TestDarkenImageWithManyColorsUsesRasterFallback(t *testing.T) {
	page := New(128, 128)
	style := DefaultStyle
	style.Fill.Color = White
	page.RenderPath(Rectangle(128, 128), style, Identity)

	ink := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := range 128 {
		for x := range 128 {
			ink.SetNRGBA(x, y, color.NRGBA{
				R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255,
			})
		}
	}
	page.RenderImage(&cimage.DarkenImage{Image: ink}, Identity)

	display := page.PrepareVectorDisplay()
	if !display.HasRasterFallback() {
		t.Fatal("高颜色数 Darken 图片没有启用栅格回退")
	}
	if len(display.draws) != 2 {
		t.Fatalf("高颜色数图片展开为过多显示图元：%d", len(display.draws))
	}
	if _, ok := display.draws[1].img.(*cimage.DarkenImage); !ok {
		t.Fatalf("回退图元丢失 Darken 标记：%T", display.draws[1].img)
	}
	if got := ink.NRGBAAt(37, 91); got != (color.NRGBA{R: 37, G: 91, B: 126, A: 255}) {
		t.Fatalf("准备显示记录修改了源图片：%v", got)
	}
}
