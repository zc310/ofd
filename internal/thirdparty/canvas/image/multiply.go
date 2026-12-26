package image

import (
	"image"
	"image/color"
	"image/draw"
)

// MultiplyImage 标记以正片叠底方式绘制的图片，不改变共享的源像素。
type MultiplyImage struct{ image.Image }

// MultiplyTarget 在插值器写入源像素时执行正片叠底。
// At 返回透明色，使 draw.Over 不提前合成；Set 使用底图的真实像素，
// 按预乘颜色公式同时保留源和目标透明度，无需分配整页离屏图。
func MultiplyTarget(dst draw.Image) draw.Image { return multiplyTarget{dst} }

type multiplyTarget struct{ draw.Image }

func (multiplyTarget) At(int, int) color.Color { return color.RGBA{} }

func (dst multiplyTarget) Set(x, y int, c color.Color) {
	sr, sg, sb, sa := c.RGBA()
	dr, dg, db, da := backdropRGBA(dst.Image, x, y)
	blend := func(s, d uint32) uint16 {
		return uint16((s*d + s*(0xffff-da) + d*(0xffff-sa) + 0x7fff) / 0xffff)
	}
	setBlendedRGBA(dst.Image, x, y, color.RGBA64{
		R: blend(sr, dr), G: blend(sg, dg), B: blend(sb, db),
		A: uint16(sa + da - (sa*da+0x7fff)/0xffff),
	})
}

// RGBA 画布直接读写预乘像素，避免每个像素通过 color.Color 装箱。
// 其他目标可能重写 At 或 Set 来实现混合语义，仍调用原接口。
func backdropRGBA(dst draw.Image, x, y int) (uint32, uint32, uint32, uint32) {
	if rgba, ok := dst.(*image.RGBA); ok {
		return rgba.RGBAAt(x, y).RGBA()
	}
	return dst.At(x, y).RGBA()
}

func setBlendedRGBA(dst draw.Image, x, y int, c color.RGBA64) {
	if rgba, ok := dst.(*image.RGBA); ok {
		rgba.SetRGBA64(x, y, c)
		return
	}
	dst.Set(x, y, c)
}
