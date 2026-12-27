package canvas

import (
	"container/list"
	"encoding/binary"
	"fmt"
	"image/color"
	"math"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/zc310/ofd/internal/thirdparty/canvas/text"
	"github.com/zc310/ofd/internal/thirdparty/font"
)

// FontStyle defines the font style to be used for the font. It specifies a boldness with optionally italic, e.g. FontBlack | FontItalic will specify a black boldness (a font-weight of 800 in CSS) and italic.
type FontStyle int

// see FontStyle
const (
	FontRegular    FontStyle = iota // 400
	FontThin                        // 100
	FontExtraLight                  // 200
	FontLight                       // 300
	FontMedium                      // 500
	FontSemiBold                    // 600
	FontBold                        // 700
	FontExtraBold                   // 800
	FontBlack                       // 900
	FontItalic     FontStyle = 1 << 8
)

// Italic returns true if italic.
func (style FontStyle) Italic() bool {
	return style&FontItalic != 0
}

// Weight returns the font weight (FontRegular, FontBold, ...)
func (style FontStyle) Weight() FontStyle {
	return style & 0xFF
}

// CSS returns the CSS boldness value for the font face.
func (style FontStyle) CSS() int {
	switch style.Weight() {
	case FontThin:
		return 100
	case FontExtraLight:
		return 200
	case FontLight:
		return 300
	case FontMedium:
		return 500
	case FontSemiBold:
		return 600
	case FontBold:
		return 700
	case FontExtraBold:
		return 800
	case FontBlack:
		return 900
	}
	return 400
}

// FauxWeight returns the path offset for fake boldness relative to regular style. The offset is multiplied by the font size (in millimeters) for an offset in millimeters.
func (style FontStyle) FauxWeight() float64 {
	switch style.Weight() {
	case FontThin:
		return -0.02
	case FontExtraLight:
		return -0.01
	case FontLight:
		return -0.005
	case FontMedium:
		return 0.005
	case FontSemiBold:
		return 0.01
	case FontBold:
		return 0.02
	case FontExtraBold:
		return 0.03
	case FontBlack:
		return 0.04
	}
	return 0.0
}

func (style FontStyle) String() string {
	var s string
	switch style.Weight() {
	case FontThin:
		s = "Thin"
	case FontExtraLight:
		s = "ExtraLight"
	case FontLight:
		s = "Light"
	case FontRegular:
		s = "Regular"
	case FontMedium:
		s = "Medium"
	case FontSemiBold:
		s = "SemiBold"
	case FontBold:
		s = "Bold"
	case FontExtraBold:
		s = "ExtraBold"
	case FontBlack:
		s = "Black"
	default:
		return "Unknown"
	}
	if style.Italic() {
		s += " Italic"
	}
	return s
}

// FontVariant defines the font variant to be used for the font, such as subscript or smallcaps.
type FontVariant int

// see FontVariant
const (
	FontNormal FontVariant = iota
	FontSubscript
	FontSuperscript
	FontSmallcaps
)

func (variant FontVariant) String() string {
	switch variant {
	case FontNormal:
		return "Normal"
	case FontSubscript:
		return "Subscript"
	case FontSuperscript:
		return "Superscript"
	case FontSmallcaps:
		return "Smallcaps"
	}
	return "Unknown"
}

////////////////////////////////////////////////////////////////

// FontSubsetter holds a map between original glyph IDs and new glyph IDs in a subsetted font.
type FontSubsetter struct {
	IDs   []uint16          // old glyphIDs for increasing new glyphIDs
	IDMap map[uint16]uint16 // old to new glyphID
}

// NewFontSubsetter returns a new font subsetter.
func NewFontSubsetter() *FontSubsetter {
	return &FontSubsetter{
		IDs:   []uint16{0}, // .notdef should always be at zero
		IDMap: map[uint16]uint16{0: 0},
	}
}

// Get maps a glyphID of the original font to the subsetted font. If the glyphID is not subsetted, it will be added to the map.
func (subsetter *FontSubsetter) Get(glyphID uint16) uint16 {
	if subsetGlyphID, ok := subsetter.IDMap[glyphID]; ok {
		return subsetGlyphID
	}
	subsetGlyphID := uint16(len(subsetter.IDs))
	subsetter.IDs = append(subsetter.IDs, glyphID)
	subsetter.IDMap[glyphID] = subsetGlyphID
	return subsetGlyphID
}

// List returns all subsetted IDs in the order of appearance.
func (subsetter *FontSubsetter) List() []uint16 {
	return subsetter.IDs
}

////////////////////////////////////////////////////////////////

var systemFonts = struct {
	*font.SystemFonts
	sync.Mutex
}{}

// CacheSystemFonts will write and load the list of system fonts to the given filename. It scans the given directories for fonts, leave nil to use font.DefaultFontDirs().
func CacheSystemFonts(filename string, dirs []string) error {
	var fonts *font.SystemFonts
	if info, err := os.Stat(filename); err == nil && info.Mode().IsRegular() {
		fonts, err = font.LoadSystemFonts(filename)
		if err != nil {
			return err
		}
	}
	if fonts == nil || fonts.Version != font.SystemFontIndexVersion {
		if dirs == nil {
			dirs = font.DefaultFontDirs()
		}
		var err error
		fonts, err = font.FindSystemFonts(dirs)
		if err != nil {
			return err
		}
		if err := fonts.Save(filename); err != nil {
			return err
		}
	}
	systemFonts.Lock()
	systemFonts.SystemFonts = fonts
	systemFonts.Unlock()
	return nil
}

