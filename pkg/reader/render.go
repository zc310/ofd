package reader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"math"
	"strings"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"

	// RenderPage 依赖 canvas 后端注册的矢量表面与栅格后端。
	_ "github.com/zc310/ofd/internal/render/backends/canvas"
)

// RenderFormat 是页面输出格式。
type RenderFormat string

// RenderOptions 控制页面输出。DPI 控制 PNG、JPG 以及 PDF 中复杂效果的内部栅格化分辨率；
// PNGCompressionLevel 为 1 到 9 时指定 PNG 压缩级别，0 使用默认级别 7。
// PDF 页面主体保留文字和矢量内容，SVG 复杂渐变等仍可能包含栅格回退。
type RenderOptions struct {
	// Purpose 为空时为页面预览；保存图片时设为 PermissionExport，打印时设为 PermissionPrint。
	Purpose             PermissionAction
	DPI                 float64
	Background          color.Color
	Format              RenderFormat
	PNGCompressionLevel int
	// PDFEmbedExternalFonts 使 PDF 输出嵌入系统或注册的回退字体。
	// 默认关闭，阅读器根据 OFD 的字体名查找字体或选择替代字体。
	PDFEmbedExternalFonts bool
}

// RenderReport 是单次绘制的用量与诊断快照，最多保存128种问题。
type RenderReport = render.Report

var (
	errEmptyReader              = errors.New("文档引擎为空")
	errEmptyRenderContext       = errors.New("渲染上下文为空")
	errEmptyPageOutput          = errors.New("页面输出为空")
	errEmptyPageConsumer        = errors.New("页面消费回调为空")
	errReaderClosed             = errors.New("文档引擎已经关闭")
	errRenderPageIndex          = errors.New("页面索引超出范围")
	errRenderDPI                = errors.New("DPI 必须在 1 到 600 之间")
	errUnsupportedRenderFormat  = errors.New("不支持的页面输出格式")
	errInvalidPNGCompression    = errors.New("PNG 压缩级别必须在 1 到 9 之间")
	errEmptyPageContent         = errors.New("页面内容为空")
	errInvalidPageDimensions    = errors.New("尺寸无效")
	errRenderDimensionsTooLarge = errors.New("渲染尺寸过大")
)

// RenderPageWithReport 与 RenderPage 使用相同权限和取消规则，另返回绘制诊断。
func (r *Reader) RenderPageWithReport(ctx context.Context, output io.Writer, index int, options RenderOptions) (RenderReport, error) {
	var report RenderReport
	if r == nil {
		return report, errEmptyReader
	}
	if ctx == nil {
		return report, errEmptyRenderContext
	}
	if output == nil {
		return report, errEmptyPageOutput
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return report, errReaderClosed
	}
	if err := r.checkRenderPermissionLocked([]int{index}, options.Purpose); err != nil {
		return report, err
	}
	err := r.renderPage(ctx, output, index, options, &report)
	return report, err
}

type pageRef struct {
	document  *render.Document
	page      *parser.Page
	fontScope int
}

type renderDocumentKey struct {
	base  *render.Document
	dpi   float64
	red   uint32
	green uint32
	blue  uint32
	alpha uint32
}

// PageCount 返回文档的总页数，页码从 0 开始。
func (r *Reader) PageCount() int {
	if r == nil {
		return 0
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return 0
	}
	return len(r.pages)
}

// Pages 返回所有页面的尺寸快照，尺寸单位为毫米。
// 依次读取页面、模板和文档的 Area/PhysicalBox，不加载页面内容或资源。
func (r *Reader) Pages() ([]PageInfo, error) {
	if r == nil {
		return nil, errors.New("文档引擎为空")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return nil, errors.New("文档引擎已经关闭")
	}
	if err := r.checkAccessLocked(); err != nil {
		return nil, err
	}

	pages := make([]PageInfo, len(r.pages))
	for index, ref := range r.pages {
		if ref.document == nil || ref.document.Document == nil || ref.page == nil {
			return nil, fmt.Errorf("第 %d 页所属文档为空", index)
		}
		box := ref.document.CommonData.PageArea.PhysicalBox
		pageBox, err := ref.page.EffectivePhysicalBoxMetadata()
		if err == nil && finitePositive(pageBox.Width) && finitePositive(pageBox.Height) {
			box = pageBox
		}
		if !finitePositive(box.Width) || !finitePositive(box.Height) {
			box.Width = defaultPageWidth
			box.Height = defaultPageHeight
		}
		pages[index] = PageInfo{Index: index, Width: box.Width, Height: box.Height}
	}
	return pages, nil
}

