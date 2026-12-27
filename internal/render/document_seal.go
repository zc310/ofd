package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"log/slog"
	"math"
	"sync"

	"github.com/zc310/ofd/internal/cache"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/internal/render/imageasset"
	"github.com/zc310/ofd/internal/render/imageops"
	seallayout "github.com/zc310/ofd/internal/render/layout/seal"
	"github.com/zc310/ofd/pkg/spec"
)

func (p *Document) drawSealsWithBudget(ctx DrawContext, pageID spec.StID, pb spec.StBox, budget *renderBudget) {
	for _, info := range p.GetSeals(pageID) {
		if err := p.sealWithBudget(ctx, info, pb, budget); err != nil {
			slog.Debug("绘制印章失败", "page_id", pageID, "error", err)
			budget.diagnose("seal_failed", err.Error(), 0)
		}
	}
}

func (p *Document) Seal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox) error {
	if err := p.beginOperation(); err != nil {
		return err
	}
	defer p.operations.Done()
	return p.seal(ctx, info, pb)
}

func (p *Document) seal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox) error {
	return p.sealWithBudget(ctx, info, pb, nil)
}

func (p *Document) sealWithBudget(ctx DrawContext, info *parser.SealInfo, pb spec.StBox, parent *renderBudget) error {
	if info == nil || info.SealData == nil || info.StampAnnot == nil {
		parent.diagnose("seal_data_missing", "印章数据或放置描述缺失", 0)
		return nil
	}
	if parent != nil && parent.pageClip != nil {
		// 显示区域为矩形，与骑缝章窗口求交后仍可复用原印章放置逻辑。
		stamp := *info.StampAnnot
		box := stamp.Boundary
		visible := box
		if cropped, ok := seallayout.ClipBox(box, stamp.Clip); ok {
			visible = cropped
		}
		path := geom.Rectangle(visible.Width, visible.Height).Translate(visible.X, visible.Y)
		if !clipContainsRect(parent.pageClip, path.Bounds()) {
			path = path.And(parent.pageClip)
			if path.Empty() {
				return nil
			}
			bounds := path.Bounds()
			stamp.Clip = spec.StBox{X: bounds.X0 - box.X, Y: bounds.Y0 - box.Y, Width: bounds.W(), Height: bounds.H()}
			clippedInfo := *info
			clippedInfo.StampAnnot = &stamp
			info = &clippedInfo
		}
	}
	if imageasset.IsSVG(info.SealData.FileType, "") {
		return p.drawSVGSeal(ctx, info, pb)
	}
	if isSealImage(info.SealData.Data) {
		return p.drawImageSeal(ctx, info, pb)
	}
	if info.SealData.FileType == "ofd" {
		return p.drawOFDSealBudget(ctx, info, pb, parent)
	}
	parent.diagnose("seal_type_unsupported", "不支持的印章格式："+info.SealData.FileType, 0)
	return nil
}

// isSealImage 只检查图片头，判断签章数据是否为可解码的栅格图片。
// SVG 与 OFD 印章由其他分支处理，不在这里重复判断。
func isSealImage(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	_, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil
}

// drawImageSeal 解码并绘制图片格式的印章。
func (p *Document) drawImageSeal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox) error {
	img, err := p.decodeSealImage(info.SealData.Data)
	if err != nil {
		return err
	}
	return p.drawPreparedRasterSeal(ctx, info, pb, img)
}

// decodeSealImage 按内容缓存完整印章，解码与白底透明化只在缓存未命中时执行。
// NUL 前缀将内存印章键与文档资源路径隔离；不同页面的 Clip 不参与缓存键。
func (p *Document) decodeSealImage(data []byte) (image.Image, error) {
	digest := sha256.Sum256(data)
	key := "\x00seal-image:" + string(digest[:])
	return p.cachedImage(key, func() (image.Image, error) {
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return imageops.SealTransparentBackground(img), nil
	})
}