// FindSystemFont finds the path to a font from the system's fonts.
func FindSystemFont(name string, style FontStyle) (string, bool) {
	metadata, ok := FindSystemFontFace(name, style)
	return metadata.Filename, ok
}

// FindSystemFontFace preserves the collection index and native style selected
// by system font matching; a file path alone cannot identify a TTC face.
func FindSystemFontFace(name string, style FontStyle) (font.FontMetadata, bool) {
	systemFonts.Lock()
	defer systemFonts.Unlock()
	return findSystemFontFace(&systemFonts.SystemFonts, name, style, func() (*font.SystemFonts, error) {
		return font.SystemFontsForLookup(name)
	})
}

func findSystemFont(fonts **font.SystemFonts, name string, style FontStyle, scan func() (*font.SystemFonts, error)) (string, bool) {
	metadata, ok := findSystemFontFace(fonts, name, style, scan)
	return metadata.Filename, ok
}

func findSystemFontFace(fonts **font.SystemFonts, name string, style FontStyle, scan func() (*font.SystemFonts, error)) (font.FontMetadata, bool) {
	if *fonts == nil {
		found, err := scan()
		if err != nil || found == nil {
			return font.FontMetadata{}, false
		}
		*fonts = found
	}
	return (*fonts).Match(name, font.ParseStyleCSS(style.CSS(), style.Italic()))
}

// Font defines an SFNT font such as TTF or OTF.
type Font struct {
	*font.SFNT
	name       string
	style      FontStyle
	shaper     text.Shaper
	variations string
	features   string

	// Source 在字体发布前设置，供 PDF 区分文档内嵌字体和外部回退字体。
	Source FontSource

	// glyphCache memoizes toPath outlines for this font. It lives on the font
	// rather than in a package-level cache: a shared cache keyed by *Font would
	// keep every font (and its parsed glyph tables, tens of MB for CJK) alive
	// until the entry was evicted, so browsing many documents grew memory
	// without bound. Per-font, the cache is released together with the font.
	glyphCache glyphPathCacheStore
}

// FontSource 标识渲染字体的来源；未知来源保持写入器原有行为。
type FontSource uint8

const (
	FontSourceUnknown FontSource = iota
	FontSourceDocument
	FontSourceExternal
)

// LoadSystemFont 加载系统匹配的字体面，Style 保留实际原生样式而非请求样式。
func LoadSystemFont(name string, style FontStyle) (*Font, error) {
	metadata, ok := FindSystemFontFace(name, style)
	if !ok {
		return nil, fmt.Errorf("failed to find font '%s'", name)
	}
	loaded, err := LoadFontCollection(metadata.Filename, metadata.Index, nativeFontStyle(metadata.Style))
	if err != nil {
		return nil, err
	}
	loaded.Source = FontSourceExternal
	return loaded, nil
}

func nativeFontStyle(style font.Style) FontStyle {
	for candidate := FontRegular; candidate <= FontBlack; candidate++ {
		if font.ParseStyleCSS(candidate.CSS(), style.Italic()).Weight() == style.Weight() {
			if style.Italic() {
				candidate |= FontItalic
			}
			return candidate
		}
	}
	return FontRegular
}

// LoadFontFile loads a font from a file.
func LoadFontFile(filename string, style FontStyle) (*Font, error) {
	b, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to load font file '%s': %w", filename, err)
	}
	return LoadFont(b, 0, style)
}

// LoadFontCollection loads a font from a collection file and uses the font at the specified index.
func LoadFontCollection(filename string, index int, style FontStyle) (*Font, error) {
	b, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to load font file '%s': %w", filename, err)
	}
	return LoadFont(b, index, style)
}

var nonameFonts atomic.Uint64 //nolint:gochecknoglobals // A process-wide sequence keeps unnamed fonts unique across concurrent loads.

// LoadFont loads a font from memory.
func LoadFont(b []byte, index int, style FontStyle) (*Font, error) {
	SFNT, err := font.ParseSFNT(b, index)
	if err != nil {
		return nil, err
	}

	shaper, err := text.NewShaperSFNTData(SFNT, b, index)
	if err != nil {
		return nil, err
	}

	name := ""
NameLoop:
	for _, id := range []int{6, 4, 1} {
		for _, record := range SFNT.Name.Get(font.NameID(id)) {
			name = record.String()
			break NameLoop
		}
	}
	if name == "" {
		name = fmt.Sprintf("f%d", nonameFonts.Add(1)-1)
	}

	font := &Font{
		SFNT:   SFNT,
		name:   name,
		style:  style,
		shaper: shaper,
	}
	return font, nil
}

// Destroy should be called when using HarfBuzz to free the C resources.
func (f *Font) Destroy() {
	f.shaper.Destroy()
}

// Name returns the name of the font.
func (f *Font) Name() string {
	return f.name
}

// Style returns the style of the font.
func (f *Font) Style() FontStyle {
	return f.style
}

