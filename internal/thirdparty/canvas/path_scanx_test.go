package canvas

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/scanx"
)

func TestTransformedScanMatchesCopiedPathWithoutMutation(t *testing.T) {
	for _, path := range []*Path{
		MustParseSVGPath("M1 2 L10 3 Q22 1 20 15 C18 23 2 25 1 2 Z"),
		Circle(8).Translate(12, 12),
	} {
		before := path.String()
		for _, matrix := range []Matrix{
			Identity, Identity.Translate(3.13, 2.17),
			Identity.RotateAbout(27, 12, 12).Scale(1.1, .8),
			{{1, .3, 2}, {.2, -1, 25}},
		} {
			for _, resolution := range []Resolution{DPI(96), DPI(150), DPI(300)} {
				w, h := int(40*resolution.DPMM()), int(40*resolution.DPMM())
				got, want := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewRGBA(image.Rect(0, 0, w, h))
				scan := func(img *image.RGBA, transformed bool) {
					spanner := scanx.NewImgSpanner(img)
					spanner.SetColor(color.Black)
					scanner := scanx.NewScanner(spanner, w, h)
					scanner.SetWinding(true)
					if transformed {
						path.ToScanxScannerTransform(scanner, float64(h), resolution, matrix)
					} else {
						path.Copy().Transform(matrix).ToScanxScanner(scanner, float64(h), resolution)
					}
					scanner.Draw()
				}
				scan(got, true)
				scan(want, false)
				if !bytes.Equal(got.Pix, want.Pix) {
					t.Fatalf("矩阵%v、DPI%g下只读扫描改变了像素", matrix, resolution.DPI())
				}
			}
		}
		if path.String() != before {
			t.Fatal("扫描修改了源路径")
		}
	}
}
