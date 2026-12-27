//go:build !harfbuzz || js

package text

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	typesettingFont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/harfbuzz"
	"github.com/go-text/typesetting/language"

	"github.com/zc310/ofd/internal/thirdparty/font"
)

// Shaper is a text shaper formatting a string in properly positioned glyphs.
type Shaper struct {
	sfnt          *font.SFNT
	font          *harfbuzz.Font
	simpleAdvance bool
	fullFont      func() *harfbuzz.Font
	// buffers recycles harfbuzz Buffers. The shape plan cache (planCache) lives
	// on the Buffer rather than on the Font, so allocating a Buffer per Shape
	// call throws the plan away and forces a full shaping plan recompile on
	// every call (otMapBuilder.compile has to build the font's GSUB class maps,
	// which dominates text shaping cost). The pool is held by pointer so that
	// value copies of Shaper share it; a zero Shaper has no pool and falls back
	// to allocating a Buffer per call.
	buffers *sync.Pool
}

// NewShaper returns a new text shaper.
func NewShaper(b []byte, _ int) (Shaper, error) {
	return newShaper(bytes.NewReader(b))
}

func newShaper(resource opentype.Resource) (Shaper, error) {
	loader, err := opentype.NewLoader(resource)
	if err != nil {
		return Shaper{}, err
	}
	font, err := typesettingFont.NewFont(loader)
	if err != nil {
		return Shaper{}, err
	}
	// 单字直接取步进只适用于不含替换、定位、字形分类或可变度量的字体。
	simple := true
	for _, tag := range []string{"GSUB", "GPOS", "GDEF", "morx", "mort", "kerx", "kern", "trak", "fvar"} {
		if loader.HasTable(opentype.MustNewTag(tag)) {
			simple = false
			break
		}
	}
	return Shaper{
		simpleAdvance: simple,
		font:          harfbuzz.NewFont(typesettingFont.NewFace(font)),
		buffers:       &sync.Pool{New: func() any { return harfbuzz.NewBuffer() }},
	}, nil
}

// sfntResource 让支持按切片取表的 OpenType 加载器借用已解析字体的只读数据。
type sfntResource struct {
	*bytes.Reader

	data []byte
	omit []byte
}

func (r sfntResource) Slice(start, end int64) ([]byte, error) {
	if start < 0 || start >= int64(len(r.data)) || end < start || end > int64(len(r.data)) {
		return nil, io.ErrUnexpectedEOF
	}
	table := r.data[start:end:end]
	if len(r.omit) != 0 && len(table) == len(r.omit) && &table[0] == &r.omit[0] {
		return nil, os.ErrNotExist
	}
	return table, nil
}

// NewShaperSFNT returns a new text shaper using a SFNT structure.
func NewShaperSFNT(sfnt *font.SFNT) (Shaper, error) {
	// TODO: add interface to SFNT for use in this harfbuzz implementation
	s, err := NewShaper(sfnt.Write(), 0)
	s.sfnt = sfnt
	return s, err
}

// NewShaperSFNTData 优先直接读取独立 SFNT，避免将刚解析的字体重新序列化。
// 其他封装格式及无法直接解析的字体仍使用原有的重建路径。
func NewShaperSFNTData(sfnt *font.SFNT, data []byte, index int) (Shaper, error) {
	if index == 0 && len(data) >= 4 &&
		(string(data[:4]) == "\x00\x01\x00\x00" || string(data[:4]) == "true" || string(data[:4]) == "OTTO") {
		// SFNT 已持有这份只读数据，整形器可以直接取表，避免复制 glyf 等大表。
		var omit []byte
		// 仅对带大型灰度点阵的轮廓字体启用。保留完整 SFNT 供绘制和嵌入，
		// 避免普通小字体承担第二套整形器的成本。
		if sfnt != nil && len(sfnt.Tables["glyf"]) != 0 && len(sfnt.Tables["EBDT"]) >= 1<<20 &&
			len(sfnt.Tables["GPOS"]) == 0 && len(sfnt.Tables["kerx"]) == 0 {
			omit = sfnt.Tables["EBLC"]
		}
		if shaper, err := newShaper(sfntResource{Reader: bytes.NewReader(data), data: data, omit: omit}); err == nil {
			shaper.sfnt = sfnt
			if len(omit) != 0 {
				base := shaper.font
				shaper.fullFont = sync.OnceValue(func() *harfbuzz.Font {
					full, err := newShaper(sfntResource{Reader: bytes.NewReader(data), data: data})
					if err != nil {
						return base
					}
					return full.font
				})
			}
			return shaper, nil
		}
	}
	return NewShaperSFNT(sfnt)
}

// Destroy destroys the allocated C memory.
func (s Shaper) Destroy() {
}