// SetVariations sets the font variations (not yet supported).
func (f *Font) SetVariations(variations string) {
	// TODO: support font variations
	f.variations = variations
}

// SetFeatures sets the font features (not yet supported).
func (f *Font) SetFeatures(features string) {
	f.features = features
}

// Face gets the font face given by the font size in points and its style. Fill can be any of Paint, color.Color, or canvas.Pattern.
func (f *Font) Face(size float64, ifill any, deco ...FontDecorator) *FontFace {
	face := &FontFace{}
	face.Font = f
	face.Size = size * mmPerPt
	face.Style = f.style
	face.Variant = FontNormal

	if paint, ok := ifill.(Paint); ok {
		face.Fill = paint
	} else if pattern, ok := ifill.(Pattern); ok {
		face.Fill = Paint{Pattern: pattern}
	} else if gradient, ok := ifill.(Gradient); ok {
		face.Fill = Paint{Gradient: gradient}
	} else if col, ok := ifill.(color.Color); ok {
		face.Fill = Paint{Color: rgbaColor(col)}
	}
	face.Deco = deco
	face.Hinting = font.VerticalHinting
	face.MmPerEm = face.Size / float64(face.Font.Head.UnitsPerEm)
	return face
}

////////////////////////////////////////////////////////////////

// FontFamily contains a family of fonts (bold, italic, ...). Allowing to select an italic style as the native italic font or to use faux italic if not present.
type FontFamily struct {
	name  string
	fonts map[FontStyle]*Font
}

// NewFontFamily returns a new font family.
func NewFontFamily(name string) *FontFamily {
	return &FontFamily{
		name:  name,
		fonts: map[FontStyle]*Font{},
	}
}

// Destroy should be called when using HarfBuzz to free the C resources.
func (family *FontFamily) Destroy() {
	for _, font := range family.fonts {
		font.Destroy()
	}
}

// Name returns the name of the font family.
func (family *FontFamily) Name() string {
	return family.name
}

// SetVariations sets the font variations (not yet supported).
func (family *FontFamily) SetVariations(variations string) {
	for _, font := range family.fonts {
		font.SetVariations(variations)
	}
}

// SetFeatures sets the font features (not yet supported).
func (family *FontFamily) SetFeatures(features string) {
	for _, font := range family.fonts {
		font.SetFeatures(features)
	}
}

// LoadSystemFont 按实际原生样式登记系统字体面；Face 按请求样式选择并按需合成。
func (family *FontFamily) LoadSystemFont(name string, style FontStyle) error {
	font, err := LoadSystemFont(name, style)
	if err != nil {
		return err
	}
	family.fonts[font.style] = font
	font.name = family.name
	return nil
}

// MustLoadSystemFont loads a font from the system's fonts and panics on error.
func (family *FontFamily) MustLoadSystemFont(name string, style FontStyle) {
	if err := family.LoadSystemFont(name, style); err != nil {
		panic(err)
	}
}

// LoadFontFile loads a font from a file.
func (family *FontFamily) LoadFontFile(filename string, style FontStyle) error {
	font, err := LoadFontFile(filename, style)
	if err != nil {
		return err
	}
	family.fonts[style] = font
	font.name = family.name
	return nil
}

// MustLoadFontFile loads a font from a filea and panics on error.
func (family *FontFamily) MustLoadFontFile(filename string, style FontStyle) {
	if err := family.LoadFontFile(filename, style); err != nil {
		panic(err)
	}
}

// LoadFontCollection loads a font from a collection file and uses the font at the specified index.
func (family *FontFamily) LoadFontCollection(filename string, index int, style FontStyle) error {
	font, err := LoadFontCollection(filename, index, style)
	if err != nil {
		return err
	}
	family.fonts[style] = font
	font.name = family.name
	return nil
}

// MustLoadFontCollection loads a font from a collection file and uses the font at the specified index. It panics on error.
func (family *FontFamily) MustLoadFontCollection(filename string, index int, style FontStyle) {
	if err := family.LoadFontCollection(filename, index, style); err != nil {
		panic(err)
	}
}

// LoadFont loads a font from memory.
func (family *FontFamily) LoadFont(b []byte, index int, style FontStyle) error {
	font, err := LoadFont(b, index, style)
	if err != nil {
		return err
	}
	family.fonts[style] = font
	font.name = family.name
	return nil
}

// MustLoadFont loads a font from memory. It panics on error.
func (family *FontFamily) MustLoadFont(b []byte, index int, style FontStyle) {
	if err := family.LoadFont(b, index, style); err != nil {
		panic(err)
	}
}

