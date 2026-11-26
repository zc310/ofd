package render

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/imageasset"
	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/spec"
)

type recordingRenderer struct {
	width, height float64
	paths         int
	texts         int
	images        int
}

func (r *recordingRenderer) Size() (float64, float64) {
	return r.width, r.height
}

func (r *recordingRenderer) RenderPath(_ *canvas.Path, _ canvas.Style, _ canvas.Matrix) {
	r.paths++
}
func (r *recordingRenderer) RenderText(_ *canvas.Text, _ canvas.Matrix) {
	r.texts++
}
func (r *recordingRenderer) RenderImage(_ image.Image, _ canvas.Matrix) {
	r.images++
}

func TestApplyImageMaskFastPathsMatchReference(t *testing.T) {
	mask := image.NewAlpha(image.Rect(0, 0, 8, 6))
	for i := range mask.Pix {
		mask.Pix[i] = uint8(i*37 + 11)
	}
	cases := map[string]image.Image{
		"nrgba": func() image.Image {
			img := image.NewNRGBA(image.Rect(0, 0, 8, 6))
			for i := 0; i < len(img.Pix); i++ {
				img.Pix[i] = uint8(i*29 + 5)
			}
			return img
		}(),
		"rgba": func() image.Image {
			img := image.NewRGBA(image.Rect(0, 0, 8, 6))
			for i := 0; i < len(img.Pix); i++ {
				img.Pix[i] = uint8(i*23 + 3)
			}
			return img
		}(),
		"ycbcr444": func() image.Image {
			img := image.NewYCbCr(image.Rect(0, 0, 8, 6), image.YCbCrSubsampleRatio444)
			for i := 0; i < len(img.Y); i++ {
				img.Y[i] = uint8(i*17 + 7)
			}
			for i := 0; i < len(img.Cb); i++ {
				img.Cb[i] = uint8(i*13 + 1)
			}
			for i := 0; i < len(img.Cr); i++ {
				img.Cr[i] = uint8(i*11 + 9)
			}
			return img
		}(),
		"ycbcr420": func() image.Image {
			img := image.NewYCbCr(image.Rect(0, 0, 8, 6), image.YCbCrSubsampleRatio420)
			for i := 0; i < len(img.Y); i++ {
				img.Y[i] = uint8(i*17 + 7)
			}
			for i := 0; i < len(img.Cb); i++ {
				img.Cb[i] = uint8(i*13 + 1)
			}
			for i := 0; i < len(img.Cr); i++ {
				img.Cr[i] = uint8(i*11 + 9)
			}
			return img
		}(),
	}
	for name, img := range cases {
		t.Run(name, func(t *testing.T) {
			want := applyImageMaskReference(img, mask)
			got := applyImageMaskAlpha(img, mask, 255)
			if !bytes.Equal(want.(*image.NRGBA).Pix, got.(*image.NRGBA).Pix) {
				t.Fatal("fast path output differs from reference")
			}
		})
	}
}

// 掩码合成的三条快路径按行推进下标，掩码下标还叠加了图像与掩码各自的原点。
// 这里用非零原点、非对齐尺寸和不同步幅的子采样覆盖该偏移换算。
func TestApplyImageMaskFastPathsWithOffsetOrigins(t *testing.T) {
	const w, h = 9, 5
	newMask := func(min image.Point) *image.Alpha {
		m := image.NewAlpha(image.Rect(min.X, min.Y, min.X+w, min.Y+h))
		for i := range m.Pix {
			m.Pix[i] = uint8(i*37 + 11)
		}
		return m
	}
	newNRGBA := func(min image.Point) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(min.X, min.Y, min.X+w, min.Y+h))
		for i := range img.Pix {
			img.Pix[i] = uint8(i*29 + 5)
		}
		return img
	}
	newRGBA := func(min image.Point) *image.RGBA {
		img := image.NewRGBA(image.Rect(min.X, min.Y, min.X+w, min.Y+h))
		for i := range img.Pix {
			img.Pix[i] = uint8(i*23 + 3)
		}
		return img
	}
	newYCbCr := func(min image.Point, ratio image.YCbCrSubsampleRatio) *image.YCbCr {
		img := image.NewYCbCr(image.Rect(min.X, min.Y, min.X+w, min.Y+h), ratio)
		for i := range img.Y {
			img.Y[i] = uint8(i*17 + 7)
		}
		for i := range img.Cb {
			img.Cb[i] = uint8(i*13 + 1)
		}
		for i := range img.Cr {
			img.Cr[i] = uint8(i*11 + 9)
		}
		return img
	}

	origins := []image.Point{{X: 0, Y: 0}, {X: 3, Y: 7}, {X: 11, Y: 2}}
	cases := map[string]func(image.Point) image.Image{
		"nrgba":    func(min image.Point) image.Image { return newNRGBA(min) },
		"rgba":     func(min image.Point) image.Image { return newRGBA(min) },
		"ycbcr444": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio444) },
		"ycbcr422": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio422) },
		"ycbcr420": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio420) },
		"ycbcr440": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio440) },
		"ycbcr411": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio411) },
		"ycbcr410": func(min image.Point) image.Image { return newYCbCr(min, image.YCbCrSubsampleRatio410) },
	}
	for name, build := range cases {
		for _, imgMin := range origins {
			for _, maskMin := range origins {
				img := build(imgMin)
				mask := newMask(maskMin)
				want := applyImageMaskReference(img, mask).(*image.NRGBA)
				got, ok := applyImageMaskAlpha(img, mask, 255).(*image.NRGBA)
				if !ok {
					t.Fatal("掩码合成应返回 NRGBA 图像")
				}
				if !bytes.Equal(want.Pix, got.Pix) {
					t.Fatalf("%s imgMin=%v maskMin=%v: 快路径与参考实现不一致", name, imgMin, maskMin)
				}
			}
		}
	}
}