// drawRasterSeal 按 StampAnnot.Boundary 把印章位图绘制到页面上；存在
// StampAnnot.Clip 时只绘制印章落在裁剪窗口内的部分。
func (p *Document) drawRasterSeal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox, img image.Image) error {
	return p.drawPreparedRasterSeal(ctx, info, pb, imageops.SealTransparentBackground(img))
}

// drawPreparedRasterSeal 绘制已完成透明背景处理的印章，只为当前页裁剪和放置。
func (p *Document) drawPreparedRasterSeal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox, img image.Image) error {
	box := info.StampAnnot.Boundary
	if dst, ok := seallayout.ClipBox(box, info.StampAnnot.Clip); ok {
		img = cropSealImage(img, box, dst)
		box = dst
	}
	imgBounds := img.Bounds()
	if imgBounds.Empty() {
		return nil
	}
	ctx.Push()
	defer ctx.Pop()
	ctx.Translate(box.X, box.Y)
	ctx.Scale(box.Width/float64(imgBounds.Dx()), box.Height/float64(imgBounds.Dy()))
	// GB/T 33190—2016 §18.2.3 规定签章外观的位置与裁剪，未规定混合模式。
	// 使用通用正片叠底能力保留底字颜色和源透明度。
	if ink, ok := ctx.(drawing.MultiplyImageDrawer); ok {
		ink.DrawImageMultiply(img, 0, 0, 1)
		return nil
	}
	ctx.DrawImage(img, 0, 0, 1)
	return nil
}

// cropSealImage 按目标框在 Boundary 坐标系中的位置裁剪印章位图。dst 必须是
// boundary 的子区域；印章位图顶部对应 Boundary 顶部，故源图按同一比例取子
// 矩形，裁剪后保持原分辨率。
func cropSealImage(img image.Image, boundary, dst spec.StBox) image.Image {
	region, ok := seallayout.CropRect(img.Bounds(), boundary, dst)
	if !ok {
		return img
	}
	return imageops.CropNRGBA(img, region)
}

// sealDocEntry 是一个已解析并加载好字体的 OFD 印章文档。印章在同一文档的
// 多页/多次渲染中通常保持不变，缓存它可避免每次渲染都重新解包印章并重新
// 解析其内嵌字体（实测占印章页渲染耗时的近一半）。mu 的读锁保护在途绘制的
// 生命周期，各页可并行读取；关闭通过写锁等待所有绘制结束。
type sealDocEntry struct {
	mu     sync.RWMutex
	ofd    *parser.OFD
	doc    *Document
	closed bool

	rasterMu         sync.Mutex
	rasters          *cache.LRU[sealRasterKey, *sealRaster]
	rasterGeneration uint64
}

type sealRasterKey struct {
	resolution geom.Resolution
	box        spec.StBox
	generation uint64
}

type sealRaster struct {
	image image.Image
	usage renderBudget
}

const sealRasterCacheBytes = 8 << 20

func (entry *sealDocEntry) close() {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.closed {
		return
	}
	entry.closed = true
	entry.rasters = nil
	entry.doc.Close()
	_ = entry.ofd.Close()
}

// sealDocument 返回印章对应的缓存文档，不存在时解析并缓存。key 由印章
// 数据与父文档回退字体列表共同决定，确保回退字体变化时不会复用旧文档。
func (p *Document) sealDocument(data []byte) (*sealDocEntry, error) {
	return p.loadSealDocument(data, false)
}

const sealDocCacheCapacity = 16

