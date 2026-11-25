package rasterizer

import (
	"image"
	"image/color"

	"golang.org/x/image/draw"
)

type colorFunc func(color.Color) color.RGBA

func changeColorSpace(dst draw.Image, src image.Image, f colorFunc) {
	if dstRGBA, ok := dst.(*image.RGBA); ok {
		for j := 0; j < dst.Bounds().Max.Y; j++ {
			for i := 0; i < dst.Bounds().Max.X; i++ {
				// TODO: parallelize
				dstRGBA.SetRGBA(i, j, f(src.At(i, j)))
			}
		}
	} else {
		for j := 0; j < dst.Bounds().Max.Y; j++ {
			for i := 0; i < dst.Bounds().Max.X; i++ {
				// TODO: parallelize
				dst.Set(i, j, f(src.At(i, j)))
			}
		}
	}
}
