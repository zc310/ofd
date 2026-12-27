package canvasfont

import (
	"log/slog"
	"strings"
	"unsafe"
	"weak"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/font"

	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/internal/render/backends/canvasconv"
	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/spec"
)

const (
	fontPathCacheBytes  = 16 << 20
	textLineCacheBytes  = 8 << 20
	textWidthCacheBytes = 1 << 20
)

// 本文件实现 canvas 字体面适配 canvasFontFace（ToPath/DirectPath/TextWidth/
// GlyphIndex/Fill/ShapedRun 等），以及 Fonts.FaceObject、buildTextFace、
// textFontStyle、directTextPath 与中性/ canvas 字体样式转换。

// probeFamilyFace 用于覆盖探测和缓存清理，不接受无法构造字体面的族。
// canvas 没有公开的字体数量查询，空族的 Face 会 panic；仅在这里保护该调用，
// 不吞掉后续字形计算或缓存操作中的错误。正常渲染仍要求已验证的字体族。
func probeFamilyFace(family *canvas.FontFamily, size float64, style drawing.FontStyle) (face *canvas.FontFace) {
	if family == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			face = nil
		}
	}()
	return normalizeItalicFace(family.Face(size, canvas.Black, canvasStyle(style), canvas.FontNormal))
}

// normalizeItalicFace 保留已选字体的原生倾斜，仅为正体合成请求的斜体样式。
// GB/T 33190—2016 11.1 表 44 的 Font.Italic 用于匹配替代字型，11.2 表 45
// 的 TextObject.Italic 缺省为 false；缺省不应反向剪切内嵌字体的原始轮廓。
// OpenType post.italicAngle 非零的字体已经倾斜，也不应再次叠加合成斜体。
// 只修改新建的字体面，不改变共享字体或原始字形。
func normalizeItalicFace(face *canvas.FontFace) *canvas.FontFace {
	if face == nil {
		return face
	}
	if !face.Style.Italic() || (face.Font != nil && face.Font.Post != nil && face.Font.Post.ItalicAngle != 0) {
		face.FauxItalic = 0
	}
	return face
}

// forgetShapingCache 清除已被新字形映射替换的字体的轮廓、整形、宽度与覆盖缓存。
// 只删除缓存项，不改写旧字体或返回过的路径，正在绘制的页面仍可安全使用它们。
func (p *Fonts) forgetShapingCache(family *canvas.FontFamily, style drawing.FontStyle) {
	face := probeFamilyFace(family, 1, style)
	if face == nil || face.Font == nil {
		return
	}
	f := face.Font
	p.retiredFonts.Store(weak.Make(f), struct{}{})
	if p.retirements.Add(1)%64 == 0 {
		p.retiredFonts.Range(func(key, _ any) bool {
			if key.(weak.Pointer[canvas.Font]).Value() == nil {
				p.retiredFonts.Delete(key)
			}
			return true
		})
	}
	p.pathCacheMu.Lock()
	p.pathCache.RemoveIf(func(key fontPathKey) bool { return key.font == f })
	p.pathCacheMu.Unlock()
	p.textLineMu.Lock()
	p.textLineCache.RemoveIf(func(key textLineKey) bool { return key.font == f })
	p.textLineMu.Unlock()
	p.textWidthMu.Lock()
	p.textWidthCache.RemoveIf(func(key textWidthKey) bool { return key.font == f })
	p.textWidthMu.Unlock()
	p.coverageMu.Lock()
	p.coverageCache.RemoveIf(func(key textCoverageKey) bool { return key.font == weak.Make(f) })
	p.coverageMu.Unlock()
}

func (p *Fonts) fontRetired(loadedFont *canvas.Font) bool {
	_, retired := p.retiredFonts.Load(weak.Make(loadedFont))
	return retired
}