// Page 返回指定页面的真实尺寸信息。
// 与 Pages 不同，查询单页信息会按需加载该页完整内容。
func (r *Reader) Page(index int) (PageInfo, error) {
	if r == nil {
		return PageInfo{}, errors.New("文档引擎为空")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return PageInfo{}, errors.New("文档引擎已经关闭")
	}
	if index < 0 || index >= len(r.pages) {
		return PageInfo{}, fmt.Errorf("页面索引超出范围: %d", index)
	}
	return r.pageInfoLocked(index)
}

func (r *Reader) pageInfoLocked(index int) (PageInfo, error) {
	if err := r.checkPermissionLocked(PermissionAccess, []int{index}); err != nil {
		return PageInfo{}, err
	}
	ref := r.pages[index]
	if ref.page == nil {
		return PageInfo{}, fmt.Errorf("第 %d 页为空", index)
	}
	box, err := ref.page.PhysicalBox()
	if err != nil {
		return PageInfo{}, fmt.Errorf("读取第 %d 页失败: %w", index, err)
	}
	if !finitePositive(box.Width) || !finitePositive(box.Height) {
		return PageInfo{}, fmt.Errorf("第 %d 页尺寸无效", index)
	}
	return PageInfo{Index: index, Width: box.Width, Height: box.Height}, nil
}

// RenderPage 将指定页面渲染为 PNG、JPG 或 SVG 并写入 output。
// 在页面加载、绘制、栅格化及编码的阶段边界响应取消。
// 单次底层绘制或编码不会被强行中断；取消时返回 ctx.Err()。发生错误时 output
// 可能已包含部分数据，调用方应丢弃。
func (r *Reader) RenderPage(ctx context.Context, output io.Writer, index int, options RenderOptions) error {
	if r == nil {
		return errEmptyReader
	}
	if output == nil {
		return errEmptyPageOutput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return errReaderClosed
	}
	if err := r.checkRenderPermissionLocked([]int{index}, options.Purpose); err != nil {
		return err
	}
	return r.renderPage(ctx, output, index, options)
}

// RenderPageConsumer 同步消费一个已编码页面。position 是请求中的结果位置，pageIndex 是文档页索引。
// 回调接收本次渲染的 context；data 只在回调期间有效，需要保留时必须复制。
type RenderPageConsumer func(ctx context.Context, position, pageIndex int, data []byte) error

