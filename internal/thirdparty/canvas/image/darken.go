package image

import (
	"image"
	"image/color"
	"image/draw"
)

// DarkenImage 保留文档显式声明的变暗混合模式，不修改源像素。
type DarkenImage struct{ image.Image }

// DarkenTarget 按非预乘颜色逐通道取较暗值，同时合成源和底图透明度。
func DarkenTarget(dst draw.Image) draw.Image { return darkenTarget{dst} }

type darkenTarget struct{ draw.Image }

func (darkenTarget) At(int, int) color.Color { return color.RGBA{} }

func (dst darkenTarget) Set(x, y int, c color.Color) {
	sr, sg, sb, sa := c.RGBA()
	dr, dg, db, da := backdropRGBA(dst.Image, x, y)
	blend := func(s, d uint32) uint16 {
		return uint16((min(s*da, d*sa) + s*(0xffff-da) + d*(0xffff-sa) + 0x7fff) / 0xffff)
	}
	setBlendedRGBA(dst.Image, x, y, color.RGBA64{
		R: blend(sr, dr), G: blend(sg, dg), B: blend(sb, db),
		A: uint16(sa + da - (sa*da+0x7fff)/0xffff),
	})
}
