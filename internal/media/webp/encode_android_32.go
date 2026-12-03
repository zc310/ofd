//go:build android && (arm || 386) && (!ofd_libwebp || !cgo)

package webpcodec

import (
	"errors"
	"image"
)

func encodeWebPPixels(_ *image.NRGBA) ([]byte, error) {
	return nil, errors.New("32 位 Android 暂不支持 WebP 编码")
}
