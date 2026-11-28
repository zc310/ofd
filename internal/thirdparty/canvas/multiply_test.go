package canvas

import (
	"image/color"
	"testing"
)

type multiplyPaintCapture struct {
	Renderer

	colors []color.RGBA
}

func (r *multiplyPaintCapture) RenderPath(_ *Path, style Style, _ Matrix) {
	r.colors = append(r.colors, style.Fill.Color)
}

// 通用叠底只记录一次源场景，不修改共享颜色、透明度或路径。
func TestMultiplyLeavesSourceSceneAndPaintUnchanged(t *testing.T) {
	scene := New(10, 10)
	style := DefaultStyle
	style.Fill.Color = color.RGBA{R: 110, G: 10, B: 10, A: 128}
	path := Rectangle(10, 10)
	scene.RenderPath(path, style, Identity)
	before := path.String()
	blended := New(10, 10)
	blended.RenderCanvasMultiply(scene, Identity)
	if !blended.HasMultiplyImages() || scene.HasMultiplyImages() {
		t.Fatal("叠底记录污染了原场景")
	}
	capture := &multiplyPaintCapture{Renderer: New(10, 10)}
	blended.RenderTo(capture)
	if len(capture.colors) != 1 || capture.colors[0] != style.Fill.Color {
		t.Fatalf("叠底重复绘制或改变源颜色、透明度：%v", capture.colors)
	}
	capture.colors = nil
	scene.RenderTo(capture)
	if len(capture.colors) != 1 || capture.colors[0] != style.Fill.Color || path.String() != before {
		t.Fatal("生成混合记录修改了原始颜色或路径")
	}
}
