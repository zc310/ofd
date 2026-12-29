package canvas

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"

	"github.com/zc310/ofd/internal/render/backends/canvasconv"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/imageasset"
)

// canvasBackend 是 DrawContext 的 canvas 实现：将共享几何路径及适配后的
// OFD 画笔转发到采用 CartesianIV 的 canvas.Context；字体局部空间直接通过
// RenderText 提交完整矩阵（本包矢量输出 Page()/PDF/SVG 都走这条路径）。
//
// 语义选择：
//   - ClearFill/ClearStroke 用 Transparent 色而非 canvas 的空 Paint：
//     对栅格化结果逐像素等价（空 Paint 不画、透明色画空白亦然）。
//   - TextPath 与 DrawPath 共用当前变换，不额外翻转字形轮廓。
//   - CopyStrokeToFill 复用 canvas 自身保存的描边样式。
type canvasBackend struct {
	ctx *canvas.Context
	// vector 表示该后端用于矢量序列化（PDF/SVG），可以把
	// Linear/RadialGradient 写成原生 Shading，从而保留文字可复制性。
	vector bool
}

// newCanvasBackend 将 canvas.Context 设为左上原点并包装为 DrawContext（矢量输出）。
func newCanvasBackend(ctx *canvas.Context) drawing.DrawContext {
	ctx.SetCoordSystem(canvas.CartesianIV)
	return &canvasBackend{ctx: ctx, vector: true}
}

// ShadingText 实现 drawing.ShadingTextBackend：矢量后端支持把原生
// Linear/RadialGradient 作为文字着色图案序列化。
func (b *canvasBackend) ShadingText() bool { return b.vector }

// ReserveLayers 仅用于记录矢量场景，不影响直接绘制的后端。
func (b *canvasBackend) ReserveLayers(count int) {
	if scene, ok := b.ctx.Renderer.(*canvas.Canvas); ok {
		scene.ReserveLayers(count)
	}
}

// PDFReferenceText 表示原生文字可以交给 PDF 写入器直接编码。
func (b *canvasBackend) PDFReferenceText() bool {
	_, nativeClip := b.ctx.Renderer.(canvas.ClippedTextRenderer)
	return b.vector && nativeClip
}

// WithDarken 将文字绘制记录到子场景，由各输出后端在原底图上混合。
func (b *canvasBackend) WithDarken(draw func()) {
	target := b.ctx.Renderer
	recorder, ok := target.(interface {
		RenderCanvasDarken(scene *canvas.Canvas, matrix canvas.Matrix)
	})
	if !ok {
		draw()
		return
	}
	w, h := target.Size()
	scene := canvas.New(w, h)
	func() {
		b.ctx.Renderer = scene
		defer func() { b.ctx.Renderer = target }()
		draw()
	}()
	recorder.RenderCanvasDarken(scene, canvas.Identity)
}

func (b *canvasBackend) TemplateSurfaces() bool { return b.vector }

func (b *canvasBackend) DrawTemplateSurface(surface drawing.VectorSurface) bool {
	scene, ok := surface.(canvasVectorSurface)
	if !ok {
		return false
	}
	if recorder, ok := b.ctx.Renderer.(interface {
		RenderCanvas(*canvas.Canvas, canvas.Matrix)
	}); ok {
		// 缓存表面已记录为底层 Y 向上空间，重放到 OFD 上下文前还原其页面轴向。
		recorder.RenderCanvas(scene.c, b.CurrentMatrix().Translate(0, scene.c.H).Scale(1, -1))
	} else {
		scene.c.RenderViewTo(b.ctx.Renderer, b.CurrentMatrix().Translate(0, scene.c.H).Scale(1, -1))
	}
	return true
}

// DrawSurfaceMultiply 以正片叠底记录矢量表面；其坐标轴与普通模板表面相同。
func (b *canvasBackend) DrawSurfaceMultiply(surface drawing.VectorSurface) bool {
	scene, ok := surface.(canvasVectorSurface)
	if !ok {
		return false
	}
	recorder, ok := b.ctx.Renderer.(interface {
		RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix)
	})
	if !ok {
		return false
	}
	recorder.RenderCanvasMultiply(scene.c, b.CurrentMatrix().Translate(0, scene.c.H).Scale(1, -1))
	return true
}