// pin 为真时在缓存锁内取得条目的读锁，调用方绘制后必须 RUnlock。
// 这保证条目从查找到开始绘制之间不会被 LRU 淘汰并提前关闭。
func (p *Document) loadSealDocument(data []byte, pin bool) (*sealDocEntry, error) {
	fallbacks := p.fallbackFontFamilies()
	key := sealCacheKey(data, fallbacks)

	p.sealMu.Lock()
	if p.sealClosed {
		p.sealMu.Unlock()
		return nil, errors.New("渲染文档已关闭")
	}
	if p.sealDocs != nil {
		if entry, ok := p.sealDocs.Get(key); ok {
			if pin {
				entry.mu.RLock()
			}
			p.sealMu.Unlock()
			return entry, nil
		}
	}
	p.sealMu.Unlock()

	var ofd parser.OFD
	if err := ofd.Open(data); err != nil {
		return nil, err
	}
	if len(ofd.Documents) == 0 || ofd.Documents[0].PageCount() == 0 {
		_ = ofd.Close()
		return nil, nil
	}
	doc := NewDocument(color.Transparent, ofd.Documents[0], 0)
	for _, family := range fallbacks {
		if err := doc.UseFallbackFont(family); err != nil {
			doc.Close()
			_ = ofd.Close()
			return nil, err
		}
	}

	entry := &sealDocEntry{ofd: &ofd, doc: doc}
	p.sealMu.Lock()
	if p.sealClosed {
		p.sealMu.Unlock()
		entry.close()
		return nil, errors.New("渲染文档已关闭")
	}
	if p.sealDocs == nil {
		p.sealDocs = cache.NewLRU[[32]byte, *sealDocEntry](sealDocCacheCapacity, func(_ [32]byte, entry *sealDocEntry) {
			// close 等待正在绘制该印章的读锁，字体和解析资源一并释放。
			entry.close()
		})
	}
	if existing, ok := p.sealDocs.Get(key); ok {
		if pin {
			existing.mu.RLock()
		}
		p.sealMu.Unlock()
		entry.close()
		return existing, nil
	}
	p.sealDocs.Add(key, entry)
	if pin {
		entry.mu.RLock()
	}
	p.sealMu.Unlock()
	return entry, nil
}

// sealCacheKey 计算印章缓存键：印章数据 + 父文档回退字体列表。
func sealCacheKey(data []byte, fallbacks []string) [32]byte {
	h := sha256.New()
	_, _ = h.Write(data)
	for _, family := range fallbacks {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(family))
	}
	var key [32]byte
	h.Sum(key[:0])
	return key
}

func (p *Document) drawOFDSealBudget(ctx DrawContext, info *parser.SealInfo, pb spec.StBox, parent *renderBudget) error {
	entry, err := p.loadSealDocument(info.SealData.Data, true)
	if err != nil || entry == nil {
		if err == nil {
			parent.diagnose("seal_document_empty", "OFD 印章没有可绘制页面", 0)
		}
		return err
	}
	// 共享读锁只阻止提前关闭，不串行化同一印章的各页绘制。
	defer entry.mu.RUnlock()
	if entry.closed {
		return errors.New("印章文档已关闭")
	}

	page, err := entry.ofd.Documents[0].GetPage(0)
	if err != nil {
		return err
	}
	lease, err := page.AcquireLease()
	if err != nil {
		return err
	}
	defer lease.Release()
	content := lease.Content()
	if content == nil || content.Area == nil {
		parent.diagnose("seal_page_invalid", "OFD 印章缺少页面内容或区域", 0)
		return nil
	}
	sealBox := content.Area.PhysicalBox
	if sealBox.Width <= 0 || sealBox.Height <= 0 {
		parent.diagnose("seal_page_invalid", "OFD 印章物理区域为空", 0)
		return nil
	}
	box := info.StampAnnot.Boundary
	if _, ok := seallayout.ClipBox(box, info.StampAnnot.Clip); ok {
		// 矢量印章页没有可用的裁剪接口，带 Clip 时先把印章页栅格化再交给位图
		// 路径，与 SVG 印章共用同一套 Clip 坐标映射。
		img := entry.rasterPage(page, sealBox, box, parent)
		if img == nil {
			return nil
		}
		return p.drawPreparedRasterSeal(ctx, info, pb, img)
	}
	ctx.Push()
	defer ctx.Pop()
	ctx.Translate(box.X, box.Y)
	ctx.Scale(box.Width/sealBox.Width, box.Height/sealBox.Height)
	if ink, ok := ctx.(drawing.MultiplySurfaceDrawer); ok {
		// 与图片印章共用混合策略；PDF 可将其保存为独立印章注释，
		// 避免章内小字参与正文的列宽与换行推断。
		surface, err := NewVectorSurface(sealBox.Width, sealBox.Height, func(child DrawContext) {
			if parent != nil && parent.pdfTextContext != nil && parent.pdfTextContext == ctx && content.Content != nil {
				if loader, ok := entry.doc.fonts.(interface {
					PDFSealFont(content *spec.Content) func(spec.TextObject) FontFamily
				}); ok {
					previous, owner := parent.sealFont, parent.sealOwner
					parent.sealFont, parent.sealOwner = loader.PDFSealFont(content.Content), entry.doc
					defer func() { parent.sealFont, parent.sealOwner = previous, owner }()
				}
			}
			entry.doc.sealPageContent(child, page, parent)
		})
		if err != nil {
			return err
		}
		if seal, ok := ctx.(drawing.SealSurfaceDrawer); ok && seal.DrawSealSurface(surface) {
			return nil
		}
		if ink.DrawSurfaceMultiply(surface) {
			return nil
		}
	}
	entry.doc.sealPageContent(ctx, page, parent)
	return nil
}

