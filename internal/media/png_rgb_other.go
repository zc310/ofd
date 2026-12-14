//go:build !amd64 || purego

package media

import (
	"image"
	"io"
)

func tryOpaqueRGB(io.Writer, *image.RGBA, int) (bool, error) { return false, nil }
