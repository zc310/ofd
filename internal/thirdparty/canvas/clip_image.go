package canvas

import (
	"image"
	"image/color"

	"github.com/srwiley/scanx"
	canvasimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

type imageCoverageSpanner struct {
	mask *image.Alpha
}

func (s imageCoverageSpanner) SetColor(any) {}

func (s imageCoverageSpanner) GetSpanFunc() scanx.SpanFunc {
	return func(y, x0, x1 int, coverage uint32) {
		source := uint8(uint64(coverage) * 255 / 65535)
		if source == 0 {
			return
		}
		offset := y*s.mask.Stride + x0
		for x := x0; x < x1; x++ {
			destination := uint32(s.mask.Pix[offset])
			s.mask.Pix[offset] = uint8(uint32(source) + destination*(255-uint32(source))/255)
			offset++
		}
	}
}

// ClipImage 将图片局部裁剪路径转换为像素透明度。
func ClipImage(img image.Image, clip *Path) image.Image {
	if ink, ok := img.(*canvasimage.MultiplyImage); ok {
		return &canvasimage.MultiplyImage{Image: ClipImage(ink.Image, clip)}
	}
	if ink, ok := img.(*canvasimage.DarkenImage); ok {
		return &canvasimage.DarkenImage{Image: ClipImage(ink.Image, clip)}
	}
	if img == nil || clip == nil || clip.Empty() {
		return image.NewNRGBA(image.Rectangle{})
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return img
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	spanner := imageCoverageSpanner{mask: mask}
	scanner := scanx.NewScanner(spanner, w, h)
	clip.ToScanxScanner(scanner, float64(h), DPMM(1))
	scanner.Draw()

	out := image.NewNRGBA(bounds)
	// 延迟解码图片的 At 会逐像素经 color.Color 装箱；只有解码成功且
	// 边界一致时才直接读取底层像素，保留包装器原有的坐标和错误行为。
	sourceImage := img
	if lazy, ok := img.(*canvasimage.Image); ok {
		if decoded, err := lazy.Image(); err == nil && decoded.Bounds() == bounds {
			sourceImage = decoded
		}
	}
	switch source := sourceImage.(type) {
	case *image.YCbCr:
		// JPEG 源像素不透明，输出 Alpha 直接取裁剪覆盖率。COffset 使用
		// 源图绝对坐标，以保留各子采样格式和非零原点子图的色度位置。
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			luma := source.YOffset(bounds.Min.X, y)
			dst := out.PixOffset(bounds.Min.X, y)
			coverage := mask.PixOffset(0, y-bounds.Min.Y)
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				chroma := source.COffset(x, y)
				r, g, b := color.YCbCrToRGB(source.Y[luma], source.Cb[chroma], source.Cr[chroma])
				out.Pix[dst], out.Pix[dst+1], out.Pix[dst+2], out.Pix[dst+3] = r, g, b, mask.Pix[coverage]
				luma++
				coverage++
				dst += 4
			}
		}
		return out
	case *image.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			srcOffset := source.PixOffset(bounds.Min.X, y)
			dstOffset := out.PixOffset(bounds.Min.X, y)
			maskOffset := (y - bounds.Min.Y) * mask.Stride
			src := source.Pix[srcOffset : srcOffset+4*w]
			dst := out.Pix[dstOffset : dstOffset+4*w]
			copy(dst, src)
			for x := range w {
				dst[4*x+3] = uint8(uint16(dst[4*x+3]) * uint16(mask.Pix[maskOffset+x]) / 255)
			}
		}
		return out
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		source := img.Bounds().Min.X
		destination := out.PixOffset(bounds.Min.X, y)
		maskOffset := (y - bounds.Min.Y) * mask.Stride
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(source, y)).(color.NRGBA)
			c.A = uint8(uint16(c.A) * uint16(mask.Pix[maskOffset+x-bounds.Min.X]) / 255)
			out.Pix[destination+0] = c.R
			out.Pix[destination+1] = c.G
			out.Pix[destination+2] = c.B
			out.Pix[destination+3] = c.A
			source++
			destination += 4
		}
	}
	return out
}