// RenderPages 按传入顺序渲染页面，并在每页完成后同步调用 consume；页数没有固定上限。
// 页面数据在回调返回后复用；回调在 Reader 读锁内运行，不得重入调用此 Reader。
// 所有页面共享同一份文档状态；取消或失败时，先前回调已消费的数据不会回滚。
func (r *Reader) RenderPages(ctx context.Context, indices []int, options RenderOptions, consume RenderPageConsumer) error {
	if r == nil {
		return errEmptyReader
	}
	if consume == nil {
		return errEmptyPageConsumer
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed {
		return errReaderClosed
	}
	for _, index := range indices {
		if index < 0 || index >= len(r.pages) {
			return fmt.Errorf("%w: %d", errRenderPageIndex, index)
		}
	}
	if err := r.checkRenderPermissionLocked(indices, options.Purpose); err != nil {
		return err
	}
	if len(indices) == 0 {
		return nil
	}
	var output bytes.Buffer
	output.Grow(64 << 10)
	for position, index := range indices {
		output.Reset()
		if err := r.renderPage(ctx, &output, index, options); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := consume(ctx, position, index, output.Bytes()); err != nil {
			return fmt.Errorf("消费第 %d 页渲染结果失败: %w", position+1, err)
		}
		if err := renderCheckpoint(ctx); err != nil {
			return err
		}
	}
	return nil
}

// renderPage 将页面写为 PNG、JPG 或 SVG；调用方必须持有 Reader 读锁。
func (r *Reader) renderPage(ctx context.Context, output io.Writer, index int, options RenderOptions, reports ...*RenderReport) error {
	if err := renderCheckpoint(ctx); err != nil {
		return err
	}
	if index < 0 || index >= len(r.pages) {
		return fmt.Errorf("%w: %d", errRenderPageIndex, index)
	}
	if err := r.checkRenderPermissionLocked([]int{index}, options.Purpose); err != nil {
		return err
	}
	if options.DPI == 0 {
		options.DPI = defaultDPI
	}
	if options.DPI < 1 || options.DPI > maxDPI || math.IsNaN(options.DPI) || math.IsInf(options.DPI, 0) {
		return errRenderDPI
	}
	format := RenderFormat(strings.ToLower(strings.TrimSpace(string(options.Format))))
	if format == "" {
		format = RenderPNG
	}
	if format != RenderPNG && format != RenderSVG && format != RenderJPG {
		return fmt.Errorf("%w: %q", errUnsupportedRenderFormat, format)
	}
	pngCompressionLevel := options.PNGCompressionLevel
	if pngCompressionLevel == 0 {
		pngCompressionLevel = 7
	}
	if format == RenderPNG && (pngCompressionLevel < 1 || pngCompressionLevel > 9) {
		return errInvalidPNGCompression
	}

	ref := r.pages[index]
	lease, err := ref.page.AcquireLease()
	if err != nil {
		return err
	}
	defer lease.Release()
	if err := renderCheckpoint(ctx); err != nil {
		return err
	}
	content := lease.Content()
	if content == nil {
		return errEmptyPageContent
	}
	box := content.Area.PhysicalBox
	if !finitePositive(box.Width) || !finitePositive(box.Height) {
		return fmt.Errorf("第 %d 页%w", index, errInvalidPageDimensions)
	}
	if !validRasterDimensions(box.Width, box.Height, options.DPI) {
		return fmt.Errorf("第 %d 页%w", index, errRenderDimensionsTooLarge)
	}

	background := options.Background
	if background == nil {
		background = color.Transparent
	}
	// NewDocument 保证页面背景和渲染内容使用同一个文档级渲染上下文。
	document, err := r.pageDocument(ref, background, geom.DPI(options.DPI))
	if err != nil {
		return err
	}
	defer r.releasePageDocument(document)
	var page render.VectorSurface
	if len(reports) > 0 && reports[0] != nil {
		page, *reports[0], err = document.PageWithReport(ref.page, r.hiddenLayers[index])
	} else {
		page, err = document.PageWithVisibility(ref.page, r.hiddenLayers[index])
	}
	if err != nil {
		return fmt.Errorf("渲染第 %d 页失败: %w", index, err)
	}
	if err := renderCheckpoint(ctx); err != nil {
		return err
	}
	writer := &renderWriter{ctx: ctx, out: output}
	if format == RenderSVG {
		if err := page.Write(writer, "svg"); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("编码第 %d 页 SVG 失败: %w", index, err)
		}
		if err := renderCheckpoint(ctx); err != nil {
			return err
		}
		return writer.err
	}
	buffer := r.rasterBuffers.get()
	// 对外只返回编码字节；成功、编码失败或取消时都归还页面缓冲。
	defer r.rasterBuffers.put(buffer)
	var rendered image.Image = page.Rasterize(geom.DPI(options.DPI), buffer)
	if err := renderCheckpoint(ctx); err != nil {
		return err
	}
	if format == RenderJPG {
		rendered = opaqueImage(rendered, color.White)
		if err := jpeg.Encode(writer, rendered, &jpeg.Options{Quality: 90}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("编码第 %d 页 JPG 失败: %w", index, err)
		}
		if err := renderCheckpoint(ctx); err != nil {
			return err
		}
		return writer.err
	}
	if err := media.EncodePNGLevel(writer, rendered, pngCompressionLevel); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("编码第 %d 页 PNG 失败: %w", index, err)
	}
	if err := renderCheckpoint(ctx); err != nil {
		return err
	}
	return writer.err
}

