//go:build !purego

package canvas

import (
	"image"
	"image/color"

	"golang.org/x/sys/cpu"
)

// ClipImage 已为输出和覆盖率分配紧密排列的像素。每对水平像素共用色度，
// 横向起点奇数的子图仍交给标准库。纵向色度偏移由 COffset 处理。
func clipYCbCr420(out *image.NRGBA, src *image.YCbCr, mask *image.Alpha) bool {
	w := src.Rect.Dx()
	if !cpu.X86.HasAVX2 || src.SubsampleRatio != image.YCbCrSubsampleRatio420 ||
		src.Rect.Min.X < 0 || src.Rect.Min.X%2 != 0 || w < 32 {
		return false
	}
	n := w &^ 7
	for y := range src.Rect.Dy() {
		c := src.COffset(src.Rect.Min.X, src.Rect.Min.Y+y)
		ys := src.Y[y*src.YStride:][:w]
		cb, cr := src.Cb[c:][:(w+1)/2], src.Cr[c:][:(w+1)/2]
		dst := out.Pix[y*out.Stride:][:4*w]
		alpha := mask.Pix[y*mask.Stride:][:w]
		clip420Row(&dst[0], &ys[0], &cb[0], &cr[0], &alpha[0], n)
		for x := n; x < w; x++ {
			r, g, b := color.YCbCrToRGB(ys[x], cb[x/2], cr[x/2])
			p := dst[4*x : 4*x+4]
			p[0], p[1], p[2], p[3] = r, g, b, alpha[x]
		}
	}
	return true
}

//go:noescape
func clip420Row(dst, ys, cb, cr, alpha *byte, n int)