// Face gets the font face given by the font size in points. Other arguments that can be passed: Paint/Pattern/color.Color (=Black), FontStyle (=FontRegular), FontVariant (=FontNormal), multiple FontDecorator, and Hinting (=VerticalHinting).
func (family *FontFamily) Face(size float64, args ...any) *FontFace {
	if len(family.fonts) == 0 {
		panic("font family is empty")
	}

	face := &FontFace{
		Fill:    Paint{Color: Black},
		Hinting: font.VerticalHinting,
		Size:    size * mmPerPt,
	}
	for _, iarg := range args {
		switch arg := iarg.(type) {
		case Paint:
			face.Fill = arg
		case Pattern:
			face.Fill = Paint{Pattern: arg}
		case Gradient:
			face.Fill = Paint{Gradient: arg}
		case color.Color:
			face.Fill = Paint{Color: rgbaColor(arg)}
		case FontStyle:
			face.Style = arg
		case FontVariant:
			face.Variant = arg
		case FontDecorator:
			face.Deco = append(face.Deco, arg)
		case font.Hinting:
			face.Hinting = arg
		}
	}

	// add weight for sub- and superscript
	if face.Variant == FontSubscript || face.Variant == FontSuperscript {
		switch face.Style.Weight() {
		case FontThin:
			face.Style = face.Style&FontItalic | FontExtraLight
		case FontExtraLight:
			face.Style = face.Style&FontItalic | FontLight
		case FontLight:
			face.Style = face.Style&FontItalic | FontRegular
		case FontRegular:
			face.Style = face.Style&FontItalic | FontSemiBold
		case FontMedium:
			face.Style = face.Style&FontItalic | FontSemiBold
		case FontSemiBold:
			face.Style = face.Style&FontItalic | FontBold
		case FontBold:
			face.Style = face.Style&FontItalic | FontExtraBold
		case FontExtraBold:
			face.Style = face.Style&FontItalic | FontBlack
		default:
			face.FauxBold += 0.02
		}
	}

	// find closest font that matches requested style
	face.Font = family.fonts[face.Style]
	if face.Font == nil {
		minDiff := math.Inf(1.0)
		minStyle := FontRegular
		for style := range family.fonts {
			diff := math.Abs(face.Style.FauxWeight() - style.FauxWeight())
			if face.Style.Italic() != style.Italic() {
				diff += 0.02
			}
			if diff < minDiff {
				minStyle = style
				minDiff = diff
			}
		}
		face.Font = family.fonts[minStyle]
		face.FauxBold += face.Style.FauxWeight() - minStyle.FauxWeight()
		if face.Style.Italic() != minStyle.Italic() {
			sign := 1.0
			if !face.Style.Italic() {
				sign = -1.0
			}
			if face.Font.Post.ItalicAngle != 0 {
				face.FauxItalic = sign * math.Tan(-face.Font.Post.ItalicAngle)
			} else {
				face.FauxItalic = sign * 0.3
			}
		}
	}

	if face.Variant == FontSubscript || face.Variant == FontSuperscript {
		scale := 0.583
		xOffset, yOffset := int16(0), int16(0)
		units := float64(face.Font.Head.UnitsPerEm)
		if face.Variant == FontSubscript {
			if face.Font.OS2.YSubscriptXSize != 0 {
				scale = float64(face.Font.OS2.YSubscriptXSize) / units
			}
			if face.Font.OS2.YSubscriptXOffset != 0 {
				xOffset = face.Font.OS2.YSubscriptXOffset
			}
			yOffset = int16(0.33 * units)
			if face.Font.OS2.YSubscriptYOffset != 0 {
				yOffset = -face.Font.OS2.YSubscriptYOffset
			}
		} else if face.Variant == FontSuperscript {
			if face.Font.OS2.YSuperscriptXSize != 0 {
				scale = float64(face.Font.OS2.YSuperscriptXSize) / units
			}
			if face.Font.OS2.YSuperscriptXOffset != 0 {
				xOffset = face.Font.OS2.YSuperscriptXOffset
			}
			yOffset = int16(-0.33 * units)
			if face.Font.OS2.YSuperscriptYOffset != 0 {
				yOffset = face.Font.OS2.YSuperscriptYOffset
			}
		}
		face.Size *= scale
		face.XOffset = int32(float64(xOffset) / scale)
		face.YOffset = int32(float64(yOffset) / scale)
	}
	face.MmPerEm = face.Size / float64(face.Font.Head.UnitsPerEm)
	return face
}

////////////////////////////////////////////////////////////////

// FontFace defines a font face from a given font. It specifies the font size, color, faux styles and font decorations.
type FontFace struct {
	Font *Font

	// PDFReferenceName 是 OFD 声明的字体名，只用于未嵌入字体的 PDF 引用。
	PDFReferenceName string
	// PDFReferenceFamily 是 OFD 的字体族名，供阅读器匹配未嵌入字体。
	PDFReferenceFamily string

	Size    float64 // in mm
	Style   FontStyle
	Variant FontVariant

	Fill    Paint
	Deco    []FontDecorator
	Hinting font.Hinting

	// faux styles for bold, italic, and sub- and superscript
	FauxBold, FauxItalic float64
	XOffset, YOffset     int32

	Language  string
	Script    text.Script
	Direction text.Direction // TODO: really needed here?

	// letter spacing
	// stroke and stroke color
	// line height
	// shadow

	MmPerEm float64 // millimeters per EM unit!
}

// Equals returns true when two font face are equal.
func (face *FontFace) Equals(other *FontFace) bool {
	return reflect.DeepEqual(face, other)
}

// Name returns the name of the underlying font.
func (face *FontFace) Name() string {
	return face.Font.name
}

// HasDecoration returns true if the font face has decorations enabled.
func (face *FontFace) HasDecoration() bool {
	return 0 < len(face.Deco)
}