func (b *canvasBackend) DrawSealSurface(surface drawing.VectorSurface) bool {
	scene, ok := surface.(canvasVectorSurface)
	if !ok {
		return false
	}
	recorder, ok := b.ctx.Renderer.(interface {
		RenderStamp(scene *canvas.Canvas, matrix canvas.Matrix)
	})
	if !ok {
		return false
	}
	recorder.RenderStamp(scene.c, b.CurrentMatrix().Translate(0, scene.c.H).Scale(1, -1))
	return true
}

func (b *canvasBackend) Push() { b.ctx.Push() }
func (b *canvasBackend) Pop()  { b.ctx.Pop() }

func (b *canvasBackend) Translate(x, y float64) { b.ctx.Translate(x, y) }
func (b *canvasBackend) Scale(sx, sy float64)   { b.ctx.Scale(sx, sy) }
func (b *canvasBackend) Rotate(deg float64)     { b.ctx.Rotate(deg) }

// Transform 右乘当前视图矩阵，与 canvas 的 ComposeView 语义一致。
func (b *canvasBackend) Transform(m geom.Matrix) { b.ctx.ComposeView(m) }

func (b *canvasBackend) CurrentMatrix() geom.Matrix {
	return geom.Matrix(b.ctx.CoordSystemView().Mul(b.ctx.View()))
}

func (b *canvasBackend) SetFillColor(c color.Color) { b.ctx.SetFillColor(c) }
func (b *canvasBackend) SetFillGradient(g geom.Gradient) {
	b.ctx.SetFillGradient(canvasconv.ToCanvasGradient(g))
}
func (b *canvasBackend) SetFillPaint(paint geom.Paint) {
	b.ctx.SetFill(canvasconv.ToCanvasPaint(paint))
}
func (b *canvasBackend) ClearFill() { b.ctx.SetFillColor(canvas.Transparent) }

func (b *canvasBackend) SetStrokeColor(c color.Color) { b.ctx.SetStrokeColor(c) }
func (b *canvasBackend) SetStrokeGradient(g geom.Gradient) {
	b.ctx.SetStrokeGradient(canvasconv.ToCanvasGradient(g))
}
func (b *canvasBackend) SetStrokePaint(paint geom.Paint) {
	b.ctx.SetStroke(canvasconv.ToCanvasPaint(paint))
}
func (b *canvasBackend) ClearStroke() { b.ctx.SetStrokeColor(canvas.Transparent) }
func (b *canvasBackend) CopyStrokeToFill() {
	b.ctx.SetFill(b.ctx.Style.Stroke)
}

func (b *canvasBackend) SetStrokeWidth(w float64) { b.ctx.SetStrokeWidth(w) }