// shapedTextPath 缓存按字体、字号、样式与文本计算的轮廓；返回路径只读，
// 跨对象复用时不能原地变换。缓存有界，关闭后不再保存计算结果。
func (p *Fonts) shapedTextPath(face *canvas.FontFace, value string) *canvas.Path {
	if face == nil || face.Font == nil || value == "" || p.isClosed() {
		return nil
	}
	key := fontPathKey{
		font: face.Font, size: face.Size, style: drawing.FontStyle(face.Style), variant: face.Variant,
		direction: face.Direction, script: face.Script, language: face.Language, value: value,
		fauxBold: face.FauxBold, fauxItalic: face.FauxItalic,
		xOffset: face.XOffset, yOffset: face.YOffset, mmPerEm: face.MmPerEm,
	}
	p.pathCacheMu.Lock()
	if path, ok := p.pathCache.Get(key); ok {
		p.pathCacheMu.Unlock()
		return path
	}
	p.pathCacheMu.Unlock()
	path, _ := face.ToPath(value)
	if path == nil || path.Empty() {
		return nil
	}
	p.pathCacheMu.Lock()
	if p.isClosed() || p.fontRetired(face.Font) {
		p.pathCacheMu.Unlock()
		return path
	}
	if existing, ok := p.pathCache.Get(key); ok {
		p.pathCacheMu.Unlock()
		return existing
	}
	key.value = strings.Clone(key.value)
	weight := int64(len(key.value)) + int64(cap(path.Data()))*8 + int64(unsafe.Sizeof(key)) + 64
	p.pathCache.AddWeighted(key, path, 2048, fontPathCacheBytes, weight)
	p.pathCacheMu.Unlock()
	return path
}

// shapedTextLine 返回 (face, value) 经 canvas 原生整形的文字行，带缓存。
// canvas 后端的 DrawText 每次 NewTextLine 都会重新整形/分项，是明显热点；
// 相同字体数据 + 字号 + 样式 + 纯色画笔 + 文本的整形成果完全一致，直接复用。
// 渐变/图案画笔的文字不缓存，避免不同文本对象互相污染。返回的 canvas.Text
// 只被读取渲染，跨对象复用安全；超限时淘汰最久未用的条目。
func (p *Fonts) shapedTextLine(face *canvas.FontFace, value string) *canvas.Text {
	if face == nil || face.Font == nil || value == "" {
		return nil
	}
	if !face.Fill.IsColor() || len(face.Deco) != 0 {
		return canvas.NewTextLine(face, value, canvas.Left)
	}
	key := textLineKey{
		font:               face.Font,
		pdfReferenceName:   face.PDFReferenceName,
		pdfReferenceFamily: face.PDFReferenceFamily,
		size:               face.Size,
		style:              drawing.FontStyle(face.Style),
		variant:            face.Variant,
		direction:          face.Direction,
		script:             face.Script,
		language:           face.Language,
		fill:               face.Fill.Color,
		hinting:            face.Hinting,
		value:              value,
		fauxBold:           face.FauxBold, fauxItalic: face.FauxItalic,
		xOffset: face.XOffset, yOffset: face.YOffset, mmPerEm: face.MmPerEm,
	}
	p.textLineMu.Lock()
	if line, ok := p.textLineCache.Get(key); ok {
		p.textLineMu.Unlock()
		return line
	}
	p.textLineMu.Unlock()
	// run 可能是整段 TextCode 的子串，先脱离原始 backing 再交给 Text/span。
	value = strings.Clone(value)
	key.value = value
	line := canvas.NewTextLine(face, value, canvas.Left)
	p.textLineMu.Lock()
	if p.isClosed() || p.fontRetired(face.Font) {
		p.textLineMu.Unlock()
		return line
	}
	if existing, ok := p.textLineCache.Get(key); ok {
		p.textLineMu.Unlock()
		return existing
	}
	p.textLineCache.AddWeighted(key, line, 2048, textLineCacheBytes, shapedTextLineWeight(key, line))
	p.textLineMu.Unlock()
	return line
}

// shapedTextLineWeight 计入文本键、span 和字形数组；字体数据由引擎另行持有。
func shapedTextLineWeight(key textLineKey, line *canvas.Text) int64 {
	weight := int64(unsafe.Sizeof(key)) + int64(unsafe.Sizeof(*line)) + int64(len(key.value)+len(key.pdfReferenceName)+len(key.pdfReferenceFamily)+len(line.Text)) + 128
	line.WalkLines(func(_ float64, spans []canvas.TextSpan) {
		weight += 32 + int64(cap(spans))*int64(unsafe.Sizeof(canvas.TextSpan{}))
		for _, span := range spans {
			weight += int64(len(span.Text)) + int64(cap(span.Glyphs))*int64(unsafe.Sizeof(span.Glyphs[0]))
			weight += int64(cap(span.Objects)) * int64(unsafe.Sizeof(canvas.TextSpanObject{}))
			weight += int64(unsafe.Sizeof(canvas.FontFace{}))
		}
	})
	return weight
}