// rasterPage 缓存未裁剪的透明印章；Clip 和页面位置不影响完整位图。
// 收集报告或剩余额度不足时直接遍历，不能复用未计量的缓存结果。
func (entry *sealDocEntry) rasterPage(page *parser.Page, sealBox, box spec.StBox, parent *renderBudget) image.Image {
	fonts, versioned := entry.doc.fonts.(interface{ CacheGeneration() uint64 })
	if !versioned || parent != nil && parent.Report != nil {
		return imageops.SealTransparentBackground(rasterSealPageBudget(entry.doc, page, sealBox, box, parent))
	}
	entry.rasterMu.Lock()
	defer entry.rasterMu.Unlock()
	key := sealRasterKey{resolution: sealRasterResolution(box, sealBox.Width, sealBox.Height), box: sealBox, generation: fonts.CacheGeneration()}
	if entry.rasters == nil || entry.rasterGeneration != key.generation {
		entry.rasters = cache.NewWeightedLRU[sealRasterKey, *sealRaster](4, sealRasterCacheBytes, nil)
		entry.rasterGeneration = key.generation
	}
	if raster, ok := entry.rasters.Get(key); ok && (parent == nil || parent.CanReuse(&raster.usage.Budget)) {
		if parent != nil {
			parent.AddUsage(&raster.usage.Budget)
		}
		return raster.image
	}
	if parent != nil && parent.HasUsage() {
		return imageops.SealTransparentBackground(rasterSealPageBudget(entry.doc, page, sealBox, box, parent))
	}
	raster := &sealRaster{}
	raster.usage.reset()
	img := rasterSealPageBudget(entry.doc, page, sealBox, box, &raster.usage)
	if img == nil {
		return nil
	}
	raster.image = imageops.SealTransparentBackground(img)
	if parent != nil {
		parent.AddUsage(&raster.usage.Budget)
	}
	weight := int64(img.Bounds().Dx()) * int64(img.Bounds().Dy()) * 4
	if fonts.CacheGeneration() == key.generation && weight <= sealRasterCacheBytes {
		entry.rasters.AddWeighted(key, raster, weight)
	}
	return raster.image
}

