package media

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestPNGTextureDistinguishesLightShadingFromFlatBackground(t *testing.T) {
	img := image.NewRGBA(image.Rect(3, 5, 328, 102))
	img.Rect.Max.X -= 4
	for _, tc := range []struct {
		base, delta byte
		want        bool
	}{
		{255, 0, false}, {240, 2, true}, {240, 30, false}, {100, 2, false},
	} {
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				i := y*img.Stride + 4*x
				img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = tc.base, tc.base, tc.base-byte(y%2)*tc.delta, 255
			}
		}
		if got := hasLightPNGTexture(img); got != tc.want {
			t.Fatalf("底色 %d、行差 %d：底纹判断为 %t", tc.base, tc.delta, got)
		}
	}
}

func TestPNGRepeatedRowsRequireDominantColor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 80))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetRGBA(x, y, color.RGBA{R: byte(x), A: 255})
		}
	}
	if !hasRepeatedRows(img) || pngHasDominantColor(img) {
		t.Fatal("重复的多色渐变行不应被判定为大面积同色")
	}
	draw.Draw(img, image.Rect(1, 0, 320, 80), image.White, image.Point{}, draw.Src)
	if !pngHasDominantColor(img) {
		t.Fatal("应识别带有窄边的大面积白色背景")
	}
}

func TestPNGRepeatedRowsRejectsChangingMargin(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 321, 80))
	img.Rect.Max.X--
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for y := range img.Rect.Dy() {
		img.Pix[y*img.Stride+319*4] = byte(y)
	}
	if hasRepeatedRows(img) {
		t.Fatal("每行末尾均不同，不应启用重复行压缩")
	}
	for y := range img.Rect.Dy() {
		img.Pix[y*img.Stride+319*4] = 255
		img.Pix[y*img.Stride+320*4] = byte(y)
	}
	if !hasRepeatedRows(img) {
		t.Fatal("行尾填充不应影响重复行判断")
	}
	if hasRepeatedRows(image.NewRGBA(image.Rect(0, 0, 320, 1))) {
		t.Fatal("单行图像没有相邻行")
	}
}

func TestPNGDominantColorThreshold(t *testing.T) {
	img := image.NewRGBA(image.Rect(3, 5, 19, 21))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	// 256 个采样点中，主色至少需要占 231 个。
	for i := range 25 {
		img.Pix[4*i] = 0
	}
	if !pngHasDominantColor(img) {
		t.Fatal("231 个同色采样点应达到阈值")
	}
	img.Pix[4*25] = 0
	if pngHasDominantColor(img) {
		t.Fatal("230 个同色采样点不应达到阈值")
	}
	if pngHasDominantColor(image.NewRGBA(image.Rect(0, 0, 15, 16))) {
		t.Fatal("尺寸不足时应跳过采样")
	}
}

func TestPNGCompactPreservesSparsePagePixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(3, 5, 643, 485))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 0, G: 140, B: 207, A: 255}), image.Point{}, draw.Src)
	// 多色区域超过调色板上限，前后均有连续的同色行。
	for y := 210; y < 250; y++ {
		for x := 180; x < 460; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y * 5), B: uint8(x + y), A: 255})
		}
	}
	var output bytes.Buffer
	if err := EncodePNGCompact(&output, img); err != nil {
		t.Fatal(err)
	}
	requireSamePNGPixels(t, output.Bytes(), img)
}

func TestPNGCompactPreservesComplexPagesAcrossRepeatedBands(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 128))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255})
		}
	}
	for y := 16; y < 86; y++ {
		copy(img.Pix[y*img.Stride:], img.Pix[15*img.Stride:16*img.Stride])
	}
	var got bytes.Buffer
	if err := EncodePNGCompact(&got, img); err != nil {
		t.Fatal(err)
	}
	requireSamePNGPixels(t, got.Bytes(), img)
}