type canvasFontFace struct {
	fonts *Fonts
	face  *canvas.FontFace
	// 仅限名称与 Unicode→GID 锚点均匹配的外部原字体；不修改共享字体 cmap。
	nativeGlyphs map[rune]uint16
}

func (f canvasFontFace) ToPath(value string) *geom.Path {
	if fontrepair.ContainsGlyphRune(value) && len(f.nativeGlyphs) > 0 {
		return f.DirectPath(value)
	}
	if f.fonts != nil {
		if path := f.fonts.shapedTextPath(f.face, value); path != nil {
			return path
		}
		return nil
	}
	path, _ := f.face.ToPath(value)
	if path == nil || path.Empty() {
		return nil
	}
	return path
}

func (f canvasFontFace) DirectPath(value string) *geom.Path {
	if fontrepair.ContainsGlyphRune(value) && len(f.nativeGlyphs) > 0 {
		if path := f.nativeGlyphPath(value); path != nil {
			return path
		}
	}
	path := f.fonts.directTextPath(f.face, value)
	if path == nil {
		return nil
	}
	return path
}

// maxTextWidthCacheEntries 限制文字宽度缓存条目数，超限时淘汰最久未用的条目。
const maxTextWidthCacheEntries = 4096

// cachedTextWidth 返回文本的排版宽度，带缓存。
//
// canvas 的 TextWidth 每次调用都会重新做一次 harfbuzz 整形，而 OFD 排版需要
// 逐字测量步进宽度：y.ofd 的 588 个文字图元每次排版都要为每个字形整形一次，
// 重复整形一度占渲染 CPU 的四分之一。相同字体数据 + 字号 + 样式 + 书写方向
// + 文本的宽度完全一致，直接复用。缓存有界，保留最近访问的条目。
func (p *Fonts) cachedTextWidth(face *canvas.FontFace, value string) float64 {
	if face == nil {
		return 0
	}
	if face.Font == nil || value == "" {
		return face.TextWidth(value)
	}
	key := textWidthKey{
		font:      face.Font,
		size:      face.Size,
		style:     drawing.FontStyle(face.Style),
		variant:   face.Variant,
		direction: face.Direction,
		script:    face.Script,
		language:  face.Language,
		value:     value,
		mmPerEm:   face.MmPerEm,
	}
	p.textWidthMu.Lock()
	if width, ok := p.textWidthCache.Get(key); ok {
		p.textWidthMu.Unlock()
		return width
	}
	p.textWidthMu.Unlock()
	width := face.TextWidth(value)
	p.textWidthMu.Lock()
	if p.isClosed() || p.fontRetired(face.Font) {
		p.textWidthMu.Unlock()
		return width
	}
	if existing, ok := p.textWidthCache.Get(key); ok {
		p.textWidthMu.Unlock()
		return existing
	}
	key.value = strings.Clone(key.value)
	p.textWidthCache.AddWeighted(key, width, maxTextWidthCacheEntries, textWidthCacheBytes,
		int64(len(key.value))+int64(unsafe.Sizeof(key))+64)
	p.textWidthMu.Unlock()
	return width
}

func (f canvasFontFace) MappedWidth(value string, id uint16) (float64, bool) {
	return f.face.MappedWidth(value, id)
}

func (f canvasFontFace) TextWidth(value string) float64 {
	if fontrepair.ContainsGlyphRune(value) && len(f.nativeGlyphs) > 0 {
		advance := 0.0
		for _, r := range value {
			gid := f.GlyphIndex(r)
			if gid == 0 {
				return 0
			}
			advance += float64(f.face.Font.GlyphAdvance(gid)) * f.face.MmPerEm
		}
		return advance
	}
	if f.fonts != nil {
		return f.fonts.cachedTextWidth(f.face, value)
	}
	return f.face.TextWidth(value)
}

func (f canvasFontFace) GlyphIndex(r rune) uint16 {
	if f.face == nil || f.face.Font == nil {
		return 0
	}
	if gid := f.nativeGlyphs[r]; gid != 0 {
		return gid
	}
	return f.face.Font.GlyphIndex(r)
}

func (f canvasFontFace) IsCFF() bool {
	return f.face != nil && f.face.Font != nil && f.face.Font.SFNT != nil && f.face.Font.SFNT.IsCFF
}

func (f canvasFontFace) Fill() geom.Paint { return canvasconv.FromCanvasPaint(f.face.Fill) }

