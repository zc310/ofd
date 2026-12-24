package media

import (
	"image"
	"image/color"
	"testing"
)

func TestResizeLongEdgePreservesAspectRatio(t *testing.T) {
	landscape := image.NewRGBA(image.Rect(0, 0, 4, 2))
	landscape.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	if got := ResizeLongEdge(landscape, 8); got.Bounds().Dx() != 8 || got.Bounds().Dy() != 4 {
		t.Fatalf("landscape bounds = %v; want 8x4", got.Bounds())
	}

	portrait := image.NewRGBA(image.Rect(0, 0, 2, 4))
	if got := ResizeLongEdge(portrait, 8); got.Bounds().Dx() != 4 || got.Bounds().Dy() != 8 {
		t.Fatalf("portrait bounds = %v; want 4x8", got.Bounds())
	}

	square := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if got := ResizeLongEdge(square, 4); got.Bounds().Dx() != 4 || got.Bounds().Dy() != 4 {
		t.Fatalf("square bounds = %v; want 4x4", got.Bounds())
	}
}

func TestResizeLongEdgeKeepsInvalidInput(t *testing.T) {
	if got := ResizeLongEdge(nil, 8); got != nil {
		t.Fatalf("nil image = %v; want nil", got)
	}
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if got := ResizeLongEdge(source, 0); got != source {
		t.Fatal("zero long edge should return the source image")
	}
	empty := image.NewRGBA(image.Rect(0, 0, 0, 0))
	if got := ResizeLongEdge(empty, 8); got != empty {
		t.Fatal("empty image should return the source image")
	}
}
