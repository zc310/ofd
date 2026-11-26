package canvas

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
)

func TestSparseImageTargetKeepsSamplingAndTransparentEdges(t *testing.T) {
	for _, origin := range []image.Point{{}, {X: 17, Y: 29}} {
		src := image.NewRGBA(image.Rect(0, 0, 128, 128).Add(origin))
		for y := 40; y < 47; y++ {
			for x := 20; x < 80; x++ {
				// 包含极低 Alpha，不能使用复合单元墨迹估算的 >8 阈值。
				a := uint8(1 + (x+y)%254)
				src.SetRGBA(x+origin.X, y+origin.Y, color.RGBA{R: a, A: a})
			}
		}
		for _, matrix := range []f64.Aff3{
			{1, 0, 11, 0, 1, 19}, {2.7, 0, .13, 0, 1.3, .17},
			{1.7, .4, 19, -.3, 2.1, 47}, {-2, 0, 300, 0, -2, 300},
			{.5, 0, 2, 0, 3, 4},
		} {
			want, got := image.NewRGBA(image.Rect(0, 0, 400, 400)), image.NewRGBA(image.Rect(0, 0, 400, 400))
			draw.Draw(want, want.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
			copy(got.Pix, want.Pix)
			draw.ApproxBiLinear.Transform(want, matrix, src, src.Rect, draw.Over, nil)
			draw.ApproxBiLinear.Transform(sparseImageTarget(got, src, matrix), matrix, src, src.Rect, draw.Over, nil)
			if !bytes.Equal(want.Pix, got.Pix) {
				t.Fatalf("原点%v、矩阵%v下缩小目标窗口改变了采样", origin, matrix)
			}
		}
	}
}

func BenchmarkSparseImageComposite(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(src, image.Rect(100, 480, 900, 510), image.NewUniform(color.RGBA{R: 128, A: 128}), image.Point{}, draw.Src)
	dst := image.NewRGBA(image.Rect(0, 0, 1600, 1600))
	matrix := f64.Aff3{1.5, 0, .13, 0, 1.5, .17}
	for _, sparse := range []bool{false, true} {
		name := "full"
		if sparse {
			name = "sparse"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				target := dst
				if sparse {
					target = sparseImageTarget(dst, src, matrix)
				}
				draw.ApproxBiLinear.Transform(target, matrix, src, src.Rect, draw.Over, nil)
			}
		})
	}
}
