package canvas

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
)

// 比较预热后完整绘制和输出缓冲复用，不包含 PNG 编码。
func BenchmarkRasterPageReuse(b *testing.B) {
	for _, fixture := range []struct {
		name string
		page int
	}{{"999", 0}, {"intro", 41}, {"y", 0}} {
		b.Run(fmt.Sprintf("%s/page%d", fixture.name, fixture.page+1), func(b *testing.B) {
			input := filepath.Join("../../../../testdata/ofdrw", fixture.name+".ofd")
			ofd, err := parser.NewOFD(input)
			if errors.Is(err, os.ErrNotExist) {
				b.Skipf("缺少样例 %s", input)
			}
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { _ = ofd.Close() })
			resolution := geom.DPI(150)
			doc := render.NewDocument(color.White, ofd.Documents[0], resolution)
			b.Cleanup(doc.Close)
			if fixture.page >= len(doc.Pages) {
				b.Fatal("样例页数不足")
			}
			page := doc.Pages[fixture.page]
			dst := &image.RGBA{}
			if _, err := doc.RasterizePage(page, render.BackendCanvas, resolution, dst); err != nil {
				b.Fatal(err)
			}
			for _, mode := range []string{"full", "buffer"} {
				b.Run(mode, func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						var err error
						switch mode {
						case "full":
							_, err = doc.RasterizePage(page, render.BackendCanvas, resolution, nil)
						case "buffer":
							_, err = doc.RasterizePage(page, render.BackendCanvas, resolution, dst)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}