// SetDashes 把 OFD 的绝对长度虚线换算到 canvas 的比例虚线语义。
//
// canvas 的虚线是相对线宽的比例：各渲染器输出前会按线宽缩放虚线数组与相位
// （canvas.ScaleDash，见上游提交 76412ab「Setting dashes in Canvas is
// proportional to the stroke width」，同一提交引入的 Dashed=[3,3] 等常量
// 也是比例值）。而 OFD 的 DashPattern/DashOffset 以毫米为单位、与
// LineWidth 无关，PDF 32000-1 §9.3.6 与 SVG 规范同样规定虚线是用户空间
// 长度、不随线宽缩放。
//
// 因此这里先除掉线宽，由 canvas 侧再乘回来，净效果为零。其余栅格后端由
// rastercore 直接按毫米换算，无需补偿，所以只在本适配层做一次。
func (b *canvasBackend) SetDashes(offset float64, dashes ...float64) {
	lineWidth := b.ctx.Style.StrokeWidth
	if !(lineWidth > 0) {
		b.ctx.SetDashes(offset, dashes...)
		return
	}
	// 极小正线宽会把有限的毫米长度除成 Inf。仅在这种数值边界下提高
	// 线宽下限，并为虚线周期累加及奇数数组的重复留出余量；绝对长度和相位不变。
	largest := math.Abs(offset)
	for _, dash := range dashes {
		largest = math.Max(largest, math.Abs(dash))
	}
	minimum := largest / (math.MaxFloat64 / (2 * float64(len(dashes)+1)))
	if lineWidth < minimum {
		lineWidth = math.Nextafter(minimum, math.Inf(1))
		b.ctx.SetStrokeWidth(lineWidth)
	}
	scaled := make([]float64, len(dashes))
	for i, d := range dashes {
		scaled[i] = d / lineWidth
	}
	b.ctx.SetDashes(offset/lineWidth, scaled...)
}
func (b *canvasBackend) SetStrokeCapper(cap geom.Capper) {
	b.ctx.SetStrokeCapper(canvasconv.ToCanvasCapper(cap))
}
func (b *canvasBackend) SetStrokeJoiner(join geom.Joiner) {
	b.ctx.SetStrokeJoiner(canvasconv.ToCanvasJoiner(join))
}
func (b *canvasBackend) StrokeWidth() float64 { return b.ctx.Style.StrokeWidth }
func (b *canvasBackend) StrokeCapper() geom.Capper {
	return canvasconv.FromCanvasCapper(b.ctx.Style.StrokeCapper)
}
func (b *canvasBackend) StrokeJoiner() geom.Joiner {
	return canvasconv.FromCanvasJoiner(b.ctx.Style.StrokeJoiner)
}
func (b *canvasBackend) SetFillRule(rule geom.FillRule) {
	b.ctx.SetFillRule(rule)
}

func (b *canvasBackend) DrawPath(x, y float64, p *geom.Path) {
	b.ctx.DrawPath(x, y, canvasconv.ToCanvasPath(p))
}

// DrawClippedPath 记录原路径、当前样式及局部裁剪；光栅回放使用覆盖率掩码。
func (b *canvasBackend) DrawClippedPath(path, clip *geom.Path) bool {
	recorder, ok := b.ctx.Renderer.(interface {
		RenderClippedPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix, clip *canvas.Path)
	})
	if !ok {
		return false
	}
	recorder.RenderClippedPath(path, b.ctx.Style, b.CurrentMatrix(), clip)
	return true
}

func (b *canvasBackend) TextPath(p *geom.Path, x, y float64) {
	b.ctx.DrawPath(x, y, canvasconv.ToCanvasPath(p))
}
func (b *canvasBackend) DrawImage(img image.Image, x, y float64, dpmm float64) {
	b.ctx.DrawImage(x, y, canvasImage(img), canvas.DPMM(dpmm))
}

// DrawImageMultiply 记录图片的正片叠底语义，由光栅、PDF 和 SVG 回放时合成。
func (b *canvasBackend) DrawImageMultiply(img image.Image, x, y float64, dpmm float64) {
	b.ctx.DrawImage(x, y, &cimage.MultiplyImage{Image: canvasImage(img)}, canvas.DPMM(dpmm))
}

func (b *canvasBackend) RenderImage(img image.Image, m geom.Matrix) {
	b.ctx.RenderImage(canvasImage(img), canvas.Matrix(m))
}

// RenderImageDarken 在原生裁剪或软件掩码之后保留变暗混合标记。
func (b *canvasBackend) RenderImageDarken(img image.Image, m geom.Matrix, clip *geom.Path) {
	img = &cimage.DarkenImage{Image: canvasImage(img)}
	if clip != nil {
		b.ctx.RenderClippedImage(img, m, clip)
	} else {
		b.ctx.RenderImage(img, m)
	}
}

// ImageClipper 仅在矢量表面记录图片与局部裁剪路径。
func (b *canvasBackend) ImageClipper() drawing.ImageClipper {
	if !b.vector {
		return nil
	}
	return func(img image.Image, m geom.Matrix, clip *geom.Path) {
		b.ctx.RenderClippedImage(canvasImage(img), m, canvasconv.ToCanvasPath(clip))
	}
}