// validRasterDimensions 按 canvas 栅格后端的取整规则验证像素宽高。
// 不能只检查宽高乘积：极大宽度与极小高度的乘积可能正常，但单边转为 int 时会溢出。
func validRasterDimensions(width, height, dpi float64) bool {
	scale := dpi / 25.4
	pixelWidth, pixelHeight := width*scale, height*scale
	if !finitePositive(pixelWidth) || !finitePositive(pixelHeight) ||
		pixelWidth > maxRenderPixels || pixelHeight > maxRenderPixels {
		return false
	}
	// canvas 使用 int(value+0.5)，低于半个像素会得到空图。
	roundedWidth := int(pixelWidth + 0.5)
	roundedHeight := int(pixelHeight + 0.5)
	if roundedWidth < 1 || roundedHeight < 1 {
		return false
	}
	return roundedWidth <= maxRenderPixels/roundedHeight
}

// opaqueImage 把可能带透明通道的页面渲染结果合到不透明背景上。
//
// 背景要垫在内容之下，因此 RGBA 快路径必须按 premultiplied 的
// 「C + B*(1-A)」逐像素原地混合；早先这里误用 draw.Src，把整页像素替换成
// 背景色又不绘制源图，页面内容被整体抹掉，JPG 输出是一张全白空页。
// image.RGBA 按定义是 alpha 预乘的，所以该式成立；非 RGBA 输入走通用分支，
// 由 draw.Over 正确合成。
func opaqueImage(source image.Image, background color.Color) image.Image {
	if rgba, ok := source.(*image.RGBA); ok {
		red, green, blue, _ := background.RGBA()
		// 背景是不透明的，预乘值与直通值一致，取高 8 位即为 8 位分量。
		backR, backG, backB := uint8(red>>8), uint8(green>>8), uint8(blue>>8)
		pix := rgba.Pix
		for i := 0; i+3 < len(pix); i += 4 {
			alpha := pix[i+3]
			if alpha == 0xff {
				continue
			}
			if alpha == 0 {
				pix[i], pix[i+1], pix[i+2] = backR, backG, backB
				pix[i+3] = 0xff
				continue
			}
			inv := 255 - int(alpha)
			pix[i] = addClamped(int(pix[i]), int(backR)*inv/255)
			pix[i+1] = addClamped(int(pix[i+1]), int(backG)*inv/255)
			pix[i+2] = addClamped(int(pix[i+2]), int(backB)*inv/255)
			pix[i+3] = 0xff
		}
		return rgba
	}
	bounds := source.Bounds()
	result := image.NewRGBA(bounds)
	draw.Draw(result, bounds, &image.Uniform{C: background}, image.Point{}, draw.Src)
	draw.Draw(result, bounds, source, bounds.Min, draw.Over)
	return result
}

// addClamped 返回 a+b，溢出 255 时收敛到 255。
func addClamped(a, b int) uint8 {
	sum := a + b
	if sum > 255 {
		return 255
	}
	return uint8(sum)
}

