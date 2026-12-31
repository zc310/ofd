//go:build !amd64 || purego

package media

import (
	"image"
	"io"
)

func supportsFastPNG(*image.RGBA) bool { return false }

func supportsFastPNGGray(*image.Gray) bool { return false }

func opaqueRows(*byte, int, int, int) bool { return false }

func encodeOpaquePNG(io.Writer, *image.RGBA, int, bool, bool) error {
	panic("当前平台不支持 PNG 快速编码")
}

func encodeOpaqueGrayPNG(io.Writer, *image.Gray, int) error {
	panic("当前平台不支持 PNG 快速编码")
}
