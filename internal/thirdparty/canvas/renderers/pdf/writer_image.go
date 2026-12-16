package pdf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

// DrawImage embeds and draws an image.
func (w *pdfPageWriter) DrawImage(img image.Image, enc cimage.ImageEncoding, m canvas.Matrix) {
	ink, multiply := img.(*cimage.MultiplyImage)
	if multiply {
		img = ink.Image
	}
	darkenInk, darken := img.(*cimage.DarkenImage)
	if darken {
		img = darkenInk.Image
	}
	bounds := pdfImageTrimRect(img)
	original := img.Bounds()
	size := original.Size()
	state := w.pushState()
	defer w.popState(state)
	if multiply {
		w.setMultiply()
	} else if darken {
		w.setBlendMode("Darken")
	}

	// add clipping path around image for smooth edges when rotating
	outerRect := canvas.Rect{0.0, 0.0, float64(size.X), float64(size.Y)}.Transform(m)
	bl := m.Dot(canvas.Point{0, 0})
	br := m.Dot(canvas.Point{float64(size.X), 0})
	tl := m.Dot(canvas.Point{0, float64(size.Y)})
	tr := m.Dot(canvas.Point{float64(size.X), float64(size.Y)})
	_, _ = fmt.Fprintf(w, " %v %v %v %v re W n", dec(outerRect.X0), dec(outerRect.Y0), dec(outerRect.W()), dec(outerRect.H()))
	_, _ = fmt.Fprintf(w, " %v %v m %v %v l %v %v l %v %v l h W n", dec(bl.X), dec(bl.Y), dec(tl.X), dec(tl.Y), dec(tr.X), dec(tr.Y), dec(br.X), dec(br.Y))

	ref := w.embedImageWithBounds(img, enc, bounds)
	if _, ok := w.resources["XObject"]; !ok {
		w.resources["XObject"] = pdfDict{}
	}
	name := pdfName(fmt.Sprintf("Im%d", len(w.resources["XObject"].(pdfDict))))
	w.resources["XObject"].(pdfDict)[name] = ref

	if bounds != original {
		// 图片采样自左上向下，而 canvas/PDF 放置坐标向上。只平移裁边偏移，
		// 不改单位像素的缩放、旋转或倾斜；上方边界裁剪保留原图范围。
		m = m.Translate(float64(bounds.Min.X-original.Min.X), float64(original.Max.Y-bounds.Max.Y))
	}
	size = bounds.Size()
	m = m.Scale(float64(size.X), float64(size.Y))
	w.SetAlpha(1.0)
	_, _ = fmt.Fprintf(w, " %v %v %v %v %v %v cm /%v Do", dec(m[0][0]), dec(m[1][0]), dec(m[0][1]), dec(m[1][1]), dec(m[0][2]), dec(m[1][2]), name)
}

func (w *pdfPageWriter) setMultiply() {
	w.setBlendMode("Multiply")
}

func (w *pdfPageWriter) setBlendMode(mode pdfName) {
	states, ok := w.resources["ExtGState"].(pdfDict)
	if !ok {
		states = pdfDict{}
		w.resources["ExtGState"] = states
	}
	states[mode] = pdfDict{"BM": mode}
	_, _ = fmt.Fprintf(w, " /%s gs", mode)
}

func (w *pdfPageWriter) embedImage(img image.Image, enc cimage.ImageEncoding) pdfRef {
	return w.embedImageWithBounds(img, enc, pdfImageTrimRect(img))
}