// FontMetrics contains a number of metrics that define a font face. See https://developer.apple.com/library/archive/documentation/TextFonts/Conceptual/CocoaTextArchitecture/Art/glyph_metrics_2x.png for an explanation of the different metrics.
type FontMetrics struct {
	LineHeight float64
	Ascent     float64
	Descent    float64
	LineGap    float64
	XHeight    float64
	CapHeight  float64

	XMin, YMin float64
	XMax, YMax float64
}

func (m FontMetrics) String() string {
	return fmt.Sprintf("{LineHeight: %v, Ascent: %v, Descent: %v, LineGap: %v, XHeight: %v, CapHeight: %v}", m.LineHeight, m.Ascent, m.Descent, m.LineGap, m.XHeight, m.CapHeight)
}

// Metrics returns the font metrics. See https://developer.apple.com/library/archive/documentation/TextFonts/Conceptual/CocoaTextArchitecture/Art/glyph_metrics_2x.png for an explanation of the different metrics.
func (face *FontFace) Metrics() FontMetrics {
	// TODO: use resolution
	sfnt := face.Font.SFNT
	ascender, descender, lineGap := sfnt.VerticalMetrics()
	return FontMetrics{
		LineHeight: face.MmPerEm * float64(ascender+descender+lineGap),
		Ascent:     face.MmPerEm * float64(ascender),
		Descent:    face.MmPerEm * float64(descender),
		LineGap:    face.MmPerEm * float64(lineGap),
		XHeight:    face.MmPerEm * float64(sfnt.OS2.SxHeight),
		CapHeight:  face.MmPerEm * float64(sfnt.OS2.SCapHeight),
		XMin:       face.MmPerEm * float64(sfnt.Head.XMin),
		YMin:       face.MmPerEm * float64(sfnt.Head.YMin),
		XMax:       face.MmPerEm * float64(sfnt.Head.XMax),
		YMax:       face.MmPerEm * float64(sfnt.Head.YMax),
	}
}

// PPEM returns the pixels-per-EM for a given resolution of the font face.
func (face *FontFace) PPEM(resolution Resolution) uint16 {
	// ppem is for hinting purposes only, this does not influence glyph advances
	if resolution == 0.0 {
		resolution = DefaultResolution
	}
	return uint16(resolution.DPMM() * face.MmPerEm * float64(face.Font.Head.UnitsPerEm))
}

// LineHeight returns the height (ascent+descent) of a line.
func (face *FontFace) LineHeight() float64 {
	metrics := face.Metrics()
	return metrics.Ascent + metrics.Descent
}

// MappedWidth 仅在整形器确认单字与指定字形一致时直接返回宽度。
func (face *FontFace) MappedWidth(value string, id uint16) (float64, bool) {
	f := face.Font
	g, ok := f.shaper.SimpleGlyph(value, face.Direction, face.Script, f.features, f.variations)
	if !ok || g.ID != id {
		return 0, false
	}
	return face.MmPerEm * float64(g.XAdvance), true
}

func (face *FontFace) Glyphs(s string) []text.Glyph {
	ppem := face.PPEM(DefaultResolution)
	return face.Font.shaper.Shape(s, ppem, face.Direction, face.Script, face.Language, face.Font.features, face.Font.variations)
}

// TextWidth returns the width of a given string in millimeters.
func (face *FontFace) TextWidth(s string) float64 {
	return face.textWidth(face.Glyphs(s))
}

func (face *FontFace) textWidth(glyphs []text.Glyph) float64 {
	w := int32(0)
	for _, glyph := range glyphs {
		if !glyph.Vertical {
			w += glyph.XAdvance
		} else {
			w -= glyph.YAdvance
		}
	}
	return face.MmPerEm * float64(w)
}

func (face *FontFace) heights(mode WritingMode) (float64, float64, float64, float64) {
	metrics := face.Metrics()
	if mode != HorizontalTB {
		ascent, descent, lineGap, xHeight := metrics.Ascent, metrics.Descent, metrics.LineGap, metrics.XHeight
		ascent -= xHeight / 2.0
		descent += xHeight / 2.0
		if mode == VerticalLR {
			ascent, descent = descent, ascent
		}
		return ascent + lineGap, ascent, descent, descent + lineGap
	}
	return metrics.Ascent + metrics.LineGap, metrics.Ascent, metrics.Descent, metrics.Descent + metrics.LineGap
}

// ToPath converts a string to its glyph paths.
func (face *FontFace) ToPath(s string) (*Path, float64) {
	return face.toPath(face.Glyphs(s), face.PPEM(DefaultResolution))
}

// glyphPathKey identifies every input that affects the geometry produced by
// toPath.
//
// Only quantities that change the resulting outline are part of the key: the
// font, ppem, FauxBold/FauxItalic, the starting offsets and the per-glyph
// advances. Fill, Deco and the colours do not appear here because toPath only
// builds the outline; painting happens later in RenderPath.
//
// Size has its own field even though it only appears as a factor of
// FauxBold: with FauxBold held equal, a different Size still yields a
// different offset distance d = FauxBold * Size.
type glyphPathKey struct {
	ppem     uint16
	fauxBold float64
	fauxItal float64
	size     float64
	xOffset  int32
	yOffset  int32
	glyphs   string
	advances string
}

