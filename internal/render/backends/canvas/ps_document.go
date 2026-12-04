package canvas

import (
	"errors"
	"image"
	"image/color"
	"io"
	"math"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/ps"
)

type canvasPSDocument struct {
	w        io.Writer
	options  drawing.PSOptions
	doc      *ps.PS
	closed   bool
	closeErr error
}

var (
	errPSOutputEmpty        = errors.New("PS 输出为空")
	errPSResolution         = errors.New("PS 合成分辨率无效")
	errPSDocumentClosed     = errors.New("PS 文档已关闭")
	errPSSurfaceUnsupported = errors.New("不兼容的矢量表面")
)

func newCanvasPSDocument(w io.Writer, options drawing.PSOptions) (drawing.PSDocument, error) {
	if w == nil {
		return nil, errPSOutputEmpty
	}
	if options.Resolution == 0 {
		options.Resolution = canvas.DPI(96)
	}
	if options.Resolution <= 0 || math.IsNaN(float64(options.Resolution)) || math.IsInf(float64(options.Resolution), 0) {
		return nil, errPSResolution
	}
	return &canvasPSDocument{w: w, options: options}, nil
}

func (d *canvasPSDocument) AddPage(page drawing.VectorSurface) error {
	if d.closed {
		return errPSDocumentClosed
	}
	if d.doc != nil && d.doc.Err() != nil {
		return d.doc.Err()
	}
	surface, ok := page.(canvasVectorSurface)
	if !ok {
		return errPSSurfaceUnsupported
	}
	c := surface.c
	if d.doc == nil {
		d.doc = ps.New(d.w, c.W, c.H, &ps.Options{Creator: d.options.Creator})
	} else if err := d.doc.NewPage(c.W, c.H); err != nil {
		return err
	}
	if err := d.doc.Err(); err != nil {
		return err
	}

	// PS 不支持连续透明度和混合模式；先检查整页，再在实际白色纸面上合成，
	// 避免单独铺白的图片或印章覆盖底图。毫米尺寸遵循 GB/T 33190—2016 §8.1.3；
	// 页面轴向已在 canvasBackend 中转换，此处只由 PS 写入器换算为 point。
	probe := &compositePageProbe{width: c.W, height: c.H, fallback: c.HasMultiplyImages()}
	if !probe.fallback {
		c.RenderTo(probe)
	}
	if probe.err != nil {
		return probe.err
	}
	if probe.fallback {
		scene := canvas.New(c.W, c.H)
		style := canvas.DefaultStyle
		style.Fill = canvas.Paint{Color: color.RGBA{R: 255, G: 255, B: 255, A: 255}}
		scene.RenderPath(canvas.Rectangle(c.W, c.H), style, canvas.Identity)
		scene.RenderCanvas(c, canvas.Identity)
		img := rasterize(scene, canvas.Resolution(d.options.Resolution), canvas.DefaultColorSpace, nil)
		// 向上取整后的像素宽高映射回原物理尺寸，防止页面末端被拉长。
		d.doc.RenderImage(img, canvas.Identity.Scale(c.W/float64(img.Bounds().Dx()), c.H/float64(img.Bounds().Dy())))
	} else {
		c.RenderTo(d.doc)
	}
	return d.doc.Err()
}

func (d *canvasPSDocument) Close() error {
	if !d.closed {
		d.closed = true
		if d.doc != nil {
			d.closeErr = d.doc.Close()
		}
	}
	return d.closeErr
}

// compositePageProbe 检查 PS/TeX 需合成的样式和图片，预检不生成裁剪蒙版或字形交集。
type compositePageProbe struct {
	width, height float64
	fallback      bool
	err           error
}

func (p *compositePageProbe) Size() (float64, float64) { return p.width, p.height }

func (p *compositePageProbe) RenderPath(_ *canvas.Path, style canvas.Style, _ canvas.Matrix) {
	for _, paint := range []canvas.Paint{style.Fill, style.Stroke} {
		if paint.Has() && (!paint.IsColor() || paint.Color.A != 255) {
			p.fallback = true
		}
	}
}

func (p *compositePageProbe) RenderClippedPath(path *canvas.Path, style canvas.Style, m canvas.Matrix, _ *canvas.Path) {
	p.RenderPath(path, style, m)
}

func (p *compositePageProbe) RenderText(text *canvas.Text, m canvas.Matrix) {
	if !p.fallback {
		text.RenderTo(p, m, 0)
	}
}

func (p *compositePageProbe) RenderClippedText(text *canvas.Text, m canvas.Matrix, _ *canvas.Path) {
	p.RenderText(text, m)
}

func (p *compositePageProbe) RenderImage(img image.Image, _ canvas.Matrix) {
	if p.fallback || p.err != nil || img == nil || img.Bounds().Empty() {
		return
	}
	decoded, err := decodedImageOf(img)
	if err != nil {
		p.err = err
		return
	}
	if opaque, ok := decoded.(interface{ Opaque() bool }); ok {
		p.fallback = !opaque.Opaque()
		return
	}
	bounds := decoded.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, a := decoded.At(x, y).RGBA(); a != 65535 {
				p.fallback = true
				return
			}
		}
	}
}

func (p *compositePageProbe) RenderClippedImage(img image.Image, m canvas.Matrix, _ *canvas.Path) {
	p.RenderImage(img, m)
}
