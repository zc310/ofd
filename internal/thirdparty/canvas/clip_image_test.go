package canvas

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	canvasimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	"golang.org/x/image/font/gofont/goregular"
)

type clippedImageCapture struct{ image image.Image }

func (c *clippedImageCapture) Size() (float64, float64)              { return 20, 20 }
func (c *clippedImageCapture) RenderPath(*Path, Style, Matrix)       {}
func (c *clippedImageCapture) RenderText(*Text, Matrix)              {}
func (c *clippedImageCapture) RenderImage(img image.Image, _ Matrix) { c.image = img }

func TestCanvasClippedImageFallbackAppliesCoverage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i-3], img.Pix[i-2], img.Pix[i-1], img.Pix[i] = 200, 100, 50, 255
	}
	scene := New(20, 20)
	scene.RenderClippedImage(img, Identity, Rectangle(5, 10))
	renderer := &clippedImageCapture{}
	scene.RenderTo(renderer)
	if renderer.image == nil {
		t.Fatal("clipped image fallback was not rendered")
	}
	inside := color.NRGBAModel.Convert(renderer.image.At(2, 5)).(color.NRGBA)
	outside := color.NRGBAModel.Convert(renderer.image.At(8, 5)).(color.NRGBA)
	if inside.A != 255 || outside.A != 0 {
		t.Fatalf("inside=%v outside=%v, want opaque inside and transparent outside", inside, outside)
	}
}

func TestCanvasClippedImageFallbackPreservesBlendAndSourcePixels(t *testing.T) {
	for _, mode := range []string{"multiply", "darken"} {
		t.Run(mode, func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(0, 0, 10, 10))
			for i := 0; i < len(src.Pix); i += 4 {
				src.Pix[i], src.Pix[i+3] = 220, 128
			}
			before := bytes.Clone(src.Pix)
			var img image.Image = &canvasimage.MultiplyImage{Image: src}
			if mode == "darken" {
				img = &canvasimage.DarkenImage{Image: src}
			}
			scene := New(20, 20)
			scene.RenderClippedImage(img, Identity, Rectangle(5, 10))
			renderer := &clippedImageCapture{}
			scene.RenderTo(renderer)
			switch ink := renderer.image.(type) {
			case *canvasimage.MultiplyImage:
				if mode != "multiply" {
					t.Fatal("裁剪改变了变暗混合模式")
				}
				img = ink.Image
			case *canvasimage.DarkenImage:
				if mode != "darken" {
					t.Fatal("裁剪改变了正片叠底模式")
				}
				img = ink.Image
			default:
				t.Fatal("软件裁剪丢失混合标记")
			}
			inside, ok := color.NRGBAModel.Convert(img.At(2, 5)).(color.NRGBA)
			if !ok {
				t.Fatal("裁剪后的颜色无法转换为 NRGBA")
			}
			_, _, _, outside := img.At(8, 5).RGBA()
			if inside != (color.NRGBA{R: 220, A: 128}) || outside != 0 {
				t.Fatalf("裁剪改变源色或透明度：内部=%v，外部透明度=%d", inside, outside)
			}
			if !bytes.Equal(src.Pix, before) {
				t.Fatal("软件裁剪修改共享源像素")
			}
		})
	}
}

// 通用接口包装保留逐像素颜色转换路径，用来对照直接读取底层像素的结果。
type genericClippedImage struct{ image.Image }

func TestClipImageYCbCrPreservesColorsAndCoverage(t *testing.T) {
	for _, ratio := range []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410,
	} {
		t.Run(ratio.String(), func(t *testing.T) {
			parent := image.NewYCbCr(image.Rect(0, 0, 21, 19), ratio)
			for i := range parent.Y {
				parent.Y[i] = byte(i * 19)
			}
			for i := range parent.Cb {
				parent.Cb[i], parent.Cr[i] = byte(i*47), byte(i*71)
			}
			img := parent.SubImage(image.Rect(3, 5, 16, 18))
			check := func(t *testing.T, src image.Image) {
				t.Helper()
				clip := Circle(4.3).Translate(5.1, 6.7)
				got, gotOK := ClipImage(src, clip).(*image.NRGBA)
				want, wantOK := ClipImage(genericClippedImage{src}, clip).(*image.NRGBA)
				if !gotOK || !wantOK || got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
					t.Fatal("裁剪后的颜色或边缘覆盖率与逐像素转换不一致")
				}
			}
			check(t, img)
			if ratio == image.YCbCrSubsampleRatio420 {
				var data bytes.Buffer
				if err := jpeg.Encode(&data, img, nil); err != nil {
					t.Fatal(err)
				}
				lazy, err := canvasimage.NewJPEGImage(&data)
				if err != nil {
					t.Fatal(err)
				}
				check(t, lazy)
			}
		})
	}
}

