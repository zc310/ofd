package giogpu

import (
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
)

type fallbackImageBackend struct {
	drawing.Backend

	image image.Image
}

func (b *fallbackImageBackend) RenderImage(img image.Image, _ geom.Matrix) {
	b.image = img
}

func TestDarkenFallbackPreservesImageAndClip(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			src.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	base := &fallbackImageBackend{}
	backend := &gpuBackend{Backend: base}
	backend.RenderImageDarken(src, geom.Identity, geom.Rectangle(2, 4))
	if base.image == nil {
		t.Fatal("回退未绘制图片")
	}
	if _, _, _, alpha := base.image.At(0, 2).RGBA(); alpha == 0 {
		t.Fatal("裁剪区域内的图片丢失")
	}
	if _, _, _, alpha := base.image.At(3, 2).RGBA(); alpha != 0 {
		t.Fatal("裁剪区域外的图片可见")
	}
}