func (f canvasFontFace) Size() float64 { return f.face.Size }

// VerticalMetrics 返回字体面的上伸与下延（毫米），用于文字层与搜索高亮的
// 统一排版行框；这两个字体级度量不等于单个字形的实际轮廓边界。
func (f canvasFontFace) VerticalMetrics() (float64, float64) {
	if f.face == nil {
		return 0, 0
	}
	metrics := f.face.Metrics()
	return metrics.Ascent, metrics.Descent
}

func (f canvasFontFace) ShapedRun(value string) drawing.TextRun {
	if f.fonts == nil {
		return nil
	}
	if line := f.fonts.shapedTextLine(f.face, value); line != nil {
		return line
	}
	return nil
}

func (f canvasFontFace) InvisibleShapedRun(value string) drawing.TextRun {
	if f.face == nil || value == "" {
		return nil
	}
	face := *f.face
	face.Fill = canvas.Paint{}
	return canvas.NewTextLine(&face, value, canvas.Left)
}

// selectedFontFamily 固定跨样式回退的实际样式，保证渐变 run 重建画笔或注册表
// 变化时仍使用先前选中的字体面；其渲染锁始终属于底层同一字体族。
type selectedFontFamily struct {
	family *canvas.FontFamily
	style  drawing.FontStyle
}

func (f selectedFontFamily) Name() string { return f.family.Name() }

func canvasFamily(handle drawing.FontFamily) *canvas.FontFamily {
	switch family := handle.(type) {
	case *canvas.FontFamily:
		return family
	case selectedFontFamily:
		return family.family
	default:
		return nil
	}
}

// FaceObject 为字体族与文字对象创建中性字体面。fill 为文字填充色/渐变。
//
// 原字体缺字时选择实际覆盖文字的家族或样式，不向已发布的家族覆盖加载字体。
// 渲染与文字层度量都经由本函数，避免「按 A 字体度量、按 B 字体绘制」。
func (p *Fonts) FaceObject(family drawing.FontFamily, object spec.TextObject, fill *drawing.CTColor) (drawing.FontFace, drawing.FontFamily) {
	cf := canvasFamily(family)
	if cf == nil {
		return nil, nil
	}
	requestedStyle := textFontStyle(object.Weight, object.Italic)
	style := requestedStyle
	if selected, ok := family.(selectedFontFamily); ok {
		style = selected.style
	} else {
		cf = p.systemObjectFamily(cf, object, style)
	}
	if fallback := p.cjkFallbackFace(cf, object, style); fallback.family != nil {
		cf, style = fallback.family, fallback.style
	}
	face := buildTextFaceStyle(cf, object, fill, style)
	if face == nil {
		return nil, nil
	}
	if face.Font.Source == canvas.FontSourceExternal && p.Document != nil {
		if resource := p.GetFont(spec.StID(object.Font)); resource != nil {
			face.PDFReferenceName = p.referenceName(face, object.Font, resource.FontName)
			face.PDFReferenceFamily = strings.TrimSpace(resource.FamilyName)
			if face.PDFReferenceName == "" {
				face.PDFReferenceName = face.PDFReferenceFamily
			}
		}
	}
	var actual drawing.FontFamily = cf
	if style != requestedStyle {
		actual = selectedFontFamily{family: cf, style: style}
	}
	return canvasFontFace{fonts: p, face: face, nativeGlyphs: p.nativeGlyphMappings(face, object)}, actual
}

