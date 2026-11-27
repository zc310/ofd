package pdf2ofd

import (
	"image"
	"image/color"
	"image/draw"
	"reflect"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/font/gofont/goregular"
)

func TestTransparencyLocalRasterMatchesFullPageWithStrokeAndTransformedText(t *testing.T) {
	// 合成窗口使用非零像素原点；窗口之外的路径中心线仍可通过宽描边伸入窗口。
	// 同时保留旋转文字、低 alpha 图片和图元顺序，逐像素对照整页栅格。
	r := image.Rect(120, 120, 240, 240)
	tile := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	tile.SetNRGBA(0, 0, color.NRGBA{R: 219, G: 73, B: 51, A: 17})
	tile.SetNRGBA(1, 0, color.NRGBA{R: 19, G: 173, B: 151, A: 127})
	tile.SetNRGBA(0, 1, color.NRGBA{R: 139, G: 23, B: 251, A: 213})
	tile.SetNRGBA(1, 1, color.NRGBA{R: 239, G: 123, B: 51, A: 255})
	data, format, err := encodePNGImage(tile)
	if err != nil {
		t.Fatal(err)
	}
	for _, background := range []bool{false, true} {
		t.Run(map[bool]string{false: "透明背景", true: "不透明背景"}[background], func(t *testing.T) {
			stroke, alpha := true, uint8(153)
			items := []creator.Item{
				creator.Path{X: 1, Y: 1, Width: 2, Height: 2, Data: "M 0 0 L 2 0 L 2 2 L 0 2 C", Fill: true},
				creator.Text{X: 1, Y: 26, Width: 8, Height: 3, Font: "Go", Size: 2, Value: "Outside"},
			}
			if background {
				items = append(items, creator.Path{Width: 30, Height: 30, Data: "M 0 0 L 30 0 L 30 30 L 0 30 C", Fill: true, FillColor: &creator.Color{R: 35, G: 93, B: 151}})
			}
			items = append(items,
				creator.Path{X: 8, Y: 9, Width: .001, Height: 14, Data: "M 0 0 L 0 14", Stroke: true, StrokeSet: &stroke, LineWidth: 6, MiterLimit: 6, StrokeColor: &creator.Color{R: 251, G: 67, B: 29}},
				creator.Text{X: 13, Y: 12, Width: 5, Height: 9, Font: "Go", Size: 3, Value: "Crop", CTM: &creator.CTM{0, 1, -1, 0, 4, 0}},
				creator.Image{X: 15, Y: 14, Width: 10, Height: 10, Data: data, Format: format, Alpha: &alpha},
			)
			document := creator.Document{Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}}}
			page := creator.Page{Area: &creator.PageArea{PhysicalBox: &creator.Box{Width: 30, Height: 30}}, Items: items}
			original := append([]creator.Item(nil), items...)
			p := pdfInterpreter{page: &page, document: &document}
			full, err := p.rasterTransparency(items, image.Rect(0, 0, 355, 355))
			if err != nil {
				t.Fatal(err)
			}
			local, err := p.rasterTransparency(items, r)
			if err != nil {
				t.Fatal(err)
			}
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if got, want := local.NRGBAAt(x, y), full.NRGBAAt(x, y); got != want {
						t.Fatalf("局部栅格像素 (%d,%d)=%v，整页=%v", x, y, got, want)
					}
				}
			}
			if !reflect.DeepEqual(items, original) {
				t.Fatal("局部栅格化改写了原页面图元")
			}
		})
	}
}

func TestTransparencyRasterCopyPreservesUnpremultipliedChannels(t *testing.T) {
	// 穷举透明度及单通道值，独立对照原先逐像素 color.Model 转换的结果。
	source := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for a := range 256 {
		for c := 0; c <= a; c++ {
			source.SetRGBA(c, a, color.RGBA{R: uint8(c), G: uint8(a - c), B: uint8(c / 2), A: uint8(a)})
		}
	}
	target := image.NewNRGBA(image.Rect(7, 11, 263, 267))
	draw.Draw(target, target.Rect, source, image.Point{}, draw.Src)
	reference := image.NewNRGBA(source.Rect)
	for a := range 256 {
		for c := 0; c <= a; c++ {
			reference.Set(c, a, source.At(c, a))
			want := reference.NRGBAAt(c, a)
			if got := target.NRGBAAt(c+7, a+11); got != want {
				t.Fatalf("alpha=%d 通道=%d：复制=%v，原转换=%v", a, c, got, want)
			}
		}
	}
}
