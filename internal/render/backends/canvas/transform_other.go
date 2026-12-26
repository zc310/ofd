//go:build !amd64 || purego

package canvas

import (
	"image"

	"golang.org/x/image/math/f64"
)

func transformPaddedRGBA(*image.RGBA, *image.RGBA, f64.Aff3) bool { return false }
