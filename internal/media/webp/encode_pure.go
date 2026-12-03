//go:build (!ofd_libwebp || !cgo || !linux) && !(android && (arm || 386))

package webpcodec

import (
	"image"

	webp "github.com/SeriousBug/webp-go-pure"
)

func encodeWebPPixels(img *image.NRGBA) ([]byte, error) {
	return webp.EncodeLossy(&webp.Image{
		Width:  img.Bounds().Dx(),
		Height: img.Bounds().Dy(),
		RGBA:   img.Pix,
	}, &webp.LossyOptions{Quality: webpQuality, Effort: 0})
}