func (w *pdfPageWriter) embedImageWithBounds(img image.Image, enc cimage.ImageEncoding, bounds image.Rectangle) pdfRef {
	if ref, ok := w.pdf.images[img]; ok {
		return ref
	}
	original := img
	if bounds != img.Bounds() {
		switch source := img.(type) {
		case *image.NRGBA:
			img = source.SubImage(bounds)
		case *image.RGBA:
			img = source.SubImage(bounds)
		}
	}

	var stream []byte
	var streamMask []byte
	maskBits := 8

	size := img.Bounds().Size()
	filters, filtersMask := flateFilters(w.pdf.compress)
	if cimg, ok := img.(*cimage.Image); ok && cimg.Mimetype == "image/png" && cimg.Mask == nil && enc != cimage.Lossy {
		if raw, info, extracted := pngImageStream(cimg.Bytes); extracted {
			stream = raw
			filters = pdfArray{pdfFilterStoredFlate}
			dict := pdfDict{
				"Type":             pdfName("XObject"),
				"Subtype":          pdfName("Image"),
				"Width":            info.width,
				"Height":           info.height,
				"ColorSpace":       pdfName(info.colorSpace),
				"BitsPerComponent": info.bits,
				"Interpolate":      true,
				"Filter":           filters,
				// When Filter is an array, DecodeParms must be an array too (one entry per
				// filter). Otherwise readers ignore Predictor and treat the PNG per-row
				// filter bytes as pixels, shifting every row and shearing the image.
				"DecodeParms": pdfArray{pdfDict{
					"Predictor":        15,
					"Colors":           info.colors,
					"BitsPerComponent": info.bits,
					"Columns":          info.width,
				}},
			}
			ref := w.pdf.writeObject(pdfStream{dict: dict, stream: stream})
			w.pdf.images[original] = ref
			return ref
		}
		if ref, extracted := w.embedPNGAlpha(cimg); extracted {
			w.pdf.images[original] = ref
			return ref
		}
		if ref, extracted := w.embedPNGIndexed(cimg); extracted {
			w.pdf.images[original] = ref
			return ref
		}
	}
	var palette []byte
	if cimg, ok := img.(*cimage.Image); ok && cimg.Mimetype == "image/jpeg" {
		// image is already lossy
		stream = cimg.Bytes
		filters = pdfArray{pdfFilterDCT}
		if cimg.Mask != nil {
			if enc == cimage.Lossy {
				// Keep the source JPEG color program, but never add lossy encoding
				// to the alpha plane. This also decodes existing JPEG masks once.
				mask, hasMask := alphaGray(img, size)
				if hasMask {
					streamMask = mask.Pix
				}
			} else if cimg.Mask.Mimetype == "image/jpeg" {
				// mask as well
				streamMask = cimg.Mask.Bytes
				filtersMask = pdfArray{pdfFilterDCT}
			} else {
				// Lossless encoding was requested, so DCTDecode is not an option.
				// Emit the unpremultiplied RGB and grayscale alpha streams the same
				// way the non-JPEG lossless paths below do. Reusing the JPEG payload
				// here would contradict the requested encoding, and the previous code
				// wrote RGB bytes straight over that payload while the filter still
				// claimed DCTDecode, which corrupted the image and panicked outright
				// when the JPEG was smaller than width*height*3.
				stream, streamMask, _ = rgbStream(img, size)
				filters, filtersMask = flateFilters(w.pdf.compress)
			}
		}
	} else if enc == cimage.Lossy {
		opaque := false
		if opaqueImg, ok := img.(interface{ Opaque() bool }); ok && opaqueImg.Opaque() {
			opaque = true
		}
		if ok {
			var err error
			img, err = cimg.Image() // allow optimisation in jpeg.Encode
			if err != nil {
				w.pdf.err = err
				return 0
			}
		}
		if opaque {
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, img, nil); err != nil {
				w.pdf.err = err
				return 0
			}
			stream = buf.Bytes()
			filters = pdfArray{pdfFilterDCT}
		} else {
			// JPEG cannot carry alpha. Encode straight RGB, not premultiplied
			// samples, and retain the exact alpha plane in the lossless SMask.
			rgb, alpha, _ := rgbStream(img, size)
			straight := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
			for i := 0; i < size.X*size.Y; i++ {
				copy(straight.Pix[4*i:4*i+3], rgb[3*i:3*i+3])
				straight.Pix[4*i+3] = 255
			}
			var buf bytes.Buffer
			if err := jpeg.Encode(&buf, straight, nil); err != nil {
				w.pdf.err = err
				return 0
			}
			stream = buf.Bytes()
			filters = pdfArray{pdfFilterDCT}

			streamMask = alpha
		}
	} else {
		if indexed, ok := img.(*image.Paletted); ok && len(indexed.Palette) == 2 {
			stream, streamMask, palette, maskBits = binaryImageStreams(indexed)
		} else {
			stream, streamMask, _ = rgbStream(img, size)
		}
	}

	dict := pdfDict{
		"Type":             pdfName("XObject"),
		"Subtype":          pdfName("Image"),
		"Width":            size.X,
		"Height":           size.Y,
		"ColorSpace":       pdfName("DeviceRGB"),
		"BitsPerComponent": 8,
		"Interpolate":      true,
		"Filter":           filters,
	}

	if palette != nil {
		dict["BitsPerComponent"] = 1
		dict["ColorSpace"] = pdfArray{pdfName("Indexed"), pdfName("DeviceRGB"), 1,
			w.pdf.writeObject(pdfStream{stream: palette})}
	}
	if streamMask != nil {
		dict["SMask"] = w.pdf.writeObject(pdfStream{
			dict: pdfDict{
				"Type":             pdfName("XObject"),
				"Subtype":          pdfName("Image"),
				"Width":            size.X,
				"Height":           size.Y,
				"ColorSpace":       pdfName("DeviceGray"),
				"BitsPerComponent": maskBits,
				"Interpolate":      true,
				"Filter":           filtersMask,
			},
			stream: streamMask,
		})
	}

	ref := w.pdf.writeObject(pdfStream{
		dict:   dict,
		stream: stream,
	})
	w.pdf.images[original] = ref
	return ref
}

