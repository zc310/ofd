package canvas

import (
	"image"
	"image/color"
	"testing"
)

func TestMemorySizeCountsSharedImageOnceAcrossScenes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	child := New(100, 100)
	child.RenderImage(img, Identity)
	parent := New(200, 100)
	parent.RenderImage(img, Identity)
	parent.RenderCanvas(child, Identity.Translate(100, 0))
	shared := parent.MemorySize()

	// 改成另一张图片后，绘制记录数量相同，保留的像素多出一份。
	child.layers[0][0].img = image.NewRGBA(img.Bounds())
	if extra := parent.MemorySize() - shared; extra != int64(len(img.Pix)) {
		t.Fatalf("共享图片重复计费: 独立图片增加 %d 字节，期望 %d", extra, len(img.Pix))
	}
}

func TestMemorySizeCountsReusableSceneOnce(t *testing.T) {
	child := New(10, 10)
	child.RenderPath(Rectangle(4, 3), DefaultStyle, Identity)
	parent := New(20, 10)
	parent.RenderCanvas(child, Identity)
	parent.RenderCanvas(child, Identity.Translate(10, 0))
	shared := parent.MemorySize()

	// 两个内容相同但独立的子场景必须分别计费。
	other := New(10, 10)
	other.RenderPath(Rectangle(4, 3), DefaultStyle, Identity)
	parent.layers[0][1].scene = other
	if extra := parent.MemorySize() - shared; extra != other.MemorySize() {
		t.Fatalf("共享子场景重复计费: 独立场景增加 %d 字节，期望 %d", extra, other.MemorySize())
	}
}

type sliceImage []byte

func (sliceImage) ColorModel() color.Model { return color.RGBAModel }
func (sliceImage) Bounds() image.Rectangle { return image.Rect(0, 0, 1, 1) }
func (sliceImage) At(int, int) color.Color { return color.RGBA{} }

func TestMemorySizeAcceptsNonComparableImage(t *testing.T) {
	scene := New(1, 1)
	scene.RenderImage(sliceImage{0, 0, 0, 0}, Identity)
	if scene.MemorySize() <= New(1, 1).MemorySize() {
		t.Fatal("不可比较的图片实现未计入内存估算")
	}
}
