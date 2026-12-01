package svg

import (
	"bytes"
	"image/color"
	"math"
	"strconv"

	"github.com/tdewolff/minify/v2"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

////////////////////////////////////////////////////////////////

// splitAlpha splits an alpha premultiplied color into an opaque color and an opacity in [0,1].
// SVG 1.1 has no rgba() color notation, translucent paints must be written as an opaque color
// with the alpha in a separate fill-opacity/stroke-opacity/stop-opacity property. Renderers that
// implement SVG 1.1 instead of CSS Color 4 discard an rgba() value and fall back to black.
func splitAlpha(col color.RGBA) (canvas.CSSColor, float64) {
	if col.A == 255 {
		return canvas.CSSColor(col), 1.0
	}
	nrgba := color.NRGBAModel.Convert(col).(color.NRGBA)
	return canvas.CSSColor{R: nrgba.R, G: nrgba.G, B: nrgba.B, A: 255}, float64(col.A) / 255.0
}

// appendNum 按 num.String 的语义格式化 f 并追加到 b。
func appendNum(b []byte, f float64) []byte {
	var tmp [32]byte
	n := strconv.AppendFloat(tmp[:0], f, 'g', canvas.Precision, 64)
	if num(math.MaxInt32) < num(f) || num(f) < num(math.MinInt32) {
		if !bytes.ContainsAny(n, ".eE") {
			n = append(n, '.', '0')
		}
	}
	return append(b, minify.Number(n, canvas.Precision)...)
}

// appendDec 按 dec.String 的语义格式化 f 并追加到 b。
func appendDec(b []byte, f float64) []byte {
	var tmp [32]byte
	n := strconv.AppendFloat(tmp[:0], f, 'f', canvas.Precision, 64)
	n = minify.Decimal(n, canvas.Precision)
	if dec(math.MaxInt32) < dec(f) || dec(f) < dec(math.MinInt32) {
		if bytes.IndexByte(n, '.') == -1 {
			n = append(n, '.', '0')
		}
	}
	return append(b, n...)
}

// writeNum 写出 f，不创建中间字符串。
func (r *SVG) writeNum(f float64) {
	r.scratch = appendNum(r.scratch[:0], f)
	_, _ = r.w.Write(r.scratch)
}

// writeDec 写出 f，不创建中间字符串。
func (r *SVG) writeDec(f float64) {
	r.scratch = appendDec(r.scratch[:0], f)
	_, _ = r.w.Write(r.scratch)
}

type num float64

func (f num) String() string {
	// 常规坐标远短于 32 字节，使用栈上缓冲区避免为每个数字单独分配切片。
	var buf [32]byte
	return string(appendNum(buf[:0], float64(f)))
}

type dec float64

func (f dec) String() string {
	var buf [32]byte
	return string(appendDec(buf[:0], float64(f)))
}