// acquireBuffer returns a buffer to shape into. Shape copies its results into
// the returned Glyph slice before releasing the buffer, so callers never hold
// on to a recycled buffer.
func (s Shaper) acquireBuffer() *harfbuzz.Buffer {
	if s.buffers == nil {
		return harfbuzz.NewBuffer()
	}
	if buf, ok := s.buffers.Get().(*harfbuzz.Buffer); ok && buf != nil {
		return buf
	}
	return harfbuzz.NewBuffer()
}

// releaseBuffer returns a buffer to the pool. Clear only resets the state used
// by a single shaping run and keeps both the shape plan cache and the already
// allocated slices, so recycling does not change any shaping result.
func (s Shaper) releaseBuffer(buf *harfbuzz.Buffer) {
	if s.buffers == nil || buf == nil {
		return
	}
	s.buffers.Put(buf)
}

// 普通横排汉字只用水平步进，整形不需要点阵字形边界。组合、竖排等
// 可能查询边界的文字仍使用完整字体，保留原始点阵度量。
func horizontalHan(value string, direction Direction, script Script) bool {
	if direction != DirectionInvalid && direction != LeftToRight || script != ScriptInvalid && script != Han {
		return false
	}
	for _, r := range value {
		if r < 0x4e00 || r > 0x9fff {
			return false
		}
	}
	return true
}

// SimpleGlyph 返回无需整形的单字及其水平步进。限定为横排 ASCII 和基本
// 汉字，避免组合、方向镜像与规范化；使用整形器自身的 cmap 和缩放。
func (s Shaper) SimpleGlyph(text string, direction Direction, script Script, features, variations string) (Glyph, bool) {
	if s.simpleAdvance && len(text) <= 3 && (direction == 0 || direction == LeftToRight) &&
		(script == 0 || script == Latin || script == Han) && features == "" && variations == "" {
		r, n := utf8.DecodeRuneInString(text)
		if n == len(text) && (r >= ' ' && r <= '~' || r >= 0x4e00 && r <= 0x9fff) {
			if gid, ok := s.font.Face().NominalGlyph(r); ok && gid != 0 && gid <= 0xffff {
				x, _ := s.font.GlyphAdvanceForDirection(gid, harfbuzz.LeftToRight)
				return Glyph{ID: uint16(gid), XAdvance: x, Text: text}, true
			}
		}
	}
	return Glyph{}, false
}

// Shape shapes the string for a given direction, script, and language.
func (s Shaper) Shape(text string, ppem uint16, direction Direction, script Script, lang string, features string, variations string) []Glyph {
	if glyph, ok := s.SimpleGlyph(text, direction, script, features, variations); ok {
		return []Glyph{glyph}
	}
	buf := s.acquireBuffer()
	defer s.releaseBuffer(buf)
	buf.Clear()
	rtext := []rune(text)
	buf.AddRunes(rtext, 0, -1)
	buf.ClusterLevel = harfbuzz.MonotoneCharacters
	buf.Props.Direction = harfbuzz.Direction(direction)
	buf.Props.Script = language.Script(script)
	buf.Props.Language = language.NewLanguage(lang)
	buf.GuessSegmentProperties()               // only sets direction, script, and language if unset
	direction = Direction(buf.Props.Direction) // direction may have been overridden
	face := s.font
	if s.fullFont != nil && (features != "" || variations != "" || !horizontalHan(text, direction, script)) {
		face = s.fullFont()
	}
	buf.Shape(face, parseFeatures(features))

	// runeMap 将 HarfBuzz 的字素簇（rune 下标）转换为原字符串的字节下标。
	// 每个 rune 恰好占一个字节时（ASCII 或非法 UTF-8 字节）下标相同，无需映射。
	var runeMap []int
	if len(rtext) != len(text) {
		runeMap = make([]int, len(rtext)+1)
		j := 0
		for i := range text {
			runeMap[j] = i
			j++
		}
		runeMap[len(rtext)] = len(text)
	}

	glyphs := make([]Glyph, len(buf.Info))
	for i := 0; i < len(buf.Info); i++ {
		info := buf.Info[i]
		start := info.Cluster
		if len(rtext) < start {
			continue // should not happen
		}

		position := buf.Pos[i]
		glyphs[i].ID = uint16(info.Glyph)
		if runeMap == nil {
			glyphs[i].Cluster = uint32(start)
		} else {
			glyphs[i].Cluster = uint32(runeMap[start])
		}
		glyphs[i].XAdvance = int32(position.XAdvance)
		glyphs[i].YAdvance = int32(position.YAdvance)
		glyphs[i].XOffset = int32(position.XOffset)
		glyphs[i].YOffset = int32(position.YOffset)

		end := len(rtext)
		if direction == RightToLeft || direction == BottomToTop {
			if 0 < i {
				end = buf.Info[i-1].Cluster
			}
		} else if i+1 < len(buf.Info) {
			end = buf.Info[i+1].Cluster
		}
		if end < start || len(rtext) < end {
			continue // should not happen
		}
		// 直接引用输入字符串，避免为每个字形分配一个子串。
		byteStart, byteEnd := start, end
		if runeMap != nil {
			byteStart, byteEnd = runeMap[start], runeMap[end]
		}
		glyphs[i].Text = text[byteStart:byteEnd]
	}
	return glyphs
}