func makeGlyphPathKey(face *FontFace, glyphs []text.Glyph, ppem uint16) glyphPathKey {
	ids := make([]byte, 0, len(glyphs)*2)
	advs := make([]byte, 0, len(glyphs)*32)
	var buf [8]byte
	for _, g := range glyphs {
		ids = append(ids, byte(g.ID), byte(g.ID>>8))
		// Encode advances and offsets as float64 bit patterns so that -0 versus
		// 0 and differing NaN payloads stay distinguishable. Glyph offsets are
		// part of buildPath's geometry (combining marks rely on them).
		for _, value := range []float64{float64(g.XAdvance), float64(g.YAdvance), float64(g.XOffset), float64(g.YOffset)} {
			binary.BigEndian.PutUint64(buf[:], math.Float64bits(value))
			advs = append(advs, buf[:]...)
		}
	}
	return glyphPathKey{
		ppem:     ppem,
		fauxBold: face.FauxBold, fauxItal: face.FauxItalic, size: face.Size,
		xOffset: face.XOffset, yOffset: face.YOffset,
		glyphs: string(ids), advances: string(advs),
	}
}

// glyphPathCache memoizes the result of toPath for a single font.
//
// On a 1000-page document toPath runs more than thirty thousand times while
// only about a thousand distinct (parameters, glyph sequence) combinations
// occur -- the same line of text reappears on dozens of pages. Rebuilding an
// outline is expensive: whenever FauxBold is non-zero, Path.Offset flattens,
// offsets and refits every cubic bezier in the path, which profiling showed to
// be 58% of the CPU time of a full conversion. The cache reduces that work
// from "once per drawn glyph" to "once per distinct glyph".
//
// The cache lives on the Font (Font.glyphCache) rather than in a package-level
// store. A shared store keyed by *Font pins every font -- together with its
// parsed glyph tables, tens of MB for a CJK font -- until the entry is
// evicted, so opening one document after another grew memory without bound.
// Per font, the cache is released with the font itself.
//
// 只读绘制借用缓存轮廓；ToPath 及需要修改轮廓的装饰线使用独立副本。
const maxGlyphPathCacheEntries = 8192
const maxGlyphPathCacheBytes = 16 << 20

type glyphPathCacheStore struct {
	mu      sync.Mutex
	entries map[glyphPathKey]*list.Element
	lru     *list.List
	weight  int64
}

type glyphPathCacheItem struct {
	key    glyphPathKey
	entry  *glyphPathCacheEntry
	weight int64
}

// glyphPathCacheHits and glyphPathCacheMisses let tests assert the hit rate.
var glyphPathCacheHits, glyphPathCacheMisses int64

func (face *FontFace) toPath(glyphs []text.Glyph, ppem uint16) (*Path, float64) {
	path, width := face.readOnlyPath(glyphs, ppem)
	return path.Copy(), width
}

// readOnlyPath 返回只读轮廓。调用方不得变换、闭合或交给会修改路径的装饰器。
func (face *FontFace) readOnlyPath(glyphs []text.Glyph, ppem uint16) (*Path, float64) {
	key := makeGlyphPathKey(face, glyphs, ppem)
	cache := &face.Font.glyphCache
	if entry, ok := cache.load(key); ok {
		atomic.AddInt64(&glyphPathCacheHits, 1)
		return entry.path, entry.width
	}
	p, width := face.buildPath(glyphs, ppem)
	entry, loaded := cache.store(key, &glyphPathCacheEntry{path: p, width: width})
	if loaded {
		atomic.AddInt64(&glyphPathCacheHits, 1)
		return entry.path, entry.width
	}
	atomic.AddInt64(&glyphPathCacheMisses, 1)
	return p, width
}

func (c *glyphPathCacheStore) load(key glyphPathKey) (*glyphPathCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		return nil, false
	}
	element, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.lru.MoveToFront(element)
	return element.Value.(*glyphPathCacheItem).entry, true
}

// store inserts an entry and evicts only the least recently used entries when
// the bound is reached. It returns an existing entry when another goroutine
// populated the same key while this goroutine was building the path.
func (c *glyphPathCacheStore) store(key glyphPathKey, entry *glyphPathCacheEntry) (*glyphPathCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.lru.MoveToFront(element)
		return element.Value.(*glyphPathCacheItem).entry, true
	}
	// 键可以是一整段文字，轮廓容量和链表节点也计入预算；超大项不冲掉热缓存。
	weight := int64(len(key.glyphs)) + int64(len(key.advances)) + int64(cap(entry.path.d))*8 +
		int64(unsafe.Sizeof(glyphPathCacheItem{})+unsafe.Sizeof(glyphPathCacheEntry{})+unsafe.Sizeof(Path{})+unsafe.Sizeof(list.Element{})) + 64
	if weight > maxGlyphPathCacheBytes {
		return entry, false
	}
	if c.entries == nil {
		c.entries = make(map[glyphPathKey]*list.Element)
		c.lru = list.New()
	}
	element := c.lru.PushFront(&glyphPathCacheItem{key: key, entry: entry, weight: weight})
	c.entries[key] = element
	c.weight += weight
	for c.lru.Len() > maxGlyphPathCacheEntries || c.weight > maxGlyphPathCacheBytes {
		oldest := c.lru.Back()
		item := oldest.Value.(*glyphPathCacheItem)
		delete(c.entries, item.key)
		c.lru.Remove(oldest)
		c.weight -= item.weight
	}
	return entry, false
}

