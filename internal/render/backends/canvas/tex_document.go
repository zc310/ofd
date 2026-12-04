package canvas

import (
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/tex"
)

type canvasTeXDocument struct {
	w       io.Writer
	options drawing.TeXOptions
	started bool
	closed  bool
	err     error
}

var (
	errTeXOutputEmpty    = errors.New("TeX 输出为空")
	errTeXResolution     = errors.New("TeX 合成分辨率无效")
	errTeXDocumentClosed = errors.New("TeX 文档已关闭")
	errTeXSurfaceInvalid = errors.New("不兼容的 TeX 矢量表面")
)

func newCanvasTeXDocument(w io.Writer, options drawing.TeXOptions) (drawing.TeXDocument, error) {
	if w == nil {
		return nil, errTeXOutputEmpty
	}
	if options.Resolution == 0 {
		options.Resolution = canvas.DPI(96)
	}
	if options.Resolution <= 0 || math.IsNaN(float64(options.Resolution)) || math.IsInf(float64(options.Resolution), 0) {
		return nil, errTeXResolution
	}
	return &canvasTeXDocument{w: w, options: options}, nil
}

// Write 为文档包装和逐页 PGF 共享首次写入错误，避免错误后继续输出。
func (d *canvasTeXDocument) Write(data []byte) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	n, err := d.w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	d.err = err
	return n, err
}

func (d *canvasTeXDocument) AddPage(page drawing.VectorSurface) error {
	if d.closed {
		return errTeXDocumentClosed
	}
	if d.err != nil {
		return d.err
	}
	surface, ok := page.(canvasVectorSurface)
	if !ok {
		return errTeXSurfaceInvalid
	}
	if !d.started {
		d.started = true
		fmt.Fprint(d, "\\documentclass{article}\n\\usepackage{pgf}\n\\pagestyle{empty}\n\\begin{document}\n"+
			"\\hoffset=-1in\n\\voffset=-1in\n")
		if d.err != nil {
			return d.err
		}
	}
	c := surface.c
	// 纸张尺寸沿用 GB/T 33190—2016 §8.1.3 的毫米值；canvas 已转换轴向。
	fmt.Fprintf(d, "\\begingroup\n\\ifdefined\\pdfpagewidth\n\\pdfpagewidth=%gmm\\pdfpageheight=%gmm\n"+
		"\\else\n\\pagewidth=%gmm\\pageheight=%gmm\n\\fi\n\\shipout\\hbox{%%\n", c.W, c.H, c.W, c.H)
	if d.err != nil {
		return d.err
	}
	probe := &compositePageProbe{width: c.W, height: c.H, fallback: c.HasMultiplyImages()}
	if !probe.fallback {
		c.RenderTo(probe)
	}
	if probe.err != nil {
		d.err = probe.err
		return d.err
	}
	writer := tex.New(d, c.W, c.H)
	if probe.fallback {
		scene := canvas.New(c.W, c.H)
		style := canvas.DefaultStyle
		style.Fill = canvas.Paint{Color: color.RGBA{R: 255, G: 255, B: 255, A: 255}}
		scene.RenderPath(canvas.Rectangle(c.W, c.H), style, canvas.Identity)
		scene.RenderCanvas(c, canvas.Identity)
		img := rasterize(scene, canvas.Resolution(d.options.Resolution), canvas.DefaultColorSpace, nil)
		writer.RenderImage(img, canvas.Identity.Scale(c.W/float64(img.Bounds().Dx()), c.H/float64(img.Bounds().Dy())))
	} else {
		c.RenderTo(writer)
	}
	d.err = writer.Close()
	fmt.Fprint(d, "%\n}\n\\endgroup\n")
	return d.err
}

func (d *canvasTeXDocument) Close() error {
	if !d.closed {
		d.closed = true
		if d.started {
			fmt.Fprint(d, "\\end{document}\n")
		}
	}
	return d.err
}