func TestClipImage420MatchesScalarAcrossRowTails(t *testing.T) {
	parent := image.NewYCbCr(image.Rect(0, 0, 79, 45), image.YCbCrSubsampleRatio420)
	for i := range parent.Y {
		parent.Y[i] = byte(i*113 + i/17)
	}
	for i := range parent.Cb {
		parent.Cb[i], parent.Cr[i] = byte(i*47), byte(i*71)
	}
	clip := Circle(17.3).Translate(29.1, 21.7)
	for w := 63; w <= 71; w++ {
		src := parent.SubImage(image.Rect(2, 3, 2+w, 44))
		got, gotOK := ClipImage(src, clip).(*image.NRGBA)
		want, wantOK := ClipImage(genericClippedImage{src}, clip).(*image.NRGBA)
		if !gotOK || !wantOK || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("宽度 %d 的 4:2:0 子图与逐像素转换不同", w)
		}
	}
}

func TestClipImageNRGBAFastPathPreservesPixels(t *testing.T) {
	parent := image.NewNRGBA(image.Rect(-5, -4, 20, 20))
	for y := parent.Bounds().Min.Y; y < parent.Bounds().Max.Y; y++ {
		for x := parent.Bounds().Min.X; x < parent.Bounds().Max.X; x++ {
			parent.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 11), G: uint8(y * 17), B: uint8(x + y), A: uint8((x + 5) * 9)})
		}
	}
	sub, ok := parent.SubImage(image.Rect(2, 3, 12, 14)).(*image.NRGBA)
	if !ok {
		t.Fatal("子图类型不是 NRGBA")
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, sub); err != nil {
		t.Fatal(err)
	}
	lazy, err := canvasimage.NewPNGImage(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		img  image.Image
	}{
		{"非零原点子图", sub},
		{"延迟解码图片", lazy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clip := Circle(4.3).Translate(4.7, 5.1)
			want, ok := ClipImage(genericClippedImage{tc.img}, clip).(*image.NRGBA)
			if !ok {
				t.Fatal("通用路径结果不是 NRGBA")
			}
			got, ok := ClipImage(tc.img, clip).(*image.NRGBA)
			if !ok {
				t.Fatal("快路径结果不是 NRGBA")
			}
			if got.Bounds() != want.Bounds() || !bytes.Equal(got.Pix, want.Pix) {
				t.Fatal("裁剪结果与通用路径不一致")
			}
		})
	}
}

type clippedTextCapture struct {
	*Canvas

	text *Text
	clip *Path
	m    Matrix
}

func (r *clippedTextCapture) RenderClippedText(text *Text, matrix Matrix, clip *Path) {
	r.text, r.m, r.clip = text, matrix, clip
}

func TestClippedTextKeepsTextAndCopiesClipAcrossReplay(t *testing.T) {
	t.Parallel()

	family := NewFontFamily("clip-test")

	err := family.LoadFont(goregular.TTF, 0, FontRegular)
	if err != nil {
		t.Fatal(err)
	}

	text := NewTextLine(family.Face(12, Black), "Hello", Left)
	clip := Rectangle(5, 4)
	scene := New(30, 20)
	matrix := Identity.Translate(2, 3).Shear(.2, .1)
	scene.RenderClippedText(text, matrix, clip)
	clip.Translate(100, 100)
	renderer := &clippedTextCapture{Canvas: New(30, 20), m: Identity}
	view := Identity.Scale(2, 3)
	scene.RenderViewTo(renderer, view)

	if renderer.text != text || renderer.m != view.Mul(matrix) || !renderer.clip.Equals(Rectangle(5, 4)) {
		t.Fatal("native replay changed text, transform or the recorded clipping path")
	}

	if scene.MemorySize() <= New(30, 20).MemorySize() {
		t.Fatal("clipped text was not charged to the canvas memory budget")
	}
	// The outline fallback must preserve the recorded text and clipping path.
	fallback := New(30, 20)
	renderClippedText(fallback, text, matrix, renderer.clip)

	if fallback.Empty() || !renderer.clip.Equals(Rectangle(5, 4)) {
		t.Fatal("outline fallback produced no paths or modified the shared clip")
	}
}
