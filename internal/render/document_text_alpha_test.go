package render

import (
	"strconv"
	"testing"

	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/image/font/gofont/goregular"
)

func TestDefaultBlackTextRespectsObjectAlpha(t *testing.T) {
	if err := RegisterFallbackFont(goregular.TTF, t.Name(), FontRegular); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := UnregisterFallbackFont(t.Name()); err != nil {
			t.Error(err)
		}
	}()
	doc := NewDocument(nil, nil, 0)
	defer doc.Close()
	if err := doc.UseFallbackFont(t.Name()); err != nil {
		t.Fatal(err)
	}
	for _, alpha := range []uint8{0, 127, 255} {
		t.Run(strconv.Itoa(int(alpha)), func(t *testing.T) {
			//nolint:modernize // 显式保留嵌入字段类型，兼容当前 Go 编译器。
			object := spec.TextObject{CtText: spec.CtText{
				CTGraphicUnit: spec.CTGraphicUnit{Boundary: spec.StBox{Width: 50, Height: 15}, Alpha: &alpha},
				Size:          10,
				TextCode:      []spec.TextCode{{Y: 10, Value: "Alpha"}},
			}}
			surface, err := NewVectorSurface(50, 15, func(ctx DrawContext) {
				doc.Text(ctx, object, nil, spec.StBox{Width: 50, Height: 15})
			})
			if err != nil {
				t.Fatal(err)
			}
			img := surface.Rasterize(geom.DPI(144), nil)
			var maxAlpha uint8
			for y := range img.Bounds().Dy() {
				for x := range img.Bounds().Dx() {
					maxAlpha = max(maxAlpha, img.RGBAAt(x, y).A)
				}
			}
			if maxAlpha != alpha {
				t.Fatalf("默认黑色文字的最大 Alpha=%d，期望 %d", maxAlpha, alpha)
			}
		})
	}
}
