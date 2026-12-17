package canvas

import (
	"errors"
	"fmt"
	"image"
	"io"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/pdf"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/svg"

	"github.com/zc310/ofd/internal/render/backends/canvasconv"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
)

// vector_canvas.go 是 drawing.VectorSurface/PDFDocument 的 canvas 实现（默认注册）。
// 它是核心包内唯一做矢量序列化的文件：替换矢量引擎时删除本文件并注册自定义
// 工厂即可。
type canvasVectorSurface struct {
	c       *canvas.Canvas
	display *canvas.VectorDisplay
}

var (
	errUnsupportedVectorFormat = errors.New("不支持的矢量格式")
	errPDFDocumentClosed       = errors.New("PDF 文档已关闭")
)

func (s canvasVectorSurface) Width() float64  { return s.c.W }
func (s canvasVectorSurface) Height() float64 { return s.c.H }

func (s canvasVectorSurface) Weight() int64 {
	if s.display != nil {
		return s.display.MemorySize()
	}
	return s.c.MemorySize()
}

// RenderTo 将页面记录重放到 canvas 渲染器；调用期间须保持所属文档存活。
// 屏幕渲染器可据此直接消费矢量记录，无需先序列化为 SVG。
func (s canvasVectorSurface) RenderTo(renderer canvas.Renderer) {
	if s.display != nil {
		s.display.RenderViewTo(renderer, canvas.Identity)
		return
	}
	s.c.RenderTo(renderer)
}

// PrepareDisplay 在后台准备印章叠底的矢量裁剪，缩放时复用，不生成页面位图。
func (s canvasVectorSurface) PrepareDisplay() drawing.VectorSurface {
	if s.display != nil || !s.c.HasMultiplyImages() {
		return s
	}
	s.display = s.c.PrepareVectorDisplay()
	return s
}

func (s canvasVectorSurface) Write(w io.Writer, format string) error {
	var writer canvas.Writer
	switch format {
	case "svg":
		writer = func(w io.Writer, c *canvas.Canvas) error {
			options := svg.DefaultOptions
			options.SubsetFonts = true
			renderer := svg.New(w, c.W, c.H, &options)
			c.RenderTo(svgTextRenderer{renderer})
			return renderer.Close()
		}
	default:
		return fmt.Errorf("%w %q", errUnsupportedVectorFormat, format)
	}
	return s.c.Write(w, writer)
}

type svgTextRenderer struct {
	*svg.SVG
}

func (r svgTextRenderer) RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithMultiply(func() { scene.RenderViewTo(r, matrix) })
}

func (r svgTextRenderer) RenderCanvasDarken(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithDarken(func() { scene.RenderViewTo(r, matrix) })
}

func (r svgTextRenderer) RenderClippedText(text *canvas.Text, matrix canvas.Matrix, clip *canvas.Path) {
	r.RenderClippedTextWith(text, matrix, clip, func() { r.RenderText(text, matrix) })
}

func (r svgTextRenderer) RenderPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix) {
	// SVG没有固定输出DPI，细线按屏幕预览的参考设备换算；
	// 与图片预览共用规则，避免字形轮廓描边在浏览器里几乎消失。
	style = canvasconv.MinimumStrokeStyle(style, matrix, geom.DefaultResolution)
	r.SVG.RenderPath(path, style, matrix)
}

func (r svgTextRenderer) RenderClippedPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix, clip *canvas.Path) {
	style = canvasconv.MinimumStrokeStyle(style, matrix, geom.DefaultResolution)
	r.SVG.RenderClippedPath(path, style, matrix, clip)
}

func (r svgTextRenderer) RenderClippedImage(img image.Image, matrix canvas.Matrix, clip *canvas.Path) {
	if img == nil || clip == nil || clip.Empty() {
		return
	}
	// canvas 裁剪路径使用图片局部的左下原点、Y 向上坐标；SVG 写入器把
	// 图片放入左上原点、Y 向下的 <g>，必须同步翻转裁剪路径。否则上下不对称
	// 的图形会被镜像后的裁剪区切掉（如 VectorApple 的苹果边缘）。
	// OFD 裁剪仍遵循 GB/T 33190—2016 8.4；这里只适配 SVG 的局部坐标。
	flip := canvas.Identity.Translate(0, float64(img.Bounds().Dy())).ReflectY()
	r.SVG.RenderClippedImage(img, matrix, clip.Copy().Transform(flip))
}