// applyImageMaskReference 是 applyImageMask 的朴素实现，用作快路径的对照。
// 掩码像素按各自原点换算：图像第 (x,y) 点对应掩码的
// (x-bounds.Min.X+mask.Rect.Min.X, y-bounds.Min.Y+mask.Rect.Min.Y)。
func applyImageMaskReference(img image.Image, mask *image.Alpha) image.Image {
	bounds := img.Bounds()
	maskMin := mask.Rect.Min
	out := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			ma := mask.AlphaAt(x-bounds.Min.X+maskMin.X, y-bounds.Min.Y+maskMin.Y).A
			c.A = uint8(int(c.A) * int(ma) / 255)
			out.SetNRGBA(x, y, c)
		}
	}
	return out
}

func TestClipCoversImageSkipsFullRectangleClip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	clip := geom.Rectangle(100, 50)
	out := imageWithClipAlpha(img, clip, geom.Identity, 255)
	if out != image.Image(img) {
		t.Fatal("expected a clip covering the full image to be skipped")
	}
}

func TestImageClipMaskUsesSingleChannelCoverage(t *testing.T) {
	path := geom.Rectangle(10, 8).Translate(2.25, 3.5)
	mask := imageClipMask(path, 20, 20)
	if mask == nil {
		t.Fatal("裁剪掩码未生成")
	}
	if len(mask.Pix) != 20*20 || mask.Stride != 20 {
		t.Fatalf("掩码应为每像素1字节，Pix=%d Stride=%d", len(mask.Pix), mask.Stride)
	}
	maxAlpha := uint8(0)
	for _, value := range mask.Pix {
		if value > maxAlpha {
			maxAlpha = value
		}
	}
	if maxAlpha != 255 || mask.AlphaAt(0, 0).A != 0 {
		t.Fatalf("单通道掩码覆盖值错误: outside=%d max=%d", mask.AlphaAt(0, 0).A, maxAlpha)
	}
	legacy := newOffscreenSurface(20, 20, geom.DPMM(1))
	// 单通道掩码消费图片局部 Y 向上坐标，页面离屏表面则消费 Y 向下坐标。
	legacy.Transform(geom.Matrix{{1, 0, 0}, {0, -1, 20}})
	legacy.SetFillColor(color.White)
	legacy.DrawPath(0, 0, path)
	legacyRGBA := legacy.Raster()
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			if got, want := mask.AlphaAt(x, y).A, legacyRGBA.RGBAAt(x, y).A; got != want {
				t.Fatalf("alpha(%d,%d)=%d want legacy coverage %d", x, y, got, want)
			}
		}
	}
}

func TestClipCoversImageSkipsScaledFullRectangleClip(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	clip := geom.Rectangle(100, 50)
	out := imageWithClipAlpha(img, clip, geom.Matrix{{0.5, 0, 0}, {0, 0.5, 0}}, 255)
	if out != image.Image(img) {
		t.Fatal("expected a scaled clip covering the full image to be skipped")
	}
}