func parseFeatures(input string) []harfbuzz.Feature {
	if input == "" {
		return nil
	}

	features := []harfbuzz.Feature{}
	for _, part := range strings.Split(input, ",") {
		if part == "" {
			continue
		}

		feature, err := harfbuzz.ParseFeature(part)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error parsing feature '%s': %v\n", part, err)
			continue
		}

		features = append(features, feature)
	}

	return features
}

func LookupScript(r rune) Script {
	return Script(language.LookupScript(r))
}

// Direction is the text direction.
type Direction int

// see Direction
const (
	DirectionInvalid Direction = 0
	LeftToRight                = Direction(harfbuzz.LeftToRight)
	RightToLeft                = Direction(harfbuzz.RightToLeft)
	TopToBottom                = Direction(harfbuzz.TopToBottom)
	BottomToTop                = Direction(harfbuzz.BottomToTop)
)

//go:generate stringer -type Script

// Script is the script.
type Script uint32

// see Script
const (
	ScriptInvalid   Script = 0
	ScriptCommon           = Script(language.Common)
	ScriptInherited        = Script(language.Inherited)
	ScriptUnknown          = Script(language.Unknown)

	Arabic     = Script(language.Arabic)
	Armenian   = Script(language.Armenian)
	Bengali    = Script(language.Bengali)
	Cyrillic   = Script(language.Cyrillic)
	Devanagari = Script(language.Devanagari)
	Georgian   = Script(language.Georgian)
	Greek      = Script(language.Greek)
	Gujarati   = Script(language.Gujarati)
	Gurmukhi   = Script(language.Gurmukhi)
	Hangul     = Script(language.Hangul)
	Han        = Script(language.Han)
	Hebrew     = Script(language.Hebrew)
	Hiragana   = Script(language.Hiragana)
	Kannada    = Script(language.Kannada)
	Katakana   = Script(language.Katakana)
	Lao        = Script(language.Lao)
	Latin      = Script(language.Latin)
	Malayalam  = Script(language.Malayalam)
	Oriya      = Script(language.Oriya)
	Tamil      = Script(language.Tamil)
	Telugu     = Script(language.Telugu)
	Thai       = Script(language.Thai)

	Tibetan = Script(language.Tibetan)

	Bopomofo          = Script(language.Bopomofo)
	Braille           = Script(language.Braille)
	CanadianSyllabics = Script(language.Canadian_Aboriginal)
	Cherokee          = Script(language.Cherokee)
	Ethiopic          = Script(language.Ethiopic)
	Khmer             = Script(language.Khmer)
	Mongolian         = Script(language.Mongolian)
	Myanmar           = Script(language.Myanmar)
	Ogham             = Script(language.Ogham)
	Runic             = Script(language.Runic)
	Sinhala           = Script(language.Sinhala)
	Syriac            = Script(language.Syriac)
	Thaana            = Script(language.Thaana)
	Yi                = Script(language.Yi)

	Deseret   = Script(language.Deseret)
	Gothic    = Script(language.Gothic)
	OldItalic = Script(language.Old_Italic)

	Buhid    = Script(language.Buhid)
	Hanunoo  = Script(language.Hanunoo)
	Tagalog  = Script(language.Tagalog)
	Tagbanwa = Script(language.Tagbanwa)

	Cypriot  = Script(language.Cypriot)
	Limbu    = Script(language.Limbu)
	LinearB  = Script(language.Linear_B)
	Osmanya  = Script(language.Osmanya)
	Shavian  = Script(language.Shavian)
	TaiLe    = Script(language.Tai_Le)
	Ugaritic = Script(language.Ugaritic)

	Buginese    = Script(language.Buginese)
	Coptic      = Script(language.Coptic)
	Glagolitic  = Script(language.Glagolitic)
	Kharoshthi  = Script(language.Kharoshthi)
	NewTaiLue   = Script(language.New_Tai_Lue)
	OldPersian  = Script(language.Old_Persian)
	SylotiNagri = Script(language.Syloti_Nagri)
	Tifinagh    = Script(language.Tifinagh)

	Balinese   = Script(language.Balinese)
	Cuneiform  = Script(language.Cuneiform)
	Nko        = Script(language.Nko)
	PhagsPa    = Script(language.Phags_Pa)
	Phoenician = Script(language.Phoenician)

	Carian     = Script(language.Carian)
	Cham       = Script(language.Cham)
	KayahLi    = Script(language.Kayah_Li)
	Lepcha     = Script(language.Lepcha)
	Lycian     = Script(language.Lycian)
	Lydian     = Script(language.Lydian)
	OlChiki    = Script(language.Ol_Chiki)
	Rejang     = Script(language.Rejang)
	Saurashtra = Script(language.Saurashtra)
	Sundanese  = Script(language.Sundanese)
	Vai        = Script(language.Vai)

	Avestan               = Script(language.Avestan)
	Bamum                 = Script(language.Bamum)
	EgyptianHieroglyphs   = Script(language.Egyptian_Hieroglyphs)
	ImperialAramaic       = Script(language.Imperial_Aramaic)
	InscriptionalPahlavi  = Script(language.Inscriptional_Pahlavi)
	InscriptionalParthian = Script(language.Inscriptional_Parthian)
	Javanese              = Script(language.Javanese)
	Kaithi                = Script(language.Kaithi)
	Lisu                  = Script(language.Lisu)
	MeeteiMayek           = Script(language.Meetei_Mayek)
	OldSouthArabian       = Script(language.Old_South_Arabian)
	OldTurkic             = Script(language.Old_Turkic)
	Samaritan             = Script(language.Samaritan)
	TaiTham               = Script(language.Tai_Tham)
	TaiViet               = Script(language.Tai_Viet)

	Batak   = Script(language.Batak)
	Brahmi  = Script(language.Brahmi)
	Mandaic = Script(language.Mandaic)

	Chakma              = Script(language.Chakma)
	MeroiticCursive     = Script(language.Meroitic_Cursive)
	MeroiticHieroglyphs = Script(language.Meroitic_Hieroglyphs)
	Miao                = Script(language.Miao)
	Sharada             = Script(language.Sharada)
	SoraSompeng         = Script(language.Sora_Sompeng)
	Takri               = Script(language.Takri)

	BassaVah          = Script(language.Bassa_Vah)
	CaucasianAlbanian = Script(language.Caucasian_Albanian)
	Duployan          = Script(language.Duployan)
	Elbasan           = Script(language.Elbasan)
	Grantha           = Script(language.Grantha)
	Khojki            = Script(language.Khojki)
	Khudawadi         = Script(language.Khudawadi)
	LinearA           = Script(language.Linear_A)
	Mahajani          = Script(language.Mahajani)
	Manichaean        = Script(language.Manichaean)
	MendeKikakui      = Script(language.Mende_Kikakui)
	Modi              = Script(language.Modi)
	Mro               = Script(language.Mro)
	Nabataean         = Script(language.Nabataean)
	OldNorthArabian   = Script(language.Old_North_Arabian)
	OldPermic         = Script(language.Old_Permic)
	PahawhHmong       = Script(language.Pahawh_Hmong)
	Palmyrene         = Script(language.Palmyrene)
	PauCinHau         = Script(language.Pau_Cin_Hau)
	PsalterPahlavi    = Script(language.Psalter_Pahlavi)
	Siddham           = Script(language.Siddham)
	Tirhuta           = Script(language.Tirhuta)
	WarangCiti        = Script(language.Warang_Citi)

	Adlam     = Script(language.Adlam)
	Bhaiksuki = Script(language.Bhaiksuki)
	Marchen   = Script(language.Marchen)
	Osage     = Script(language.Osage)
	Tangut    = Script(language.Tangut)
	Newa      = Script(language.Newa)

	MasaramGondi    = Script(language.Masaram_Gondi)
	Nushu           = Script(language.Nushu)
	Soyombo         = Script(language.Soyombo)
	ZanabazarSquare = Script(language.Zanabazar_Square)

	Dogra          = Script(language.Dogra)
	GunjalaGondi   = Script(language.Gunjala_Gondi)
	HanifiRohingya = Script(language.Hanifi_Rohingya)
	Makasar        = Script(language.Makasar)
	Medefaidrin    = Script(language.Medefaidrin)
	OldSogdian     = Script(language.Old_Sogdian)
	Sogdian        = Script(language.Sogdian)

	Elymaic              = Script(language.Elymaic)
	Nandinagari          = Script(language.Nandinagari)
	NyiakengPuachueHmong = Script(language.Nyiakeng_Puachue_Hmong)
	Wancho               = Script(language.Wancho)

	Chorasmian        = Script(language.Chorasmian)
	DivesAkuru        = Script(language.Dives_Akuru)
	KhitanSmallScript = Script(language.Khitan_Small_Script)
	Yezidi            = Script(language.Yezidi)
)
