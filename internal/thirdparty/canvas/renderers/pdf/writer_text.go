package pdf

import (
	"fmt"
	"strconv"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/canvas/text"
	ctext "github.com/zc310/ofd/internal/thirdparty/canvas/text"
)

// SetFont sets the font.
func (w *pdfPageWriter) SetFont(font *canvas.Font, size float64, direction ctext.Direction) {
	if !w.inTextObject {
		panic("must be in text object")
	}
	vertical := direction == ctext.TopToBottom || direction == ctext.BottomToTop
	var ref pdfRef
	if w.pdf.externalFont(font) && !w.pdf.fontIsCJK(font) && !vertical {
		ref = w.pdf.getOtherFont(font, false, 0)
	} else {
		ref = w.pdf.getFont(font, vertical)
	}
	if font != w.font || w.fontSize != size || w.fontDirection != direction || ref != w.fontRef {
		w.font, w.fontSize, w.fontDirection = font, size, direction
		w.setFontRef(ref)
	}
}

func (w *pdfPageWriter) setFontRef(ref pdfRef) {
	w.fontRef = ref
	// 资源名属于页面或 Form，文字裁剪的 q/Q 只恢复图形状态。
	name, ok := w.fontNames[ref]
	if !ok {
		fonts, _ := w.resources["Font"].(pdfDict)
		if fonts == nil {
			fonts = pdfDict{}
			w.resources["Font"] = fonts
			w.fontNames = make(map[pdfRef]pdfName)
		}
		name = pdfName("F" + strconv.Itoa(len(w.fontNames)))
		w.fontNames[ref] = name
		fonts[name] = ref
	}
	_, _ = w.WriteString(" /")
	_, _ = w.WriteString(string(name))
	w.writeTextOperator("Tf", w.fontSize)
}

// writeTextOperator 直接写入十进制操作数，逐项复用格式化缓冲区。
func (w *pdfPageWriter) writeTextOperator(op string, values ...float64) {
	var scratch [32]byte
	for _, value := range values {
		_ = w.WriteByte(' ')
		_, _ = w.Write(dec(value).format(scratch[:0]))
	}
	_ = w.WriteByte(' ')
	_, _ = w.WriteString(op)
}

// SetTextPosition sets the text position.
func (w *pdfPageWriter) SetTextPosition(m canvas.Matrix) {
	if !w.inTextObject {
		panic("must be in text object")
	}
	if m.Equals(w.textPosition) {
		return
	}

	if canvas.Equal(m[0][0], w.textPosition[0][0]) && canvas.Equal(m[0][1], w.textPosition[0][1]) && canvas.Equal(m[1][0], w.textPosition[1][0]) && canvas.Equal(m[1][1], w.textPosition[1][1]) {
		d := w.textPosition.Inv().Dot(canvas.Point{X: m[0][2], Y: m[1][2]})
		w.writeTextOperator("Td", d.X, d.Y)
	} else {
		w.writeTextOperator("Tm", m[0][0], m[1][0], m[0][1], m[1][1], m[0][2], m[1][2])
	}
	w.textPosition = m
}

// SetTextRenderMode sets the text rendering mode.
func (w *pdfPageWriter) SetTextRenderMode(mode int) {
	if !w.inTextObject {
		panic("must be in text object")
	}
	if w.textRenderMode != mode {
		_, _ = fmt.Fprintf(w, " %d Tr", mode)
		w.textRenderMode = mode
	}
}

// SetTextCharSpace sets the text character spacing.
func (w *pdfPageWriter) SetTextCharSpace(space float64) {
	if !w.inTextObject {
		panic("must be in text object")
	}
	if !canvas.Equal(w.textCharSpace, space) {
		w.writeTextOperator("Tc", space)
		w.textCharSpace = space
	}
}

// StartTextObject starts a text object.
func (w *pdfPageWriter) StartTextObject() {
	if w.inTextObject {
		panic("already in text object")
	}
	_, _ = w.WriteString(" BT")
	w.textPosition = canvas.Identity
	w.inTextObject = true
}

// EndTextObject ends a text object.
func (w *pdfPageWriter) EndTextObject() {
	if !w.inTextObject {
		panic("must be in text object")
	}
	_, _ = w.WriteString(" ET")
	w.inTextObject = false
}

// appendPDFTextByte 转义 PDF 字面字符串中的控制字符和定界符。
func appendPDFTextByte(dst []byte, c byte) []byte {
	switch c {
	case '\n':
		return append(dst, '\\', 'n')
	case '\r':
		return append(dst, '\\', 'r')
	case '\t':
		return append(dst, '\\', 't')
	case '\b':
		return append(dst, '\\', 'b')
	case '\f':
		return append(dst, '\\', 'f')
	case '\\', '(', ')':
		return append(dst, '\\', c)
	default:
		return append(dst, c)
	}
}

// writeInt 直接写入十进制整数，避免 fmt 格式化。
func (w *pdfPageWriter) writeInt(v int) {
	var buf [20]byte
	_, _ = w.Write(strconv.AppendInt(buf[:0], int64(v), 10))
}