// canvasImage 把保留原始编码字节的懒解码图片转换为 canvas/image.Image，使
// canvas PDF 写入器能按原字节内嵌（DCTDecode 等）；其它图片原样返回。
//
// 构造与缓存由 CanvasImageOnce 一起完成，因此并发渲染同一文档时只会构造一次，
// 也不会出现读到写了一半的接口值。
func canvasImage(img image.Image) image.Image {
	lazy, ok := img.(*imageasset.EncodedImage)
	if !ok {
		return img
	}
	ci := lazy.CanvasImageOnce(func() image.Image {
		var (
			out *cimage.Image
			err error
		)
		switch lazy.Format {
		case "jpeg":
			out, err = cimage.NewJPEGImageFromBytes(lazy.Data, nil)
		case "png":
			out, err = cimage.NewPNGImageFromBytes(lazy.Data)
		}
		if err != nil || out == nil {
			return nil
		}
		// canvas 的 PDF 写入器固定按 DeviceRGB 声明图像，而 Go 的 JPEG 编码器只对
		// 具体的 *image.Gray 输出单通道灰度 JPEG；canvas 快路径会把灰度 PNG 解码成
		// *image.Gray。灰度 JPEG 按 DeviceRGB 解码会错位，表现为整幅图重复/花屏，
		// 因此灰度图跳过原字节内嵌快路径，交回 canvas 走通用 RGB 编码。
		if out.ColorModel() == color.GrayModel {
			return nil
		}
		// canvas 图片自身按需、并发安全地解码；PDF 原字节内嵌无需访问像素，
		// 不在发布包装时提前解码。读取像素的后端仍通过 Image 获取解码结果。
		return out
	})
	if ci == nil {
		return img
	}
	return ci
}

// DrawTextLine 接收字体空间的 run；核心已把字体空间映射到 OFD 页面，
// 直接提交完整矩阵，避免 CartesianIV 的 DrawText 再次翻转字形。
func (b *canvasBackend) DrawTextLine(run drawing.TextRun) {
	line, ok := run.(*canvas.Text)
	if !ok || line == nil {
		return
	}
	b.ctx.RenderText(line, b.CurrentMatrix())
}

// DrawSharedPaintTextLine记录原run及独立画笔坐标；PDF可直接复用同一渐变资源，
// 光栅和SVG仍回放run原有画笔，避免改变其他输出的取样与整形行为。
func (b *canvasBackend) DrawSharedPaintTextLine(run drawing.TextRun, clip *geom.Path, paint geom.Paint, paintMatrix geom.Matrix) bool {
	line, ok := run.(*canvas.Text)
	if !ok || line == nil || !b.vector {
		return false
	}
	hasEmpty := false
	line.WalkSpans(func(_, _ float64, span canvas.TextSpan) { hasEmpty = hasEmpty || emptyTextOutline(span) })
	if hasEmpty {
		// 空轮廓语义span仍须由DrawClippedTextLine移出裁剪区，避免提取器丢弃文字。
		return false
	}
	recorder, ok := b.ctx.Renderer.(interface {
		RenderTextWithPaint(text *canvas.Text, matrix canvas.Matrix, clip *canvas.Path, paint canvas.Paint, paintMatrix canvas.Matrix) bool
	})
	if !ok {
		return false
	}
	return recorder.RenderTextWithPaint(line, b.CurrentMatrix(), clip, canvasconv.ToCanvasPaint(paint), paintMatrix)
}