// cjkFallbackFace 在当前字体族画不出对象文字时，另找一个能画出来的字体面；
// 原字体族够用时返回空结果，让调用方沿用它。等宽对象先试等宽的 CJK 字体——
// 代码块里的中文注释必须保持等宽度量，否则缩进会全部错位。
//
// 找不到替代时返回空结果而不是硬换：不能换成同样缺字的字体。
func (p *Fonts) cjkFallbackFace(family *canvas.FontFamily, object spec.TextObject, style drawing.FontStyle) fallbackFace {
	if p.familyCoversText(family, object, style) {
		return fallbackFace{}
	}
	if !systemFontLookupUsable() {
		// wasm 没有可枚举的系统字体，改查已注册的回退字体：浏览器里用户注册了
		// 什么就用什么兜底。此前这里直接返回 nil，于是注册的字画不出的中文
		// 只能变成一片空白——而空白在产物上看不出原因，也没有报错。
		return p.registeredFallbackCovering(family, object, style)
	}
	// 系统字体按文件共享，family.Name() 是首次加载时的别名，不能用于分类。
	// 按当前资源声明和实际字体数据选取回退，避免分类随其他文档的加载顺序改变。
	order := cjkFallbackFamilies
	if p.prefersFixedWidthFallback(family, object, style) {
		order = cjkFixedWidthFamilies
	}
	styles := []drawing.FontStyle{style}
	if style.Italic() {
		// 系统字体索引只匹配原生倾斜样式，常见中文字体只有正体。
		// GB/T 33190—2016 §11.2 表45的 Italic 是显示样式：
		// 原生斜体都缺字时，保留字重加载正体，再由 canvas 合成倾斜。
		styles = append(styles, style&^drawing.FontItalic)
	}
	for _, loadStyle := range styles {
		for _, name := range order {
			candidate, ok := loadCachedSystemFont(p, name, loadStyle)
			if !ok || candidate == family {
				continue
			}
			// 覆盖检查、度量和绘制都使用请求样式，而不是用于查找文件的正体样式。
			if p.familyCoversText(candidate, object, style) {
				slog.Debug("fallback to CJK-capable system font", "from", family.Name(), "to", name)
				return fallbackFace{family: candidate, style: style}
			}
		}
	}
	return fallbackFace{}
}

func (p *Fonts) prefersFixedWidthFallback(family *canvas.FontFamily, object spec.TextObject, style drawing.FontStyle) bool {
	if p != nil && p.Document != nil {
		if resource := p.GetFont(spec.StID(object.Font)); resource != nil && isFixedWidthFont(resource) {
			return true
		}
	}
	face := probeFamilyFace(family, cjkProbeSize, style)
	if face == nil || face.Font == nil || face.Font.SFNT == nil {
		return false
	}
	if face.Font.Post != nil && face.Font.Post.IsFixedPitch != 0 {
		return true
	}
	// canvas.Font.Name() 也被 FontFamily.LoadFont 改写成族别名，直接读 SFNT 名称表。
	if face.Font.SFNT.Name != nil {
		for _, id := range []font.NameID{font.NameFontFamily, font.NamePreferredFamily, font.NamePostScript} {
			for _, record := range face.Font.SFNT.Name.Get(id) {
				if isFixedWidthName(record.String()) {
					return true
				}
			}
		}
	}
	return false
}

// registeredFallbackCovering 在已注册的回退字体里找一个能画出对象文字的族。
//
// 这是 wasm 下的缺字兜底：那里没有可枚举的系统字体，可用的只有用户注册
// 进来的那几份。先挑样式对得上的，再退到任意样式——粗体用常规体画好过
// 整段画不出来。找不到就返回空结果，让调用方沿用原字体（画成豆腐块，而不是
// 整段空白）。
//
// 换字体会改变度量，所以只在原字体确实画不出时才换：文字层与绘制都经由
// FaceObject，二者看到的是同一份决策，不会出现"按 A 度量、按 B 绘制"。
func (p *Fonts) registeredFallbackCovering(
	current *canvas.FontFamily, object spec.TextObject, style drawing.FontStyle,
) fallbackFace {
	p.mu.Lock()
	faces := append([]fallbackFace(nil), p.fallbackFaces...)
	p.mu.Unlock()
	// 两轮：先只要样式匹配的，再放宽到任意样式。
	for _, sameStyleOnly := range []bool{true, false} {
		for _, face := range faces {
			if face.family == nil {
				continue
			}
			if sameStyleOnly && face.style != style {
				continue
			}
			// 第二轮检查来源实际样式，并把它传给字体面构造；只换家族而保留
			// 原请求样式会再次选中缺字的面。同族的其他样式也必须参与检查。
			if p.familyCoversText(face.family, object, face.style) {
				slog.Debug("fallback to registered font",
					"from", current.Name(), "to", face.family.Name())
				return face
			}
		}
	}
	return fallbackFace{}
}

// buildTextFace 根据文字对象样式创建 canvas 字体面。
func buildTextFace(family *canvas.FontFamily, object spec.TextObject, fill *drawing.CTColor) *canvas.FontFace {
	return buildTextFaceStyle(family, object, fill, textFontStyle(object.Weight, object.Italic))
}