// binaryImageStreams 按行从高位开始打包双色索引。只对调色板做反预乘，
// 保留 rgbStream 的透明黑和半透明舍入，避免缩放插值改变印章边缘。
func binaryImageStreams(src *image.Paletted) ([]byte, []byte, []byte, int) {
	swatch := &image.Paletted{Pix: []byte{0, 1}, Stride: 2, Rect: image.Rect(0, 0, 2, 1), Palette: src.Palette}
	palette, opacity, _ := rgbStream(swatch, swatch.Rect.Size())
	size := src.Rect.Size()
	stride := (size.X + 7) / 8
	indices := make([]byte, stride*size.Y)
	var alpha []byte
	// 索引 0 全透明、1 全不透明时，索引本身就是 1 位 DeviceGray 软蒙版。
	// 两者的行填充和位序相同，可共享只读数据，省去逐像素展开。
	binaryMask := opacity != nil && opacity[0] == 0 && opacity[1] == 255
	if opacity != nil && !binaryMask {
		alpha = make([]byte, size.X*size.Y)
	}
	for y := range size.Y {
		row := src.Pix[y*src.Stride : y*src.Stride+size.X]
		dst := indices[y*stride : (y+1)*stride]
		// 无需展开透明度时，每八个索引直接合成一个字节，行尾不足八位再逐位补齐。
		if alpha == nil {
			for len(row) >= 8 {
				dst[0] = row[0]<<7 | row[1]<<6 | row[2]<<5 | row[3]<<4 |
					row[4]<<3 | row[5]<<2 | row[6]<<1 | row[7]
				row, dst = row[8:], dst[1:]
			}
		}
		for x, index := range row {
			dst[x/8] |= index << (7 - x%8)
			if alpha != nil {
				alpha[y*size.X+x] = opacity[index]
			}
		}
	}
	if binaryMask {
		return indices, indices, palette, 1
	}
	return indices, alpha, palette, 8
}