func (r svgTextRenderer) RenderText(text *canvas.Text, matrix canvas.Matrix) {
	gradient, synthetic := false, false
	text.WalkSpans(func(_, _ float64, span canvas.TextSpan) {
		if span.IsText() {
			gradient = gradient || span.Face.Fill.IsGradient()
			synthetic = synthetic || span.Face.FauxBold != 0 || span.Face.FauxItalic != 0
		}
	})
	if gradient || synthetic {
		// SVG 的 userSpaceOnUse 渐变随 <text transform> 再变换一次，而写出器
		// 已将渐变变换到页面坐标。改为矢量轮廓，使渐变和路径使用同一页面空间。
		// 合成字重/倾斜也复用已整形轮廓，避免浏览器再次合成改变字形边缘和可见字距。
		// 字形原点保持 GB/T 33190—2016 §11.3 表46 的定位，不添加额外字距。
		text.RenderTo(r.SVG, matrix, 0)
		if synthetic {
			// 保留可搜索的文字，不改写共享字体面或字形队列；可见部分仅由上述轮廓绘制。
			text.WalkSpans(func(x, y float64, span canvas.TextSpan) {
				if !span.IsText() {
					return
				}
				face := *span.Face
				face.Fill, face.Deco = canvas.Paint{}, nil
				face.FauxBold, face.FauxItalic = 0, 0
				line := canvas.NewTextLine(&face, span.Text, canvas.Left)
				line.WritingMode, line.TextOrientation = text.WritingMode, text.TextOrientation
				line.WalkLines(func(_ float64, spans []canvas.TextSpan) {
					if len(spans) == 1 {
						copySpan := span
						copySpan.Face, copySpan.X = &face, 0
						spans[0] = copySpan
					}
				})
				r.SVG.RenderText(line, matrix.Translate(x, y))
			})
		}
		return
	}
	r.SVG.RenderText(text, matrix)
}

func (s canvasVectorSurface) Rasterize(resolution geom.Resolution, dst *image.RGBA) *image.RGBA {
	return rasterize(s.c, canvas.Resolution(resolution), canvas.DefaultColorSpace, dst)
}

type canvasPDFDocument struct {
	w        io.Writer
	options  pdf.Options
	doc      *pdf.PDF
	closed   bool
	closeErr error
}

func newCanvasPDFDocument(w io.Writer, options drawing.PDFOptions) (drawing.PDFDocument, error) {
	if w == nil {
		return nil, errors.New("PDF 输出为空")
	}
	imageEncoding := cimage.Lossless
	if options.LossyImages {
		imageEncoding = cimage.Lossy
	}
	return &canvasPDFDocument{
		w: w,
		options: pdf.Options{
			Compress:          options.Compress,
			SubsetFonts:       options.SubsetFonts,
			OmitExternalFonts: !options.EmbedExternalFonts,
			ImageEncoding:     imageEncoding,
			Producer:          options.Producer,
			CreationDate:      options.CreationDate,
			ModDate:           options.ModDate,
			OmitCreationDate:  options.OmitCreationDate,
		},
	}, nil
}