// pageDocument 获取并持有页面对应的渲染视图；调用方必须持有 Reader 读锁，
// 并在绘制和输出完成后调用 releasePageDocument。
func (r *Reader) pageDocument(ref pageRef, background color.Color, dpi geom.Resolution) (*render.Document, error) {
	document := ref.document
	if document == nil || document.Document == nil {
		return nil, errors.New("页面渲染上下文为空")
	}
	red, green, blue, alpha := background.RGBA()
	key := renderDocumentKey{base: document, dpi: dpi.DPI(), red: red, green: green, blue: blue, alpha: alpha}
	r.renderDocsMu.Lock()
	defer r.renderDocsMu.Unlock()
	if r.renderDocUsers == nil {
		r.renderDocUsers = make(map[*render.Document]int)
	}
	if r.renderDocs != nil {
		if cached, ok := r.renderDocs.Get(key); ok && cached != nil {
			r.renderDocUsers[cached]++
			return cached, nil
		}
	}
	var err error
	document, err = ref.document.NewView(background, dpi)
	if err != nil {
		return nil, err
	}
	if r.renderDocs == nil {
		// 所有 Get/Add/Trim 均持 renderDocsMu，检查使用计数与获取视图不会交错。
		// 并发使用的视图暂时允许超容量，最后一次使用完成后重新执行淘汰。
		r.renderDocs = cache.NewWeightedLRU[renderDocumentKey, *render.Document](maxRenderDocs, 0,
			func(_ renderDocumentKey, evicted *render.Document) { evicted.Close() },
			func(_ renderDocumentKey, candidate *render.Document) bool { return r.renderDocUsers[candidate] == 0 },
		)
	}
	r.renderDocUsers[document]++
	r.renderDocs.Add(key, document)
	return document, nil
}

// releasePageDocument 结束一次视图使用；调用方仍须持有 Reader 读锁。
func (r *Reader) releasePageDocument(document *render.Document) {
	if r == nil || document == nil {
		return
	}
	r.renderDocsMu.Lock()
	defer r.renderDocsMu.Unlock()
	users := r.renderDocUsers[document]
	if users <= 0 {
		delete(r.renderDocUsers, document)
		return
	}
	if users == 1 {
		delete(r.renderDocUsers, document)
	} else {
		r.renderDocUsers[document] = users - 1
	}
	if r.renderDocs != nil {
		r.renderDocs.Trim()
	}
}

// clearRenderViewsLocked 释放各 DPI/背景视图，保留基础文档和共享字体。
// 调用方持有 Reader 写锁，此时没有正在使用这些视图的渲染任务。
func (r *Reader) clearRenderViewsLocked() {
	r.renderDocsMu.Lock()
	cached := r.renderDocs
	r.renderDocs = nil
	r.renderDocsMu.Unlock()
	if cached != nil {
		for _, document := range cached.Values() {
			document.Close()
		}
	}
}

// Close 释放文档资源。Close 可以安全地重复调用。
func (r *Reader) Close() error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	r.rasterBuffers.clear()
	r.closeRenderDocumentsLocked()
	r.text = nil
	r.search = nil
	r.metadata = nil
	r.hiddenLayers = nil
	r.fallbackFamily = ""
	r.fallbackFamilies = nil
	ofd := r.ofd
	r.ofd = nil
	if ofd == nil {
		return nil
	}
	return ofd.Close()
}

// closeRenderDocumentsLocked 释放当前视图的渲染资源；调用方持有 Reader 写锁。
func (r *Reader) closeRenderDocumentsLocked() {
	// 基础文档与 DPI/背景视图共同持有共享字体，全部关闭后释放最后一个引用。
	pageDocs := make([]*render.Document, 0, len(r.pages))
	seen := make(map[*render.Document]bool, len(r.pages))
	for _, ref := range r.pages {
		if ref.document != nil && !seen[ref.document] {
			seen[ref.document] = true
			pageDocs = append(pageDocs, ref.document)
		}
	}
	r.pages = nil
	r.resetPageNavigationLocked()
	r.renderDocsMu.Lock()
	cached := r.renderDocs
	r.renderDocs = nil
	r.renderDocsMu.Unlock()
	// 先关闭视图，再关闭各文档体的基础上下文。
	if cached != nil {
		for _, doc := range cached.Values() {
			if !seen[doc] {
				doc.Close()
			}
		}
	}
	for _, doc := range pageDocs {
		doc.Close()
	}
}
