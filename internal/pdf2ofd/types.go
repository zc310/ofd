package pdf2ofd

import (
	"image"
	"regexp"

	"github.com/go-text/typesetting/font/opentype/tables"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/fontrepair"
	fontparser "github.com/zc310/ofd/internal/thirdparty/font"
	"github.com/zc310/ofd/pkg/creator"
)

const pdfPointToMillimeter = 25.4 / 72

var pdfObjectHeader = regexp.MustCompile(`(?m)(\d+)\s+(\d+)\s+obj(?:[ \t\r\n])`)

var pdfRootReference = regexp.MustCompile(`/Root\s+(\d+)\s+(\d+)\s+R`)

type pdfIndirectObject struct {
	number     int
	generation int
	data       []byte
}

type pdfPageInfo struct {
	minX, minY, maxX, maxY float64
	userUnit               float64
	rotate                 int
}

type pdfFontInfo struct {
	widths     map[int]float64
	defaultW   float64
	toUnicode  map[uint32]string
	cidToGID   map[uint16]uint16
	codeBytes  int
	familyName string
	encoding   string
	format     string
	data       []byte
	// originalData 仅用于默认的原始字体存储；data 继续供字形解析和度量使用。
	originalData []byte
	codeToGID    map[uint32]uint16
	glyphWidths  map[uint16]float64
	sfnt         *fontparser.SFNT
	// ascent、descent 保存基线上方和下方的字形范围，单位为千分之一 em，均为非负值。
	ascent, descent float64
	maxUnicodeBytes int64
	// cidFromCmap 标记可以从内嵌 cmap 反查 CID 对应的 Unicode，见 cidUnicode。
	// 只有 CID 字体且自带字符集映射时置位。
	cidFromCmap bool
	// bold、italic 是依据字体名称推断的样式，写入文字对象后阅读器才能
	// 选中与嵌入字体匹配的样式，避免对已是斜体/粗体的字体再叠加合成样式。
	bold, italic            bool
	vertical                bool
	verticalMetrics         map[uint16]pdfVerticalMetric
	predefined              *pdfPredefinedCMap
	encodingCMap            *pdfEncodingCMap
	encodedUnicode          map[uint64]string
	substitute              bool
	verticalSubstitutions   [][]tables.SingleSubs
	verticalMissingReported bool
	defaultVY, defaultW1    float64
	type3                   *pdfType3Font
}

type pdfVerticalMetric struct{ advance, x, y float64 }

// cidUnicode 把 CID 还原成 Unicode，查不到时返回 false。
//
// CID 只是子字体的字形编号，不携带字符语义：/Encoding 为 Identity-H 时也只表示
// 2 字节码原样传给子字体。PDF 没有 /ToUnicode 时，字符集映射只存在于 CFF 的
// charset 里；fontrepair 包装裸 CFF 时已把 Unicode 连同字形 ID 一并写进 cmap
// （F0000+CID 与 Unicode 两条映射指向同一 GID），所以用 GlyphRune(CID) 取 GID
// 再由 GlyphToUnicode 反查即可，不必在本仓库另存一份字符集表。
//
// 少了这一步，中文 CID 会退化成 U+FFFD：文字层码位错误，阅读器按 cmap 查到的
// 字形也就与原文不符（表现为「画出来了但字是错的」）。
//
// 反查结果写回 toUnicode 复用。decodePDFText 以值传递 pdfFontInfo，但 map 是引用
// 类型，写入对后续调用可见；每个不同 CID 只查一次。
func (f pdfFontInfo) cidUnicode(code uint64) (string, bool) {
	if !f.cidFromCmap || f.sfnt == nil {
		return "", false
	}
	if value := pdfCodeUnicode(code, f); value != "" {
		return value, true
	}
	cid := pdfCIDCode(code, f)
	glyph := f.sfnt.GlyphIndex(fontrepair.GlyphRune(cid))
	if mapped, ok := f.cidToGID[cid]; ok {
		glyph = mapped
	}
	if glyph == 0 {
		return "", false
	}
	value, ok := unicodeForGlyph(f.sfnt, glyph)
	if !ok {
		return "", false
	}
	if f.encodingCMap != nil {
		f.encodedUnicode[code] = value
	} else {
		f.toUnicode[uint32(code)] = value
	}
	return value, true
}

// pdfImageDataCache 保存与当前 PDF 图像对象对应的已编码媒体数据。
type pdfImageDataCache struct {
	data   []byte
	format string
}

type pdfPathCommand struct {
	op     string
	values []float64
}

