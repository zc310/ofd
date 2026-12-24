package media

import (
	"image"

	"github.com/kovidgoyal/imaging"
)

// ResizeLongEdge 按长边等比缩放图像，使用 Lanczos 重采样。
// longEdge 小于等于 0 或源图像尺寸无效时返回原图。
func ResizeLongEdge(img image.Image, longEdge int) image.Image {
	if img == nil || longEdge <= 0 {
		return img
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return img
	}
	if width > height {
		return imaging.Resize(img, longEdge, 0, imaging.Lanczos)
	}
	return imaging.Resize(img, 0, longEdge, imaging.Lanczos)
}