func rasterSealPageBudget(doc *Document, page *parser.Page, sealBox, box spec.StBox, parent *renderBudget) image.Image {
	budget := parent
	if budget == nil {
		budget = &renderBudget{}
		budget.reset()
	}
	resolution := sealRasterResolution(box, sealBox.Width, sealBox.Height)
	if !budget.AllowOffscreenPixels(sealBox.Width, sealBox.Height, resolution.DPMM()*25.4) {
		return nil
	}
	surface := newOffscreenSurface(sealBox.Width, sealBox.Height, resolution)
	if surface == nil {
		budget.diagnose("offscreen_unavailable", "无法创建印章离屏表面", 0)
		return nil
	}
	doc.sealPageContent(surface, page, budget)
	return surface.Raster()
}

// sealPageContent 只切换子文档的页面策略，累计用量仍属于外层页面。
func (p *Document) sealPageContent(ctx DrawContext, page *parser.Page, budget *renderBudget) {
	if budget == nil {
		budget = &renderBudget{}
		budget.reset()
	}
	visibility, cacheable, clip := budget.visibility, budget.templateCacheable, budget.pageClip
	object, resource := budget.ObjectID, budget.ResourceID
	defer func() {
		budget.visibility, budget.templateCacheable, budget.pageClip = visibility, cacheable, clip
		budget.ObjectID, budget.ResourceID = object, resource
	}()
	budget.visibility = PageVisibility{}
	p.pageContent(ctx, page, false, budget)
}

// drawSVGSeal 解析并绘制 SVG 格式的印章。
// 先栅格化为位图再复用位图印章的坐标映射，保证矢量方向与 PNG/JPG 印章一致；
// 栅格化分辨率按印章盒尺寸取 96dpi 以上，保持边缘清晰。
func (p *Document) drawSVGSeal(ctx DrawContext, info *parser.SealInfo, pb spec.StBox) error {
	img, err := p.decodeSVGSealImage(info.SealData.Data, info.StampAnnot.Boundary)
	if err != nil {
		return err
	}
	if img == nil || img.Bounds().Empty() {
		return nil
	}
	return p.drawPreparedRasterSeal(ctx, info, pb, img)
}

// decodeSVGSealImage 复用完整印章位图，Clip 和页面位置只在绘制时施加。
// 实际分辨率参与图片键，场景解析结果另受 SVG 缓存预算限制。
func (p *Document) decodeSVGSealImage(data []byte, box spec.StBox) (image.Image, error) {
	digest := sha256.Sum256(data)
	sceneKey := "\x00seal-svg:" + string(digest[:])
	scene, err := p.cachedSVGScene(sceneKey, func() ([]byte, error) { return data, nil })
	if err != nil {
		return nil, err
	}
	if scene == nil || scene.Width() <= 0 || scene.Height() <= 0 {
		return nil, nil
	}
	resolution := sealRasterResolution(box, scene.Width(), scene.Height())
	var bits [8]byte
	binary.LittleEndian.PutUint64(bits[:], math.Float64bits(float64(resolution)))
	key := "\x00seal-svg-raster:" + string(digest[:]) + string(bits[:])
	return p.cachedImage(key, func() (image.Image, error) {
		img := scene.Rasterize(resolution)
		if img == nil || img.Bounds().Empty() {
			return img, nil
		}
		return imageops.SealTransparentBackground(img), nil
	})
}

// sealRasterResolution 选择栅格化分辨率：按印章盒的毫米尺寸换算为像素，
// 使 SVG 的短边至少达到 canvasDPI 像素，避免放大后模糊。
func sealRasterResolution(box spec.StBox, svgW, svgH float64) geom.Resolution {
	const canvasDPI = 192.0
	shortSide := math.Min(box.Width, box.Height)
	reference := math.Min(svgW, svgH)
	if shortSide <= 0 || reference <= 0 {
		return geom.DPI(canvasDPI)
	}
	// 1 画布单位对应 shortSide/reference 毫米，使短边渲染出 canvasDPI 像素。
	perMM := canvasDPI / shortSide
	return geom.Resolution(perMM)
}