type glyphPathCacheEntry struct {
	path  *Path
	width float64
}

// buildPath builds the glyph outline for real, without consulting the cache.
func (face *FontFace) buildPath(glyphs []text.Glyph, ppem uint16) (*Path, float64) {
	p := &Path{}
	f := face.MmPerEm
	x, y := face.XOffset, face.YOffset
	embolden := 0.0005 <= face.FauxBold
	for _, glyph := range glyphs {
		target := p
		if embolden {
			target = &Path{}
		}
		_ = face.Font.GlyphPath(target, glyph.ID, ppem, f*float64(x+glyph.XOffset), f*float64(y+glyph.YOffset), f, font.NoHinting)
		if embolden && !target.Empty() {
			p = p.Append(emboldenGlyphPath(target, face.FauxBold*face.Size))
		}
		x += glyph.XAdvance
		y += glyph.YAdvance
	}

	if face.FauxItalic != 0.0 {
		p = p.Transform(Identity.Shear(face.FauxItalic, 0.0))
	}
	return p, face.MmPerEm * float64(x)
}

func (face *FontFace) RenderTo(r Renderer, m Matrix, s string, resolution Resolution) {
	face.renderTo(r, m, face.Glyphs(s), face.PPEM(resolution))
}

func (face *FontFace) renderTo(r Renderer, m Matrix, glyphs []text.Glyph, ppem uint16) {
	p, width := face.readOnlyPath(glyphs, ppem)
	if len(face.Deco) != 0 {
		p = p.Copy()
	}
	if ppem != 0 && face.Hinting != font.NoHinting && !m.HasRotation() {
		// grid-align vertically on pixel raster, this improves font sharpness
		dpmm := float64(ppem) / face.MmPerEm / float64(face.Font.Head.UnitsPerEm)
		_, dy := m.Pos()
		m = m.Translate(0.0, float64(int(dy*dpmm+0.5))/dpmm-dy)
	}
	if face.Deco != nil {
		for _, deco := range face.Deco {
			// TODO: start at XOffset and subtract from width?
			deco.Decorate(r, m, face, p, width)
		}
	}

	style := DefaultStyle
	style.Fill = face.Fill
	r.RenderPath(p, style, m)
}

////////////////////////////////////////////////////////////////

// FontDecorator is an interface that returns a path given a font face and a width in millimeters.
type FontDecorator interface {
	Decorate(Renderer, Matrix, *FontFace, *Path, float64)
}

const underlineDistance = 0.075
const underlineThickness = 0.05

// FontUnderline is a font decoration that draws a line under the text.
var FontUnderline = underline{}