func TestImageClipAppliesSubMillimeterRectangleInset(t *testing.T) {
	// intro.ofd 的图片存在约 0.37mm 的内缩裁剪，不能因原图接近完整覆盖而跳过。
	// 软件回退必须生成掩码；PDF 则使用原生路径裁剪，避免烘焙掩码产生灰边。
	const (
		scaleX = 21.9989 / 125.0
		scaleY = 10.5686 / 60.0
		bleed  = 0.371
	)
	img := image.NewRGBA(image.Rect(0, 0, 125, 60))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	m := geom.Matrix{{scaleX, 0, 0}, {0, scaleY, 0}}
	width := 125 * scaleX
	height := 60 * scaleY
	clip := geom.Rectangle(width-2*bleed, height-2*bleed).Translate(bleed, bleed)
	out := imageWithClipAlpha(img, clip, m, 255)
	if out == image.Image(img) {
		t.Fatal("亚毫米内缩裁剪不应被跳过")
	}
	if _, _, _, alpha := out.At(0, 0).RGBA(); alpha != 0 {
		t.Fatalf("裁剪外角仍不透明：alpha=%d", alpha)
	}
	if _, _, _, alpha := out.At(62, 30).RGBA(); alpha != 65535 {
		t.Fatalf("裁剪内像素丢失：alpha=%d", alpha)
	}
}

func TestClipCoversImageAppliesMillimeterScaleCrop(t *testing.T) {
	// 与上面的出血裁剪相反，内缩 1.5mm 已是真实裁剪，必须照常烘焙掩码。
	const (
		scaleX = 21.9989 / 125.0
		scaleY = 10.5686 / 60.0
		crop   = 1.5
	)
	img := image.NewNRGBA(image.Rect(0, 0, 125, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 125; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	m := geom.Matrix{{scaleX, 0, 0}, {0, scaleY, 0}}
	width := 125 * scaleX
	height := 60 * scaleY
	clip := geom.Rectangle(width-2*crop, height-2*crop).Translate(crop, crop)
	out := imageWithClipAlpha(img, clip, m, 255)
	if out == image.Image(img) {
		t.Fatal("expected a 1.5mm crop to produce a masked image")
	}
}

func TestClipCoversImageAppliesPartialRectangleClip(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	clip := geom.Rectangle(50, 50)
	out := imageWithClipAlpha(img, clip, geom.Identity, 255)
	if out == image.Image(img) {
		t.Fatal("expected a partial clip to produce a masked image")
	}
	var fullyOpaque int
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			if _, _, _, a := out.At(x, y).RGBA(); a == 0xffff {
				fullyOpaque++
			}
		}
	}
	if fullyOpaque != 50*50 {
		t.Fatalf("opaque pixel count = %d, want %d", fullyOpaque, 50*50)
	}
}

func TestDecodeRasterImageKeepsRawJPEGBytes(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	decoded, err := imageasset.Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, ok := decoded.(*imageasset.EncodedImage)
	if !ok {
		t.Fatalf("expected lazy EncodedImage for JPEG, got %T", decoded)
	}
	if img.Format != "jpeg" || !bytes.Equal(img.Data, buf.Bytes()) {
		t.Fatalf("expected raw JPEG bytes preserved, format=%q", img.Format)
	}
}