// WriteText writes text using a writing mode and a list of strings and inter-character distance modifiers (ints or float64s).
func (w *pdfPageWriter) WriteText(mode canvas.WritingMode, TJ ...interface{}) {
	if !w.inTextObject {
		panic("must be in text object")
	}
	if len(TJ) == 0 || w.font == nil {
		return
	}

	first := true
	write := func(glyphs []ctext.Glyph) {
		if w.pdf.externalFont(w.font) {
			vertical := w.fontDirection == ctext.TopToBottom || w.fontDirection == ctext.BottomToTop
			buf := w.pdf.textBuf[:0]
			flush := func() {
				if len(buf) == 0 {
					return
				}
				if first {
					w.WriteByte('(')
					first = false
				} else {
					w.WriteString(" (")
				}
				_, _ = w.Write(buf)
				w.WriteByte(')')
				buf = buf[:0]
			}
			for _, glyph := range glyphs {
				ref, code, _, simple := w.pdf.externalGlyph(w.font, vertical, glyph.ID, glyph.Text)
				if ref != w.fontRef {
					flush()
					w.WriteString("]TJ")
					w.setFontRef(ref)
					w.WriteByte('[')
					first = true
				}
				if !simple {
					buf = appendPDFTextByte(buf, byte(code>>8))
				}
				buf = appendPDFTextByte(buf, byte(code))
			}
			flush()
			if cap(buf) <= 64<<10 {
				w.pdf.textBuf = buf
			} else {
				w.pdf.textBuf = nil
			}
			return
		}
		if first {
			w.WriteByte('(')
			first = false
		} else {
			w.WriteString(" (")
		}
		buf := w.pdf.textBuf[:0]
		subset := w.pdf.fontSubset[w.font]
		if subset == nil {
			form := norm.NFC
			for _, glyph := range glyphs {
				s := form.String(glyph.Text) // split ligatures into separate characters
				for _, b := range s {
					c, ok := charmap.Windows1252.EncodeRune(b)
					if !ok && text.IsSpace(glyph.Text) {
						c = ' ' // convert all whitespace characters to a regular space
					}
					buf = appendPDFTextByte(buf, c)
				}
			}
		} else {
			for _, glyph := range glyphs {
				glyphID := subset.Get(glyph.ID, glyph.Text)
				buf = appendPDFTextByte(buf, byte((glyphID&0xff00)>>8))
				buf = appendPDFTextByte(buf, byte(glyphID&0x00ff))
			}
		}
		_, _ = w.Write(buf)
		// 仅保留小缓冲区，避免一次超长文字让文档持续占用大块内存。
		if cap(buf) <= 64<<10 {
			w.pdf.textBuf = buf
		} else {
			w.pdf.textBuf = nil
		}
		w.WriteByte(')')
	}
	writeString := func(s string) {
		rs := []rune(s)
		glyphs := make([]ctext.Glyph, len(rs))
		for i, r := range rs {
			glyphs[i].ID = w.font.SFNT.GlyphIndex(r)
			glyphs[i].Text = string(r)
		}
		write(glyphs)
	}

	position := w.textPosition
	if glyphs, ok := TJ[0].([]ctext.Glyph); ok && 0 < len(glyphs) && mode != canvas.HorizontalTB && !glyphs[0].Vertical {
		glyphRotation, glyphOffset := glyphs[0].Rotation(), glyphs[0].YOffset-int32(glyphs[0].SFNT.Head.UnitsPerEm/2)
		if glyphRotation != ctext.NoRotation || glyphOffset != 0 {
			w.SetTextPosition(position.Rotate(float64(glyphRotation)).Translate(0.0, glyphs[0].Size/float64(glyphs[0].SFNT.Head.UnitsPerEm)*mmPerPt*float64(glyphOffset)))
		}
	}

	f := 1000.0 / float64(w.font.SFNT.Head.UnitsPerEm)
	w.WriteByte('[')
	for _, tj := range TJ {
		switch val := tj.(type) {
		case []ctext.Glyph:
			i := 0
			for j, glyph := range val {
				if mode == canvas.HorizontalTB || !glyph.Vertical {
					var origXAdvance int32
					if w.pdf.externalFont(w.font) {
						vertical := w.fontDirection == ctext.TopToBottom || w.fontDirection == ctext.BottomToTop
						_, _, advance, _ := w.pdf.externalGlyph(w.font, vertical, glyph.ID, glyph.Text)
						origXAdvance = int32(advance)
					} else {
						origXAdvance = int32(w.font.GlyphAdvance(glyph.ID))
					}
					if glyph.XAdvance != origXAdvance {
						write(val[i : j+1])
						w.WriteByte(' ')
						w.writeInt(-int(f*float64(glyph.XAdvance-origXAdvance) + 0.5))
						i = j + 1
					}
				} else {
					origYAdvance := -int32(w.font.SFNT.GlyphVerticalAdvance(glyph.ID))
					if glyph.YAdvance != origYAdvance {
						write(val[i : j+1])
						w.WriteByte(' ')
						w.writeInt(-int(f*float64(glyph.YAdvance-origYAdvance) + 0.5))
						i = j + 1
					}
				}
			}
			write(val[i:])
		case string:
			i := 0
			if mode == canvas.HorizontalTB {
				var rPrev rune
				for j, r := range val {
					if i < j {
						kern := w.font.SFNT.Kerning(w.font.SFNT.GlyphIndex(rPrev), w.font.SFNT.GlyphIndex(r))
						if kern != 0 {
							writeString(val[i:j])
							w.WriteByte(' ')
							w.writeInt(-int(f*float64(kern) + 0.5))
							i = j
						}
					}
					rPrev = r
				}
			}
			writeString(val[i:])
		case float64:
			w.WriteByte(' ')
			w.writeInt(-int(val*1000.0/w.fontSize + 0.5))
		case int:
			w.WriteByte(' ')
			w.writeInt(-int(float64(val)*1000.0/w.fontSize + 0.5))
		}
	}
	w.WriteString("]TJ")
}