// DrawClippedTextLine 记录文字与裁剪，在矢量输出或栅格回放阶段处理，避免核心提前求交字形。
func (b *canvasBackend) DrawClippedTextLine(run drawing.TextRun, clip *geom.Path) bool {
	line, ok := run.(*canvas.Text)
	if !ok || line == nil {
		return false
	}
	renderer, ok := b.ctx.Renderer.(canvas.ClippedTextRenderer)
	if !ok {
		return false
	}
	hasEmpty := false
	line.WalkSpans(func(_, _ float64, span canvas.TextSpan) { hasEmpty = hasEmpty || emptyTextOutline(span) })
	if !hasEmpty {
		renderer.RenderClippedText(line, b.CurrentMatrix(), clip)
		return true
	}
	// 空轮廓只承载语义，不能放进 MuPDF 会剔除零面积字形的裁剪区。
	// 连续可见 span 保留在同一组，延续跨 span 的装饰线合并；空轮廓单独保留语义。
	type fragmentCall struct {
		text     *canvas.Text
		matrix   canvas.Matrix
		semantic bool
	}
	var calls []fragmentCall
	valid := true
	line.WalkLines(func(y float64, spans []canvas.TextSpan) {
		x := 0.0
		if line.WritingMode != canvas.HorizontalTB {
			x, y = -y, 0
		}
		for first := 0; first < len(spans); {
			last := first + 1
			semantic := emptyTextOutline(spans[first])
			if !semantic {
				for last < len(spans) && !emptyTextOutline(spans[last]) {
					last++
				}
			}
			group := spans[first:last]
			first = last
			if semantic {
				if !b.vector {
					continue
				}
				span := group[0]
				face := *span.Face
				face.Fill, face.Deco, face.FauxBold = canvas.Paint{}, nil, 0
				span.Face = &face
				group = []canvas.TextSpan{span}
			}
			fragment, offset, ok := clippedTextFragment(line, group)
			if !ok {
				valid = false
				return
			}
			calls = append(calls, fragmentCall{fragment, canvas.Identity.Translate(x, y).Mul(offset), semantic})
		}
	})
	if !valid {
		return false
	}
	for _, call := range calls {
		matrix := b.CurrentMatrix().Mul(call.matrix)
		if call.semantic {
			b.ctx.RenderText(call.text, matrix)
		} else {
			renderer.RenderClippedText(call.text, matrix, clip.Copy().Transform(call.matrix.Inv()))
		}
	}
	return true
}

func emptyTextOutline(span canvas.TextSpan) bool {
	if !span.IsText() {
		return false
	}
	font := span.Face.Font
	return font.Head.XMin == font.Head.XMax && font.Head.YMin == font.Head.YMax
}

// clippedTextFragment 构造可独立回放的一行，完整复用原 span 的位置、字形与方向。
func clippedTextFragment(line *canvas.Text, spans []canvas.TextSpan) (*canvas.Text, canvas.Matrix, bool) {
	var fragment *canvas.Text
	if len(spans) == 1 {
		fragment = canvas.NewTextLine(spans[0].Face, " ", canvas.Left)
	} else {
		rich := canvas.NewRichText(spans[0].Face)
		for _, span := range spans {
			// 独立字体面让占位字符保持相同的 span 数量，随后替换为原始整形结果。
			face := *span.Face
			rich.WriteFace(&face, "x")
		}
		fragment = rich.ToText(0, 0, canvas.Left, canvas.Top, nil)
	}
	if fragment.Lines() != 1 {
		return nil, canvas.Identity, false
	}
	var content strings.Builder
	length := 0
	for _, span := range spans {
		length += len(span.Text)
	}
	content.Grow(length)
	for _, span := range spans {
		content.WriteString(span.Text)
	}
	fragment.Text = content.String()
	fragment.WritingMode, fragment.TextOrientation = line.WritingMode, line.TextOrientation
	valid := false
	offset := canvas.Identity
	fragment.WalkLines(func(y float64, target []canvas.TextSpan) {
		if len(target) != len(spans) {
			return
		}
		copy(target, spans)
		valid = true
		if line.WritingMode == canvas.HorizontalTB {
			offset = canvas.Identity.Translate(0, -y)
		} else {
			offset = canvas.Identity.Translate(y, 0)
		}
	})
	return fragment, offset, valid
}

func (b *canvasBackend) DrawSemanticTextLine(run drawing.TextRun) {
	if b.vector {
		b.DrawTextLine(run)
	}
}

// RenderScene 实现 svgSceneRenderer：把 SVG 场景直接复用到底层渲染器，
// 保持 PDF/SVG 输出的矢量质量。svg 由 canvas SVG 场景传入，此处断言为
// *canvas.Canvas。
func (b *canvasBackend) RenderScene(svg any, m geom.Matrix) {
	c, ok := svg.(*canvas.Canvas)
	if !ok || c == nil {
		return
	}
	c.RenderViewTo(b.ctx.Renderer, m)
}