type underline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco underline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	p := &Path{}
	p.MoveTo(0.0, y)
	p.LineTo(w, y)
	p = p.Stroke(h, ButtCap, BevelJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (underline) String() string {
	return "Underline"
}

// FontOverline is a font decoration that draws a line over the text.
var FontOverline = overline{}

type overline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco overline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := face.Metrics().Ascent
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	y -= 0.5 * h

	dx := face.FauxItalic * y
	w += face.FauxItalic * y

	p := &Path{}
	p.MoveTo(dx, y)
	p.LineTo(w, y)
	p = p.Stroke(h, ButtCap, BevelJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (overline) String() string {
	return "Overline"
}

// FontStrikethrough is a font decoration that draws a line through the text.
var FontStrikethrough = strikethrough{}

type strikethrough struct {
	Fill Paint
}

func (deco strikethrough) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := face.Metrics().XHeight / 2.0
	if face.Font.OS2.YStrikeoutSize != 0 {
		h = face.MmPerEm * float64(face.Font.OS2.YStrikeoutSize)
	}
	if face.Font.OS2.YStrikeoutPosition != 0 {
		y = face.MmPerEm * float64(face.Font.OS2.YStrikeoutPosition)
	}
	y += 0.5 * h

	dx := face.FauxItalic * y
	w += face.FauxItalic * y

	p := &Path{}
	p.MoveTo(dx, y)
	p.LineTo(w, y)
	p = p.Stroke(h, ButtCap, BevelJoin, Tolerance)

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (strikethrough) String() string {
	return "Strikethrough"
}

// FontDoubleUnderline is a font decoration that draws two lines under the text.
var FontDoubleUnderline = doubleUnderline{}

type doubleUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco doubleUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	p := &Path{}
	p.MoveTo(0.0, y)
	p.LineTo(w, y)
	p.MoveTo(0.0, y-1.5*h)
	p.LineTo(w, y-1.5*h)
	p = p.Stroke(h, ButtCap, BevelJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (doubleUnderline) String() string {
	return "DoubleUnderline"
}

// FontDottedUnderline is a font decoration that draws a dotted line under the text.
var FontDottedUnderline = dottedUnderline{}

type dottedUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco dottedUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := 0.5 * face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = 0.5 * face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= 2.0 * h
	w -= 2.0 * h
	if w < 0.0 {
		return
	}

	d := 4.0 * h
	n := int(w/d) + 1
	var p *Path
	if n == 1 {
		p = Circle(h).Translate(h+w/2.0, y)
	} else {
		p = &Path{}
		d = w / float64(n-1)
		for i := 0; i < n; i++ {
			p = p.Append(Circle(h).Translate(h+float64(i)*d, y))
		}
	}
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (dottedUnderline) String() string {
	return "DottedUnderline"
}

// FontDashedUnderline is a font decoration that draws a dashed line under the text.
var FontDashedUnderline = dashedUnderline{}

type dashedUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco dashedUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	d := 3.0 * h
	n := 2*int((w-d)/(2.0*d)) + 1

	p := &Path{}
	p.MoveTo(0.0, y)
	p.LineTo(w, y)
	if 2 < n {
		d = w / float64(n)
		p = p.Dash(0.0, d)
	}
	p = p.Stroke(h, ButtCap, BevelJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (dashedUnderline) String() string {
	return "DashedUnderline"
}

// FontWavyUnderline is a font decoration that draws a wavy path under the text.
var FontWavyUnderline = wavyUnderline{}

type wavyUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco wavyUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	dx := 0.707 * h
	w -= 2.0 * dx
	dh := -face.Size * 0.10
	d := 5.0 * h
	n := int(0.5 + w/d)
	if n == 0 {
		return
	}
	d = w / float64(n)

	p := &Path{}
	p.MoveTo(dx, y)
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			p.LineTo(dx+d/3.0, y)
			p.LineTo(dx+d, y+dh)
		} else {
			p.LineTo(dx+d/3.0, y+dh)
			p.LineTo(dx+d, y)
		}
		dx += d
	}
	p = p.Stroke(h, ButtCap, MiterJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (wavyUnderline) String() string {
	return "WavyUnderline"
}

// FontSineUnderline is a font decoration that draws a wavy sine path under the text.
var FontSineUnderline = sineUnderline{}

type sineUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco sineUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	w -= h
	d := 4.0 * h
	n := int(0.5 + w/d)
	if n == 0 {
		return
	}
	d = (w - h) / float64(n)

	dx := h
	dh := -face.Size * 0.10
	y += 0.5 * dh
	p := &Path{}
	p.MoveTo(dx, y)
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			p.QuadTo(dx+d*0.5, y-dh, dx+d, y)
		} else {
			p.QuadTo(dx+d*0.5, y+dh, dx+d, y)
		}
		dx += d
	}
	p = p.Stroke(h, RoundCap, RoundJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (sineUnderline) String() string {
	return "SineUnderline"
}

// FontSawtoothUnderline is a font decoration that draws a wavy sawtooth path under the text.
var FontSawtoothUnderline = sawtoothUnderline{}

type sawtoothUnderline struct {
	Fill    Paint
	Outline float64 // skip distance from text
}

func (deco sawtoothUnderline) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	h := face.Size * underlineThickness
	y := -face.Size * underlineDistance
	if face.Font.Post.UnderlineThickness != 0 {
		h = face.MmPerEm * float64(face.Font.Post.UnderlineThickness)
	}
	if face.Font.Post.UnderlinePosition != 0 {
		y = face.MmPerEm * float64(face.Font.Post.UnderlinePosition)
	}
	y -= h

	dx := 0.707 * h
	w -= 2.0 * dx
	dh := -face.Size * 0.15
	d := 4.0 * h
	n := int(0.5 + w/d)
	if n == 0 {
		return
	}
	d = w / float64(n)

	p := &Path{}
	p.MoveTo(dx, y)
	for i := 0; i < n; i++ {
		if i%2 == 0 {
			p.LineTo(dx+d, y+dh)
		} else {
			p.LineTo(dx+d, y)
		}
		dx += d
	}
	p = p.Stroke(h, ButtCap, MiterJoin, Tolerance)
	if 0.0 < deco.Outline {
		p = p.Not(text.Offset(deco.Outline, Tolerance))
	}

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (sawtoothUnderline) String() string {
	return "SawtoothUnderline"
}

// FontStroke is a font decoration that draws a stroke around the text.
func FontStroke(width float64, ifill any) fontStroke {
	var fill Paint
	if paint, ok := ifill.(Paint); ok {
		fill = paint
	} else if pattern, ok := ifill.(Pattern); ok {
		fill = Paint{Pattern: pattern}
	} else if gradient, ok := ifill.(Gradient); ok {
		fill = Paint{Gradient: gradient}
	} else if col, ok := ifill.(color.Color); ok {
		fill = Paint{Color: rgbaColor(col)}
	}
	return fontStroke{
		Fill:  fill,
		Width: width,
	}
}

type fontStroke struct {
	Fill  Paint
	Width float64 // stroke width
}

func (deco fontStroke) Decorate(r Renderer, m Matrix, face *FontFace, text *Path, w float64) {
	if deco.Width < 0.0 || Equal(deco.Width, 0.0) {
		return
	}
	p := text.Offset(deco.Width, Tolerance).Not(text) // TODO; properly stroke and draw after text? see comments in https://github.com/anaelorlinski/tdewolff-canvas/commit/42d98e876d246ab256e075055f18e8d1876e7af8

	style := DefaultStyle
	if deco.Fill.Has() {
		style.Fill = deco.Fill
	}
	r.RenderPath(p, style, m)
}

func (fontStroke) String() string {
	return "Stroke"
}