func (d *canvasPDFDocument) AddPage(page drawing.VectorSurface, links []drawing.PageLink) error {
	if d.closed {
		return errPDFDocumentClosed
	}
	surface, ok := page.(canvasVectorSurface)
	if !ok {
		return errors.New("不兼容的矢量表面")
	}
	if d.doc == nil {
		d.doc = pdf.New(d.w, surface.c.W, surface.c.H, &d.options)
	} else {
		d.doc.NewPage(surface.c.W, surface.c.H)
	}
	surface.c.RenderTo(pdfTextRenderer{PDF: d.doc, width: surface.c.W, height: surface.c.H})
	// 链接注解必须挂在当前页上：canvas 在 NewPage/Close 时才把页对象写出，所以只能在
	// RenderTo 之后、开下一页之前添加，本文件的 AddPage 恰好圈定了这个窗口。
	for _, link := range links {
		x0, y0, x1, y1 := link.Rect(surface.c.H)
		rect := canvas.Rect{X0: x0, Y0: y0, X1: x1, Y1: y1}
		if link.Target == nil {
			d.doc.AddLink(link.URI, rect)
			continue
		}
		// 名称树在 Close 时才构建，锚点可以先于目标页登记，因此向前跳和向后跳
		// 都能表达；AddAnchor 只能绑到当前页，向后跳必须走带页序的接口。
		d.doc.AddDestToPage(link.Target.Page, link.Target.PageHeight, link.Target.Name,
			destSpec(*link.Target))
		d.doc.AddLink("#"+link.Target.Name, rect)
	}
	return nil
}

// destSpec 把 OFD 跳转目标原样映射为 canvas 的目的地描述。
//
// canvas 的 Dest 坐标同样以左上角为原点、单位 mm，由 AddDestToPage 按目标页高翻转到
// PDF 的左下角原点，因此这里不做任何翻转。目的地类型逐类对应，不经过「用矩形形状
// 反推类型」的中间层——那会把 Left 为 0 的 XYZ 误判成 FitH，并且无法表达 Zoom。
func destSpec(target drawing.LinkTarget) pdf.Dest {
	switch target.Type {
	case drawing.DestFitH:
		return pdf.Dest{Kind: pdf.DestFitH, Y: target.Top}
	case drawing.DestFitV:
		return pdf.Dest{Kind: pdf.DestFitV, X: target.Left}
	case drawing.DestXYZ:
		return pdf.Dest{Kind: pdf.DestXYZ, X: target.Left, Y: target.Top, Zoom: target.Zoom}
	case drawing.DestFitR:
		return pdf.Dest{
			Kind: pdf.DestFitR,
			X0:   target.Left, Y0: target.Top,
			X1: target.Right, Y1: target.Bottom,
		}
	}
	return pdf.Dest{Kind: pdf.DestFit}
}

func (d *canvasPDFDocument) AddOutlines(outlines []drawing.PageOutline) error {
	if d.closed {
		return errPDFDocumentClosed
	}
	if d.doc == nil {
		// 目标页尚不存在，绑定页序没有意义。调用方应至少写入一页。
		return errors.New("尚未写入任何页面，无法添加大纲")
	}
	for _, outline := range outlines {
		if outline.URI != "" && outline.Target == nil {
			writer, ok := any(d.doc).(interface{ AddOutlineURI(string, int, string) })
			if !ok {
				return errors.New("PDF 写入器不支持 URI 大纲，需要包含 AddOutlineURI 的 canvas 版本")
			}
			writer.AddOutlineURI(outline.Title, outline.Level, outline.URI)
			continue
		}
		if outline.Target == nil {
			// 没有页面目标也没有URI的条目无法执行跳转。
			continue
		}
		d.doc.AddOutlineToPage(outline.Target.Page, outline.Target.PageHeight,
			outline.Title, outline.Level, destSpec(*outline.Target))
	}
	return nil
}

func (d *canvasPDFDocument) Close() error {
	if !d.closed {
		d.closed = true
		if d.doc != nil {
			d.closeErr = d.doc.Close()
		}
	}
	return d.closeErr
}

// newCanvasVectorSurface 创建 canvas 矢量表面并回调绘制：调用方不直接接触
// canvas 类型，矢量画布的创建与封装集中在 canvas 适配层。
func newCanvasVectorSurface(width, height float64, draw func(drawing.DrawContext)) drawing.VectorSurface {
	c := canvas.New(width, height)
	if draw != nil {
		draw(newCanvasBackend(canvas.NewContext(c)))
	}
	return canvasVectorSurface{c: c}
}
