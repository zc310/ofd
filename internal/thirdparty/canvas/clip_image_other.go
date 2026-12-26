//go:build !amd64 || purego

package canvas

import "image"

func clipYCbCr420(*image.NRGBA, *image.YCbCr, *image.Alpha) bool { return false }
