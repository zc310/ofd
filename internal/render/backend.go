package render

import (
	"errors"
	"image"
	"image/draw"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
)

// Backend 是后端契约的别名：插件后端通过 drawing 共享契约，
// 通过 geom 共享几何类型。
type Backend = drawing.Backend

// BackendCanvas 是内置的 tdewolff/canvas 光栅后端名。canvas 实现位于
// internal/render/backends/canvas，需空白导入该包注册后方可使用。
const BackendCanvas = drawing.BackendCanvas

// RasterizePage 把指定页面栅格化为 RGBA 图像。backendName 选用渲染后端
// （BackendCanvas 需空白导入 internal/render/backends/canvas；其它后端见
// drawing.Backend*，需导入对应插件包）；resolution 决定输出图片的像素密度。
// dst 为 nil 时分配新图像，非 nil 时复用调用方独占的缓冲，之前返回的像素会被覆盖。
// 后端支持 RasterTo 时直接复用，否则将新图复制到 dst。
// 渲染文档已关闭时返回错误。
func (p *Document) RasterizePage(page *parser.Page, backendName string, resolution geom.Resolution, dst *image.RGBA) (*image.RGBA, error) {
	return p.rasterizePageReport(page, backendName, resolution, nil, dst)
}

// RasterizePageWithReport 返回页面位图和本次绘制的资源用量、可恢复诊断。
// dst 的分配、复用及独占要求与 RasterizePage 一致。
func (p *Document) RasterizePageWithReport(page *parser.Page, backendName string, resolution geom.Resolution, dst *image.RGBA) (*image.RGBA, Report, error) {
	report := &renderReportBuilder{}
	img, err := p.rasterizePageReport(page, backendName, resolution, report, dst)
	return img, report.Snapshot(), err
}

func (p *Document) rasterizePageReport(page *parser.Page, backendName string, resolution geom.Resolution, report *renderReportBuilder, dst *image.RGBA) (*image.RGBA, error) {
	if err := p.beginOperation(); err != nil {
		return nil, err
	}
	defer p.operations.Done()
	if page == nil {
		return nil, errors.New("页面为空")
	}
	lease, err := page.AcquireLease()
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	var budget renderBudget
	budget.reset()
	budget.Report = report
	if report != nil {
		report.PageID = page.ID
	}
	content := lease.Content()
	if content == nil || content.Area == nil {
		return nil, errors.New("页面内容为空")
	}
	box := content.Area.PhysicalBox
	b, err := NewBackend(backendName, box.Width, box.Height, resolution)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errors.New("未注册栅格后端")
	}
	p.drawPage(b, page, content, &budget)
	if target, ok := b.(interface {
		RasterTo(dst *image.RGBA) *image.RGBA
	}); ok {
		return target.RasterTo(dst), nil
	}
	img := b.Raster()
	if dst == nil || img == nil {
		return img, nil
	}
	bounds := img.Bounds()
	if dst.Rect != bounds {
		*dst = *image.NewRGBA(bounds)
	}
	draw.Draw(dst, bounds, img, bounds.Min, draw.Src)
	return dst, nil
}
