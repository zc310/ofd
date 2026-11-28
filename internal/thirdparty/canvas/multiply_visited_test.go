package canvas

import (
	"image"
	"testing"

	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func TestHasMultiplyImagesHandlesSharedAndCyclicScenes(t *testing.T) {
	leaf := New(10, 10)
	leaf.RenderImage(image.NewRGBA(image.Rect(0, 0, 1, 1)), Identity)
	parent := New(10, 10)
	parent.RenderCanvas(leaf, Identity)
	parent.RenderCanvas(leaf, Identity)
	// 构造不符合 RenderCanvas 契约的环，确认检测本身仍能终止。
	leaf.RenderCanvas(parent, Identity)
	if parent.HasMultiplyImages() {
		t.Fatal("普通图片不应需要混合")
	}
	leaf.RenderImage(&cimage.DarkenImage{Image: image.NewRGBA(image.Rect(0, 0, 1, 1))}, Identity)
	if !parent.HasMultiplyImages() {
		t.Fatal("共享子场景中的变暗图片未被发现")
	}
}