// alphaGray 提取 8 位透明通道，并报告是否存在非不透明像素。
// RGBA/NRGBA 直接读取 alpha 字节，其他类型经 At/RGBA 转换，结果保持一致。
func alphaGray(img image.Image, size image.Point) (*image.Gray, bool) {
	hasAlpha := false
	mask := image.NewGray(image.Rect(0, 0, size.X, size.Y))
	var pix []byte
	var stride int
	switch src := img.(type) {
	case *image.NRGBA:
		pix, stride = src.Pix, src.Stride
	case *image.RGBA:
		pix, stride = src.Pix, src.Stride
	default:
		sp := img.Bounds().Min // starting point
		for y := 0; y < size.Y; y++ {
			for x := 0; x < size.X; x++ {
				_, _, _, a := img.At(sp.X+x, sp.Y+y).RGBA()
				if a != 0 {
					mask.Pix[y*mask.Stride+x] = byte(a >> 8)
				}
				if a>>8 != 255 {
					hasAlpha = true
				}
			}
		}
		return mask, hasAlpha
	}
	// RGBA/NRGBA 的 alpha 均为 A*257，右移 8 位后恰好等于原始 A 字节。
	for y := 0; y < size.Y; y++ {
		row := pix[y*stride : y*stride+size.X*4]
		out := mask.Pix[y*mask.Stride : y*mask.Stride+size.X]
		for x := 0; x < size.X; x++ {
			out[x] = row[x*4+3]
			if out[x] != 0xff {
				hasAlpha = true
			}
		}
	}
	return mask, hasAlpha
}

// rgbStream 导出非预乘的 8 位 RGB 和透明通道；完全不透明时不分配透明通道。
// RGBA/NRGBA 的不透明像素直接复制，半透明像素保留原有 RGBA/反预乘舍入。
func rgbStream(img image.Image, size image.Point) (rgb, alpha []byte, hasAlpha bool) {
	// 导出像素时才展开懒解码包装，复用下方具体类型的快路径，避免逐像素接口
	// 调用与颜色装箱；仍使用相同的 RGBA/反预乘运算，保留透明像素的舍入结果。
	if wrapped, ok := img.(*cimage.Image); ok {
		if decoded, err := wrapped.Image(); err == nil {
			img = decoded
		}
	}
	rgb = make([]byte, size.X*size.Y*3)

	// alpha 在遇到首个非不透明像素时才分配，避免为完全不透明的图片保留和
	// 初始化整块透明通道。此前像素都是不透明的，需要补成 0xff。
	ensureAlpha := func(n int) {
		if alpha == nil {
			alpha = make([]byte, size.X*size.Y)
			for i := range n {
				alpha[i] = 0xff
			}
			hasAlpha = true
		}
	}

	// 两类像素分别扫描，避免在半透明像素的热循环内判断预乘类型。
	switch src := img.(type) {
	case *image.NRGBA:
		pix, stride := src.Pix, src.Stride
		for y := 0; y < size.Y; y++ {
			row := pix[y*stride : y*stride+size.X*4]
			o := y * size.X
			for x := 0; x < size.X; x++ {
				p := x * 4
				i := (o + x) * 3
				a8 := row[p+3]
				if a8 == 0xff {
					rgb[i+0] = row[p+0]
					rgb[i+1] = row[p+1]
					rgb[i+2] = row[p+2]
				} else if a8 != 0 {
					c := color.NRGBA{row[p], row[p+1], row[p+2], a8}
					r, g, b, a := c.RGBA()
					rgb[i+0] = byte((r * 65535 / a) >> 8)
					rgb[i+1] = byte((g * 65535 / a) >> 8)
					rgb[i+2] = byte((b * 65535 / a) >> 8)
				}
				if alpha != nil {
					alpha[o+x] = a8
				} else if a8 != 0xff {
					ensureAlpha(o + x)
					alpha[o+x] = a8
				}
			}
		}
	case *image.RGBA:
		pix, stride := src.Pix, src.Stride
		for y := 0; y < size.Y; y++ {
			row := pix[y*stride : y*stride+size.X*4]
			o := y * size.X
			for x := 0; x < size.X; x++ {
				p := x * 4
				i := (o + x) * 3
				a8 := row[p+3]
				if a8 == 0xff {
					rgb[i+0] = row[p+0]
					rgb[i+1] = row[p+1]
					rgb[i+2] = row[p+2]
				} else if a8 != 0 {
					c := color.RGBA{row[p], row[p+1], row[p+2], a8}
					r, g, b, a := c.RGBA()
					rgb[i+0] = byte((r * 65535 / a) >> 8)
					rgb[i+1] = byte((g * 65535 / a) >> 8)
					rgb[i+2] = byte((b * 65535 / a) >> 8)
				}
				if alpha != nil {
					alpha[o+x] = a8
				} else if a8 != 0xff {
					ensureAlpha(o + x)
					alpha[o+x] = a8
				}
			}
		}
	default:
		sp := img.Bounds().Min // starting point
		for y := 0; y < size.Y; y++ {
			for x := 0; x < size.X; x++ {
				i := (y*size.X + x) * 3
				r, g, b, a := img.At(sp.X+x, sp.Y+y).RGBA()
				if a != 0 {
					rgb[i+0] = byte((r * 65535 / a) >> 8)
					rgb[i+1] = byte((g * 65535 / a) >> 8)
					rgb[i+2] = byte((b * 65535 / a) >> 8)
				}
				a8 := byte(a >> 8)
				if alpha != nil {
					alpha[y*size.X+x] = a8
				} else if a8 != 0xff {
					ensureAlpha(y*size.X + x)
					alpha[y*size.X+x] = a8
				}
			}
		}
	}
	if !hasAlpha {
		alpha = nil
	}
	return rgb, alpha, hasAlpha
}