// buildTextFaceStyle 使用覆盖检查选中的实际样式；字号、填充和 CTM 仍来自原文字对象。
func buildTextFaceStyle(family *canvas.FontFamily, object spec.TextObject, fill *drawing.CTColor, style drawing.FontStyle) *canvas.FontFace {
	args := make([]any, 0, 3)
	switch {
	case fill != nil && fill.Gradient != nil:
		args = append(args, canvasconv.ToCanvasGradient(fill.Gradient))
	case fill != nil && fill.HasValue:
		args = append(args, fill.Value)
	default:
		// OFD 未指定 FillColor 时，文字填充默认为黑色。
		// 不能使用透明色，否则 PDF 渲染器会输出非法的 NaN 颜色值破坏内容流。
		args = append(args, canvas.Black)
	}
	args = append(args, canvasStyle(style), canvas.FontNormal)
	if object.CTM != nil {
		// 模板常用极小字号配合CTM放大，并叠加独立字形轮廓描边。
		// 文字单独吸附像素会偏离精确定位的轮廓，低DPI下形成两层错位重影。
		args = append(args, font.NoHinting)
	}
	face := normalizeItalicFace(family.Face(object.Size*2.83465, args...))
	// GB/T 33190—2016 §11.1 表44的 Font.Bold 用于匹配替代字型，
	// §11.2 表45的默认 Weight=400 不应反向减细已选字体的原始轮廓。
	// 只调整新建字体面；显式的非默认字重仍沿用原有匹配和合成策略。
	if (object.Weight <= 0 || object.Weight == 400) && face.FauxBold < 0 {
		face.FauxBold = 0
	}
	return face
}

// textFontStyle 将 OFD 字重映射为 canvas 支持的标准字重。
func textFontStyle(weight int, italic bool) drawing.FontStyle {
	if weight <= 0 {
		weight = 400
	}

	style := drawing.FontRegular
	switch {
	case weight < 150:
		style = drawing.FontThin
	case weight < 250:
		style = drawing.FontExtraLight
	case weight < 350:
		style = drawing.FontLight
	case weight < 450:
		style = drawing.FontRegular
	case weight < 550:
		style = drawing.FontMedium
	case weight < 650:
		style = drawing.FontSemiBold
	case weight < 750:
		style = drawing.FontBold
	case weight < 850:
		style = drawing.FontExtraBold
	default:
		style = drawing.FontBlack
	}
	if italic {
		style |= drawing.FontItalic
	}
	return style
}

// faceCoversText 判断字体面是否逐字覆盖可见 Unicode 文本。控制字符不参与
// 覆盖查询；没有可绘制字符时由调用方按无法覆盖处理。
func faceCoversText(face *canvas.FontFace, value string) bool {
	covered := false
	for _, r := range value {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == '\uFFFD' {
			continue
		}
		if face.Font.GlyphIndex(r) == 0 {
			return false
		}
		covered = true
	}
	return covered
}

// directTextPath 处理 cmap 可通过 GlyphIndex 使用、但无法被文字整形器使用的
// 子集字体。普通文字仍会在后续使用 Canvas 的文字整形功能；这里对字体已覆盖
// 的 Unicode 文本返回 nil（示意“无需按字形映射构建”），避免构造完整轮廓。
func (p *Fonts) directTextPath(face *canvas.FontFace, value string) *canvas.Path {
	if face == nil || face.Font == nil {
		return nil
	}
	if !fontrepair.ContainsGlyphRune(value) && faceCoversText(face, value) {
		// 普通 Unicode 文字已被字体逐字覆盖，无需生成完整轮廓来判断能否整形；
		// 这里不构造路径，避免合成粗体的昂贵轮廓偏移。
		return nil
	}
	if face.Font.SFNT == nil {
		return nil
	}
	path := &canvas.Path{}
	advance := 0.0
	for _, r := range []rune(value) {
		glyphID := face.Font.GlyphIndex(r)
		if glyphID == 0 {
			return nil
		}
		if err := face.Font.GlyphPath(path, glyphID, face.PPEM(canvas.DefaultResolution), face.MmPerEm*advance, 0, face.MmPerEm, font.NoHinting); err != nil {
			return nil
		}
		advance += float64(face.Font.SFNT.GlyphAdvance(glyphID))
	}
	if path.Empty() {
		return nil
	}
	return path
}

// canvasStyle 把中性字体样式转换为 canvas 字体样式（两者取值一致）。
func canvasStyle(style drawing.FontStyle) canvas.FontStyle { return canvas.FontStyle(style) }
