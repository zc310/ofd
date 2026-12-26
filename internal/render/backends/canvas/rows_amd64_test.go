//go:build !purego

package canvas

import (
	"bytes"
	"slices"
	"testing"
)

func TestOpaqueVectorRowIgnoresBackgroundAndKeepsOutsidePixels(t *testing.T) {
	if !useVectorRows() {
		t.Skip("需要 AVX2")
	}
	row := []linearPixel{{}, {255.75, 256, 511.5, 65534.99999999999}, {0, 0, 0, 65535}, {}}
	dst := bytes.Repeat([]byte{255}, 4*len(row))
	blendOpaqueRowAVX2(dst, row, row, 0.5)
	want := []byte{255, 255, 255, 255, 0, 1, 1, 255, 0, 0, 0, 255, 255, 255, 255, 255}
	if !bytes.Equal(dst, want) {
		t.Fatalf("不透明行合成为 %v，期望 %v", dst, want)
	}
}

func TestVectorRowsMatchGoAcrossAlphaPairs(t *testing.T) {
	if !useVectorRows() {
		t.Skip("需要 AVX2")
	}
	const n = 256 * 256
	src := make([]byte, 8*n)
	xs := make([]axisSample, n)
	for i := range xs {
		copy(src[8*i:], []byte{255, byte(i), 127, byte(i >> 8), 0, 254, byte(i >> 8), byte(i)})
		xs[i] = axisSample{2 * i, 2*i + 1, float64(i%101) / 101}
	}
	want, got := make([]linearPixel, n), make([]linearPixel, n)
	scaleNRGBARow(want, src, xs)
	scaleRowAVX2(got, src, xs)
	if !slices.Equal(want, got) {
		t.Fatal("水平插值与 Go 实现不同")
	}
	slices.Reverse(got)
	for _, v := range []float64{0, 0.125, 0.5, 0.99, 1} {
		a, b := bytes.Clone(src[:4*n]), bytes.Clone(src[:4*n])
		blendNRGBARows(a, want, got, v)
		blendRowAVX2(b, want, got, v)
		if !bytes.Equal(a, b) {
			t.Fatalf("垂直权重 %g 时合成与 Go 实现不同", v)
		}
	}
}