// flateFilters returns the filter chains for raw sample streams, honouring the
// writer's compress setting. An empty chain means the samples are stored as-is.
func flateFilters(compress bool) (filters, filtersMask pdfArray) {
	if compress {
		return pdfArray{pdfFilterFlate}, pdfArray{pdfFilterFlate}
	}
	return nil, nil
}

type pngStreamInfo struct {
	width, height int
	bits          int
	colors        int
	colorSpace    string
}

// pngImageStream extracts the compressed pixel stream from raw PNG bytes. It only
// accepts non-transparent, non-interlaced 8-bit grayscale and truecolor images so the
// IDAT chunks can be used verbatim as a FlateDecode image stream.
func pngImageStream(data []byte) ([]byte, pngStreamInfo, bool) {
	var info pngStreamInfo
	if len(data) < 8 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return nil, info, false
	}
	var idat bytes.Buffer
	colorType := -1
	offset := 8
	for offset+12 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		if length < 0 || offset+12+length > len(data) {
			return nil, info, false
		}
		kind := string(data[offset+4 : offset+8])
		payload := data[offset+8 : offset+8+length]
		switch kind {
		case "IHDR":
			if length < 13 {
				return nil, info, false
			}
			info.width = int(binary.BigEndian.Uint32(payload[0:4]))
			info.height = int(binary.BigEndian.Uint32(payload[4:8]))
			info.bits = int(payload[8])
			colorType = int(payload[9])
			if payload[10] != 0 || payload[11] != 0 || payload[12] != 0 || info.bits != 8 || info.width <= 0 || info.height <= 0 {
				return nil, info, false
			}
			switch colorType {
			case 0:
				info.colors = 1
				info.colorSpace = "DeviceGray"
			case 2:
				info.colors = 3
				info.colorSpace = "DeviceRGB"
			default:
				return nil, info, false
			}
		case "tRNS", "PLTE":
			return nil, info, false
		case "IDAT":
			idat.Write(payload)
		case "IEND":
			if colorType < 0 || idat.Len() == 0 {
				return nil, info, false
			}
			return idat.Bytes(), info, true
		}
		offset += 12 + length
	}
	return nil, info, false
}