type pdfGraphicsState struct {
	ctm, textMatrix, lineMatrix [6]float64
	fontName                    string
	fontSize                    float64
	fill, stroke                pdfColor
	// fillPaint、strokePaint 是 Pattern 颜色空间下 scn/SCN 选中的图案填充；
	// 非 nil 时优先于 fill/stroke 的纯色，用于保留 PDF 渐变与平铺图案。
	fillPaint, strokePaint *pdfPatternPaint
	// fillSpace、strokeSpace 是当前非描边/描边颜色空间，用于正确解释
	// sc/scn 与 SC/SCN 的分量（例如 Separation 的 tint 值）。
	fillSpace, strokeSpace           *pdfColorSpace
	lineWidth                        float64
	lineCap, lineJoin                int
	miterLimit                       float64
	renderMode                       int
	charSpacing, wordSpacing, hScale float64
	textLeading                      float64
	textRise                         float64
	// dashPattern、dashOffset 是 `d` 设置的虚线数组与起始偏移（PDF 用户空间
	// 单位）。空数组表示实线。
	dashPattern []float64
	dashOffset  float64
	// fillAlpha、strokeAlpha 是 ExtGState 的 ca/CA 不透明度（0-1）。
	fillAlpha, strokeAlpha float64
	// groupAlpha 仅用于可以直接输出矢量的单次 Normal 组绘制；组内 gs 不得
	// 覆盖外层透明度。多图元组在独立合成缓冲中处理。
	groupAlpha    float64
	groupAlphaSet bool
	// blendMode 是 ExtGState 的 BM 名称；非 Normal 模式通常在实际背景上合成。
	blendMode string
	// blendDiagnostic 将 Darken 诊断推迟到无法等价保留矢量的实际绘制。
	blendDiagnostic *pdfBlendDiagnostic
	// lumMask 是 ExtGState 的 /SMask（/S /Luminosity）解析出的掩码图像流，
	// 为 nil 表示当前没有软掩码。OFD 没有软掩码语义，该图像会被当作 alpha
	// 烘进随后绘制的图像里，因此只在掩码确实由图像生成时才非 nil。
	lumMask           *types.StreamDict
	softMask          *pdfTransparencyMask
	constantMaskBlack bool
	alphaIsShape      bool
	// clips 是当前生效的裁剪区域（设备坐标），按 PDF 的 W/W* 逐个求交。
	clips []pdfClipRegion
}

type pdfColor struct{ r, g, b uint8 }

// pdfClipRegion 是一个 PDF 裁剪区域，commands 中的坐标已应用 CTM。
type pdfClipRegion struct {
	commands []pdfPathCommand
	evenOdd  bool
	texts    []creator.Text
	empty    bool
}

type pdfInterpreter struct {
	control                        *conversionControl
	source                         Diagnostic
	ctx                            *model.Context
	page                           *creator.Page
	document                       *creator.Document
	info                           pdfPageInfo
	state                          pdfGraphicsState
	stack                          []pdfGraphicsState
	path                           []pdfPathCommand
	pointX, pointY, startX, startY float64
	fonts                          map[string]pdfFontInfo
	fontAliases                    map[string]string
	// fontCache 按 PDF 字体对象号跨页复用已解析的 pdfFontInfo。同一字体对象
	// 在每页都要重复解压 FontFile 流、修复并解析 SFNT、展开 /W 数组并逐 CID
	// 查 cmap，是多页 PDF 转换的主要开销。加载完成后的 pdfFontInfo 视为不可变，
	// 可直接共享。
	fontCache map[types.Object]pdfFontInfo
	// imageCache 按间接图像对象缓存解码结果。多页 PDF 经常重复引用同一张
	// 扫描图，缓存可以避免每次 Do 都重新解码 JPEG/JPX 并重新编码 PNG。
	imageCache map[types.IndirectRef]pdfImageDataCache
	// pendingClip 保存 W/W* 指定的裁剪路径，待下一个路径绘制操作生效。
	pendingClip        []pdfPathCommand
	hasPendingClip     bool
	pendingClipEvenOdd bool
	// pendingClipBeforePath 兼容少数把 W/W* 放在路径构造之前的损坏内容流。
	pendingClipBeforePath bool
	// 字形裁剪属于文字对象，ET 时才并入图形状态，不随 q/Q 恢复。
	textClip           pdfClipRegion
	textClipActive     bool
	type3Uncolored     bool
	transparency       *pdfTransparencyGroup
	parseDepth         int
	patternBase        *[6]float64
	hiddenMarked       bool
	transparencyShape  *image.NRGBA
	transparencyRaster *image.NRGBA
}
