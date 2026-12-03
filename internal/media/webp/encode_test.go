//go:build !(android && (arm || 386)) || (ofd_libwebp && cgo)

package webpcodec

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io"
	"strconv"
	"testing"

	"golang.org/x/image/webp"
)

func TestEncodeWebPPreservesAlphaAndNonzeroBounds(t *testing.T) {
	src := image.NewNRGBA(image.Rect(3, 5, 35, 37))
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			alpha := uint8(128)
			if x < 19 {
				alpha = 0
			}
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 80, B: 30, A: alpha})
		}
	}
	var output bytes.Buffer
	if err := Encode(&output, src); err != nil {
		t.Fatal(err)
	}
	got, err := webp.Decode(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("WebP 无法解码: %v", err)
	}
	if got.Bounds() != image.Rect(0, 0, 32, 32) {
		t.Fatalf("尺寸 = %v", got.Bounds())
	}
	for _, sample := range []struct {
		x     int
		alpha uint32
	}{{4, 0}, {28, 128 * 257}} {
		_, _, _, alpha := got.At(sample.x, 16).RGBA()
		if alpha != sample.alpha {
			t.Fatalf("x=%d 的 alpha = %d，期望 %d", sample.x, alpha, sample.alpha)
		}
	}
	// 验证渲染器的预乘 RGBA 输入不会在透明边缘变暗。
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
	output.Reset()
	if err := Encode(&output, rgba); err != nil {
		t.Fatal(err)
	}
	got, err = webp.Decode(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	pixel, ok := color.NRGBAModel.Convert(got.At(28, 16)).(color.NRGBA)
	if !ok {
		t.Fatal("无法转换为 NRGBA")
	}
	if pixel.A != 128 || pixel.R < 160 || pixel.G < 45 || pixel.B > 70 {
		t.Fatalf("半透明像素颜色异常: %#v", pixel)
	}
}

type webpFailWriter struct {
	err error
}

func (w webpFailWriter) Write([]byte) (int, error) { return 0, w.err }

func TestEncodeWebPReportsWriteFailuresAndInvalidSize(t *testing.T) {
	failure := errors.New("写入失败")
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for _, test := range []struct {
		writer io.Writer
		want   error
	}{
		{webpFailWriter{failure}, failure},
		{webpFailWriter{}, io.ErrShortWrite},
	} {
		if err := Encode(test.writer, img); !errors.Is(err, test.want) {
			t.Fatalf("写入错误 = %v，期望 %v", err, test.want)
		}
	}
	for _, img := range []image.Image{nil, image.NewNRGBA(image.Rectangle{}), &image.Uniform{C: color.White}} {
		if err := Encode(io.Discard, img); err == nil {
			t.Fatal("无效图像尺寸应报错")
		}
	}
}

func TestConcurrentWebPEncoding(t *testing.T) {
	t.Parallel()
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.NRGBA{R: 180, G: 60, B: 30, A: 128}), image.Point{}, draw.Src)
	for i := range 8 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			var output bytes.Buffer
			if err := Encode(&output, src); err != nil {
				t.Fatal(err)
			}
			img, err := webp.Decode(bytes.NewReader(output.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, alpha := img.At(32, 32).RGBA()
			if alpha != 128*257 {
				t.Fatalf("透明度 = %d", alpha)
			}
		})
	}
}