func TestDecodeRasterImageKeepsRawPNGBytes(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	decoded, err := imageasset.Decode(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, ok := decoded.(*imageasset.EncodedImage)
	if !ok {
		t.Fatalf("expected lazy EncodedImage for PNG, got %T", decoded)
	}
	if img.Format != "png" || !bytes.Equal(img.Data, buf.Bytes()) {
		t.Fatalf("expected raw PNG bytes preserved, format=%q", img.Format)
	}
}

func TestDocumentDecodeImageCacheReusesInstance(t *testing.T) {
	ofd, err := parser.NewOFD(filepath.Join("..", "..", "testdata", "ofdrw/ano.ofd"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ofd.Close(); err != nil {
			t.Errorf("关闭 OFD 失败: %v", err)
		}
	}()

	doc := NewDocument(color.Transparent, ofd.Documents[0], 0)
	ofd.Documents[0].ForEachMedia(func(_ spec.StID, media *spec.MultiMedia) bool {
		img1, err := doc.decodeImage(media.MediaFile.Clean(), media.Format)
		if err != nil {
			return true
		}
		img2, err := doc.decodeImage(media.MediaFile.Clean(), media.Format)
		if err != nil {
			t.Fatal(err)
		}
		if img1 != img2 {
			t.Fatalf("expected cached decode for %s, got different instances", media.MediaFile)
		}
		t.Logf("cached image %s: %dx%d %T", media.MediaFile, img1.Bounds().Dx(), img1.Bounds().Dy(), img1)
		return true
	})
}

func TestDocumentDecodeImageConcurrentByKey(t *testing.T) {
	ofd, err := parser.NewOFD(filepath.Join("..", "..", "testdata", "ofdrw/ano.ofd"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ofd.Close(); err != nil {
			t.Errorf("关闭 OFD 失败: %v", err)
		}
	}()

	doc := NewDocument(color.Transparent, ofd.Documents[0], 0)
	var file spec.StLoc
	var format string
	ofd.Documents[0].ForEachMedia(func(_ spec.StID, media *spec.MultiMedia) bool {
		file = media.MediaFile.Clean()
		format = media.Format
		return false
	})
	if file == "" {
		t.Skip("测试文档没有图片资源")
	}

	const workers = 16
	images := make(chan image.Image, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for index := 0; index < workers; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decoded, decodeErr := doc.decodeImage(file, format)
			if decodeErr != nil {
				errs <- decodeErr
				return
			}
			images <- decoded
		}()
	}
	wg.Wait()
	close(images)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var first image.Image
	for decoded := range images {
		if first == nil {
			first = decoded
			continue
		}
		if decoded != first {
			t.Fatal("同一图片 key 的并发解码创建了多个图片实例")
		}
	}
}

type benchmarkImageMedia struct {
	file   spec.StLoc
	format string
}

func benchmarkImageDocument(b *testing.B) (*Document, []benchmarkImageMedia) {
	b.Helper()
	ofd, err := parser.NewOFD(filepath.Join("..", "..", "testdata", "ofdrw/ano.ofd"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := ofd.Close(); err != nil {
			b.Errorf("关闭 OFD 失败: %v", err)
		}
	})

	medias := make([]benchmarkImageMedia, 0)
	ofd.Documents[0].ForEachMedia(func(_ spec.StID, media *spec.MultiMedia) bool {
		medias = append(medias, benchmarkImageMedia{file: media.MediaFile.Clean(), format: media.Format})
		return true
	})
	if len(medias) == 0 {
		b.Fatal("测试文档没有图片资源")
	}
	return NewDocument(color.Transparent, ofd.Documents[0], 0), medias
}

func BenchmarkDecodeRasterImage(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	media := medias[0]
	data, err := doc.Document.FileCache.Read(media.file.String())
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := imageasset.Decode(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentDecodeImageCached(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	media := medias[0]
	if _, err := doc.decodeImage(media.file, media.format); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := doc.decodeImage(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentDecodeImageCold(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	media := medias[0]
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		b.StopTimer()
		doc.assets.Close()
		doc.assets = imageasset.Store{}
		b.StartTimer()
		if _, err := doc.decodeImage(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentDecodeImageSameKeyParallel(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	media := medias[0]
	if _, err := doc.decodeImage(media.file, media.format); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := doc.decodeImage(media.file, media.format); err != nil {
				b.Errorf("图片解码失败: %v", err)
			}
		}
	})
}

func BenchmarkDocumentDecodeImageDifferentKeysParallel(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	for _, media := range medias {
		if _, err := doc.decodeImage(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
	var next atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			media := medias[(next.Add(1)-1)%uint64(len(medias))]
			if _, err := doc.decodeImage(media.file, media.format); err != nil {
				b.Errorf("图片解码失败: %v", err)
			}
		}
	})
}

func BenchmarkDocumentDecodeImageColdSameKeyParallel(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	benchmarkColdImageDecodeParallel(b, doc, medias, true)
}

func BenchmarkDocumentDecodeImageColdDifferentKeysParallel(b *testing.B) {
	doc, medias := benchmarkImageDocument(b)
	benchmarkColdImageDecodeParallel(b, doc, medias, false)
}

func benchmarkColdImageDecodeParallel(b *testing.B, doc *Document, medias []benchmarkImageMedia, sameKey bool) {
	b.Helper()
	workers := len(medias)
	if sameKey {
		workers = 8
	}
	if workers == 0 {
		b.Fatal("测试文档没有图片资源")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for round := 0; round < b.N; round++ {
		b.StopTimer()
		doc.assets.Close()
		doc.assets = imageasset.Store{}
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for index := 0; index < workers; index++ {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				<-start
				media := medias[index%len(medias)]
				if sameKey {
					media = medias[0]
				}
				if _, err := doc.decodeImage(media.file, media.format); err != nil {
					errs <- err
				}
			}(index)
		}
		b.StartTimer()
		close(start)
		wg.Wait()
		b.StopTimer()
		close(errs)
		for err := range errs {
			b.Fatal(err)
		}
	}
}

type benchmarkSVGMedia struct {
	file   spec.StLoc
	format string
}

func benchmarkSVGDocument(b *testing.B) (*Document, []benchmarkSVGMedia) {
	b.Helper()
	media := make([]creator.Media, 4)
	for index, fill := range []string{"red", "green", "blue", "gold"} {
		media[index] = creator.Media{
			ID:     uint64(90 + index),
			Type:   "Image",
			Format: "SVG",
			Data:   []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="320" height="240"><rect width="320" height="240" fill="%s"/><circle cx="160" cy="120" r="80" fill="white"/></svg>`, fill)),
		}
	}
	data, err := creator.Marshal(creator.Document{
		ID:    "svg-benchmark",
		Media: media,
		Pages: []creator.Page{{Items: []creator.Item{creator.Image{X: 0, Y: 0, Width: 320, Height: 240, ResourceID: 90}}}},
	})
	if err != nil {
		b.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := ofd.Close(); err != nil {
			b.Errorf("关闭 OFD 失败: %v", err)
		}
	})

	medias := make([]benchmarkSVGMedia, 0, len(media))
	ofd.Documents[0].ForEachMedia(func(_ spec.StID, media *spec.MultiMedia) bool {
		medias = append(medias, benchmarkSVGMedia{file: media.MediaFile.Clean(), format: media.Format})
		return true
	})
	if len(medias) == 0 {
		b.Fatal("SVG 基准文档没有图片资源")
	}
	return NewDocument(color.Transparent, ofd.Documents[0], 0), medias
}

func BenchmarkDocumentDecodeSVGCanvasCold(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	media := medias[0]
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		b.StopTimer()
		doc.assets.Close()
		doc.assets = imageasset.Store{}
		b.StartTimer()
		if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentDecodeSVGCanvasCached(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	media := medias[0]
	if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentDecodeSVGCanvasSameKeyParallel(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	media := medias[0]
	if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
				b.Errorf("SVG 解码失败: %v", err)
			}
		}
	})
}

func BenchmarkDocumentDecodeSVGCanvasDifferentKeysParallel(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	for _, media := range medias {
		if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
			b.Fatal(err)
		}
	}
	var next atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			media := medias[(next.Add(1)-1)%uint64(len(medias))]
			if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
				b.Errorf("SVG 解码失败: %v", err)
			}
		}
	})
}

func BenchmarkDocumentDecodeSVGCanvasColdSameKeyParallel(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	benchmarkColdSVGCanvasDecodeParallel(b, doc, medias, true)
}

func BenchmarkDocumentDecodeSVGCanvasColdDifferentKeysParallel(b *testing.B) {
	doc, medias := benchmarkSVGDocument(b)
	benchmarkColdSVGCanvasDecodeParallel(b, doc, medias, false)
}

func benchmarkColdSVGCanvasDecodeParallel(b *testing.B, doc *Document, medias []benchmarkSVGMedia, sameKey bool) {
	b.Helper()
	workers := len(medias)
	if sameKey {
		workers = 8
	}
	b.ReportAllocs()
	b.ResetTimer()
	for round := 0; round < b.N; round++ {
		b.StopTimer()
		doc.assets.Close()
		doc.assets = imageasset.Store{}
		start := make(chan struct{})
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for index := 0; index < workers; index++ {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				<-start
				media := medias[index%len(medias)]
				if sameKey {
					media = medias[0]
				}
				if _, err := doc.decodeSVGScene(media.file, media.format); err != nil {
					errs <- err
				}
			}(index)
		}
		b.StartTimer()
		close(start)
		wg.Wait()
		b.StopTimer()
		close(errs)
		for err := range errs {
			b.Fatal(err)
		}
	}
}

func TestImageEffectsRenderBorderMaskAndSubstitution(t *testing.T) {
	photo := solidPNG(t, 8, 4, color.NRGBA{R: 40, G: 110, B: 200, A: 255})
	mask := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			alpha := uint8(255)
			if x >= 4 {
				alpha = 0
			}
			mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: alpha})
		}
	}
	var maskPNG bytes.Buffer
	if err := png.Encode(&maskPNG, mask); err != nil {
		t.Fatal(err)
	}
	fallback := solidPNG(t, 8, 4, color.NRGBA{R: 210, G: 70, B: 50, A: 255})
	data, err := creator.Marshal(creator.Document{
		ID: "image-effects",
		Media: []creator.Media{
			{ID: 31, Type: "Image", Format: "PNG", Data: photo},
			{ID: 32, Type: "Image", Format: "PNG", Data: maskPNG.Bytes()},
			{ID: 33, Type: "Image", Format: "PNG", Data: fallback},
			{ID: 34, Type: "Image", Format: "PNG", Data: []byte("not-a-png")},
		},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Image{X: 10, Y: 10, Width: 20, Height: 10, ResourceID: 31, ImageMask: 32},
			creator.Image{X: 40, Y: 10, Width: 20, Height: 10, ResourceID: 34, Substitution: 33},
			creator.Image{X: 10, Y: 30, Width: 20, Height: 10, ResourceID: 31, Border: &creator.ImageBorder{LineWidth: new(1.0), HorizontalRadius: 2, VerticalRadius: 2, Color: &creator.Color{R: 0, G: 0, B: 0}}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(72))
	raster, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(72), nil)
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, y float64) color.NRGBA {
		px := int(x / 25.4 * 72)
		py := int(y / 25.4 * 72)
		r, g, b, a := raster.At(px, py).RGBA()
		return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
	}
	left := at(14, 15)
	right := at(26, 15)
	if left.B < 150 || left.A < 200 {
		t.Fatalf("masked left = %+v, want blue", left)
	}
	if right.A > 20 {
		t.Fatalf("masked right = %+v, want transparent", right)
	}
	sub := at(50, 15)
	if sub.R < 150 || sub.B > 80 {
		t.Fatalf("substitution = %+v, want red fallback", sub)
	}
	edge := at(20, 30.2)
	if edge.A < 200 {
		t.Fatalf("border = %+v, want visible stroke", edge)
	}
}

func solidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImageNegativeYCTMRendersFlipped(t *testing.T) {
	// 图片对象带负 Y 缩放 CTM 时必须垂直镜像，用于还原 PDF 扫描件的朝向。
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{R: 255, A: 255})
	img.Set(0, 1, color.RGBA{B: 255, A: 255})
	img.Set(1, 1, color.RGBA{B: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}

	ctm := creator.CTM{20, 0, 0, -20, 0, 20}
	document := creator.Document{
		ID:       "flip",
		PageSize: creator.PageSize{Width: 20, Height: 20},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Image{X: 0, Y: 0, Width: 20, Height: 20, Data: encoded.Bytes(), Format: "PNG", CTM: &ctm},
		}}},
	}
	var ofdBytes bytes.Buffer
	if err := creator.Create(document, &ofdBytes); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(ofdBytes.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()

	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(96))
	raster, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(96), nil)
	if err != nil {
		t.Fatal(err)
	}
	bounds := raster.Bounds()
	topR, _, topB, _ := raster.At(bounds.Dx()/2, 1).RGBA()
	bottomR, _, bottomB, _ := raster.At(bounds.Dx()/2, bounds.Dy()-2).RGBA()
	if topB <= topR {
		t.Fatalf("top pixel r=%d b=%d, want blue (flipped)", topR>>8, topB>>8)
	}
	if bottomR <= bottomB {
		t.Fatalf("bottom pixel r=%d b=%d, want red", bottomR>>8, bottomB>>8)
	}
}

func TestSVGImageRendersAsVector(t *testing.T) {
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"><rect width="100" height="100" fill="red"/></svg>`)
	data, err := creator.Marshal(creator.Document{
		ID:    "svg-vector-test",
		Media: []creator.Media{{ID: 90, Type: "Image", Format: "SVG", Data: svgData}},
		Pages: []creator.Page{{Items: []creator.Item{creator.Image{
			X: 10, Y: 10, Width: 50, Height: 50, ResourceID: 90,
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ofd.Close(); err != nil {
			t.Errorf("关闭 OFD 失败: %v", err)
		}
	}()
	if len(ofd.Documents[0].Pages) == 0 {
		t.Fatal("expected at least one page")
	}
	page := ofd.Documents[0].Pages[0]
	pb, err := page.PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	rec := &recordingRenderer{width: pb.Width, height: pb.Height}
	doc := NewDocument(color.Transparent, ofd.Documents[0], 0)
	if err := doc.Draw(newCanvasBackend(canvas.NewContext(rec)), page); err != nil {
		t.Fatal(err)
	}
	if rec.images != 0 {
		t.Fatalf("expected SVG vector embedding (0 raster images), got %d raster images", rec.images)
	}
	if rec.paths == 0 {
		t.Fatal("expected SVG vector content to produce at least one path record")
	}
}

func TestImageBorderRoundedCornerStrokedOutward(t *testing.T) {
	const (
		imgX, imgY = 20.0, 40.0
		imgW, imgH = 40.0, 20.0
		radius     = 6.0
		dpi        = 300.0
	)
	photo := solidPNG(t, 8, 4, color.NRGBA{R: 200, G: 220, B: 240, A: 255})
	data, err := creator.Marshal(creator.Document{
		ID:    "image-rounded-border",
		Media: []creator.Media{{ID: 1, Type: "Image", Format: "PNG", Data: photo}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Image{
				X: imgX, Y: imgY, Width: imgW, Height: imgH, ResourceID: 1,
				Border: &creator.ImageBorder{
					LineWidth: new(1.0), HorizontalRadius: radius, VerticalRadius: radius,
					Color: &creator.Color{R: 0, G: 0, B: 0},
				},
			},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(dpi))
	raster, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(dpi), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 沿左上角到图心的对角线取样，3x3 邻域内出现描边即认为该处有边框。
	hasStroke := func(dist float64) bool {
		px := int((imgX + dist/math.Sqrt2) / 25.4 * dpi)
		py := int((imgY + dist/math.Sqrt2) / 25.4 * dpi)
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				r, g, b, a := raster.At(px+dx, py+dy).RGBA()
				if a>>8 < 200 {
					continue
				}
				if 0.299*float64(r>>8)+0.587*float64(g>>8)+0.114*float64(b>>8) < 100 {
					return true
				}
			}
		}
		return false
	}
	convex := radius * (math.Sqrt2 - 1)
	if !hasStroke(convex) {
		t.Fatalf("距角点 %.2fmm（凸圆角弧线位置）处没有描边，圆角可能凹进图形内部", convex)
	}
	if hasStroke(radius) {
		t.Fatalf("距角点 %.2fmm（凹圆角弧线位置）处出现描边，圆角方向反了", radius)
	}
}

// 图片裁剪区域使用图元自身的毫米局部坐标，不能套用 imagelayout.CTM 按 Boundary
// 尺寸合成的放置矩阵，否则裁剪路径被放大 Boundary 倍后整张图片消失。
func TestImageClipKeepsRoundedCornersWithinBoundary(t *testing.T) {
	const (
		imgX, imgY = 15.0, 22.0
		imgW, imgH = 70.0, 46.0
		radius     = 12.0
		dpi        = 300.0
	)
	// sweep 取 0 才是凸圆角：裁剪路径在渲染时会被翻转 y 轴，
	// 与 imagelayout.Border 使用的几何 sweep 相反。
	const roundedRect = "M 12 46 L 58 46 A 12 12 0 0 0 70 34 L 70 12 A 12 12 0 0 0 58 0 " +
		"L 12 0 A 12 12 0 0 0 0 12 L 0 34 A 12 12 0 0 0 12 46 C"
	photo := solidPNG(t, 80, 52, color.NRGBA{R: 40, G: 110, B: 200, A: 255})
	data, err := creator.Marshal(creator.Document{
		ID:    "image-rounded-clip",
		Media: []creator.Media{{ID: 1, Type: "Image", Format: "PNG", Data: photo}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Image{
				X: imgX, Y: imgY, Width: imgW, Height: imgH, ResourceID: 1,
				Clips: &creator.Clips{Items: []creator.Clip{{Areas: []creator.ClipArea{{
					Path: &creator.ClipPath{
						Boundary: creator.Box{Width: imgW, Height: imgH},
						Data:     roundedRect,
					},
				}}}}},
			},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(dpi))
	raster, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(dpi), nil)
	if err != nil {
		t.Fatal(err)
	}
	alphaAt := func(xmm, ymm float64) uint32 {
		px := int(xmm / 25.4 * dpi)
		py := int(ymm / 25.4 * dpi)
		_, _, _, a := raster.At(px, py).RGBA()
		return a >> 8
	}
	if got := alphaAt(imgX+imgW/2, imgY+imgH/2); got < 250 {
		t.Fatalf("图片中心不透明度 = %d，期望 255，裁剪区域可能整体错位", got)
	}
	// 四个外角应被圆角裁掉；内侧对角点仍属于图片。
	inset := radius * 0.1
	for _, c := range []struct {
		name string
		x, y float64
	}{
		{"左上", imgX + inset, imgY + inset},
		{"右上", imgX + imgW - inset, imgY + inset},
		{"左下", imgX + inset, imgY + imgH - inset},
		{"右下", imgX + imgW - inset, imgY + imgH - inset},
	} {
		if got := alphaAt(c.x, c.y); got > 5 {
			t.Fatalf("%s 外角不透明度 = %d，期望 0，圆角裁剪未生效", c.name, got)
		}
	}
	diagonal := radius * math.Sqrt2
	for _, c := range []struct {
		name string
		x, y float64
	}{
		{"左上", imgX + diagonal*0.9, imgY + diagonal*0.9},
		{"右上", imgX + imgW - diagonal*0.9, imgY + diagonal*0.9},
		{"左下", imgX + diagonal*0.9, imgY + imgH - diagonal*0.9},
		{"右下", imgX + imgW - diagonal*0.9, imgY + imgH - diagonal*0.9},
	} {
		if got := alphaAt(c.x, c.y); got < 250 {
			t.Fatalf("%s 圆角内侧不透明度 = %d，期望 255", c.name, got)
		}
	}

	page, err := doc.Page(doc.Pages[0])
	if err != nil {
		t.Fatal(err)
	}
	var svgBytes bytes.Buffer
	if err := page.Write(&svgBytes, "svg"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(svgBytes.Bytes(), []byte("<clipPath")) {
		t.Fatal("SVG 未保留图片的原生 clipPath")
	}
	var pdfBytes bytes.Buffer
	pdf, err := NewPDFDocument(&pdfBytes, PDFOptions{Compress: false})
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.AddPage(page, nil); err != nil {
		t.Fatal(err)
	}
	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(pdfBytes.Bytes(), []byte("W n")) {
		t.Fatal("PDF 未保留图片的原生路径裁剪")
	}
	if bytes.Contains(pdfBytes.Bytes(), []byte("/SMask")) {
		t.Fatal("仅由裁剪产生的透明掩码不应写入 PDF")
	}
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("pdftoppm unavailable: PDF pixel check omitted")
	}
	pdfPages, err := testutil.RasterizePDFPages(t.Context(), pdftoppm, pdfBytes.Bytes(), 300)
	if err != nil {
		t.Fatal(err)
	}
	pdfRaster := pdfPages[0]
	pixelAt := func(xmm, ymm float64) color.RGBA {
		x := int(xmm / 25.4 * 300)
		y := int(ymm / 25.4 * 300)
		return pdfRaster.RGBAAt(x, y)
	}
	corner := pixelAt(imgX+inset, imgY+inset)
	if corner.R < 245 || corner.G < 245 || corner.B < 245 {
		t.Fatalf("PDF 裁剪外角出现灰边或漏绘: %v", corner)
	}
	center := pixelAt(imgX+imgW/2, imgY+imgH/2)
	if center.B < 150 || center.R > 100 {
		t.Fatalf("PDF 裁剪区域内图片丢失: %v", center)
	}
}

// 行列式为 0 的退化 CTM 无法求逆。矢量后端的原生裁剪需要把裁剪路径变换回
// 图片局部坐标，遇到这种图元必须回退到烘焙掩码路径，而不是在 Matrix.Inv 上
// panic。
func TestImageClipWithDegenerateCTMDoesNotPanic(t *testing.T) {
	const (
		imgW, imgH = 70.0, 46.0
	)
	transFlag := false
	photo := solidPNG(t, 80, 52, color.NRGBA{R: 40, G: 110, B: 200, A: 255})
	data, err := creator.Marshal(creator.Document{
		ID:    "image-degenerate-ctm",
		Media: []creator.Media{{ID: 1, Type: "Image", Format: "PNG", Data: photo}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Image{
				X: 15, Y: 22, Width: imgW, Height: imgH, ResourceID: 1,
				CTM: &creator.CTM{0, 0, 0, 0, 0, 0},
				Clips: &creator.Clips{TransFlag: &transFlag, Items: []creator.Clip{{Areas: []creator.ClipArea{{
					Path: &creator.ClipPath{
						Boundary: creator.Box{Width: imgW, Height: imgH},
						Data:     "M 0 46 L 70 46 L 70 0 L 0 0 C",
					},
				}}}}},
			},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(96))
	page, err := doc.Page(doc.Pages[0])
	if err != nil {
		t.Fatal(err)
	}
	var svgBytes bytes.Buffer
	if err := page.Write(&svgBytes, "svg"); err != nil {
		t.Fatal(err)
	}
	var pdfBytes bytes.Buffer
	pdf, err := NewPDFDocument(&pdfBytes, PDFOptions{Compress: false})
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.AddPage(page, nil); err != nil {
		t.Fatal(err)
	}
	if err := pdf.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(96), nil); err != nil {
		t.Fatal(err)
	}
}

func TestImageObjectAlphaRendersTranslucent(t *testing.T) {
	// ImageObject 的 Alpha 必须作用到图片合成：半透明白图叠在黑底上应得到
	// 灰色像素，此前普通图片对象漏用 Alpha，整幅图以不变的不透明度绘制。
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	half := uint8(128)
	document := creator.Document{
		ID:       "image-alpha",
		PageSize: creator.PageSize{Width: 20, Height: 20},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Path{X: 0, Y: 0, Width: 20, Height: 20, Data: "M 0 0 L 20 0 L 20 20 L 0 20 C", Fill: true, FillColor: &creator.Color{R: 0, G: 0, B: 0}},
			creator.Image{X: 0, Y: 0, Width: 20, Height: 20, Data: encoded.Bytes(), Format: "PNG", Alpha: &half},
		}}},
	}
	var ofdBytes bytes.Buffer
	if err := creator.Create(document, &ofdBytes); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(ofdBytes.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()

	doc := NewDocument(canvas.Transparent, ofd.Documents[0], geom.DPI(96))
	raster, err := doc.RasterizePage(doc.Pages[0], BackendCanvas, geom.DPI(96), nil)
	if err != nil {
		t.Fatal(err)
	}
	bounds := raster.Bounds()
	r, g, b, _ := raster.At(bounds.Dx()/2, bounds.Dy()/2).RGBA()
	if r>>8 > 200 || g>>8 > 200 || b>>8 > 200 {
		t.Fatalf("中心像素 = %d,%d,%d，图片 Alpha=128 未生效（渲染成不透明）", r>>8, g>>8, b>>8)
	}
	if r>>8 < 40 {
		t.Fatalf("中心像素 = %d,%d,%d，图片未绘制", r>>8, g>>8, b>>8)
	}
}
