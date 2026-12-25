package svg

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/klauspost/compress/gzip"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
	ctext "github.com/zc310/ofd/internal/thirdparty/canvas/text"
	"github.com/zc310/ofd/internal/thirdparty/font"
)

type Options struct {
	Compression int
	EmbedFonts  bool
	SubsetFonts bool
	SizeUnits   string
	cimage.ImageEncoding
}

var DefaultOptions = Options{
	EmbedFonts:    true,
	SubsetFonts:   false, // TODO: enable when properly handling GPOS and GSUB tables
	SizeUnits:     "mm",
	ImageEncoding: cimage.Lossless,
}

// SVG is a scalable vector graphics renderer.
type SVG struct {
	w             io.Writer
	width, height float64
	fonts         map[*canvas.Font]bool
	fontSubset    map[*canvas.Font]*canvas.FontSubsetter
	maskID        int
	clipID        int
	defs          map[any][2]string
	classes       []string
	customStyle   string
	opts          *Options
	scratch       []byte
	pathScratch   canvas.Path
	// Consecutive paths and text often share a page-space clip.
	clipCachePath []float64
	clipCacheID   string
	images        map[embeddedJPEGKey]string
	lastJPEG      *cimage.Image
	lastJPEGID    string
}

// New returns a scalable vector graphics (SVG) renderer.
func New(w io.Writer, width, height float64, opts *Options) *SVG {
	if opts == nil {
		defaultOptions := DefaultOptions
		opts = &defaultOptions
	}

	if opts.Compression != 0 {
		if opts.Compression < gzip.HuffmanOnly || gzip.BestCompression < opts.Compression {
			opts.Compression = -1
		}
		w, _ = gzip.NewWriterLevel(w, opts.Compression)
	}

	fmt.Fprintf(w, `<svg version="1.1" width="%v%s" height="%v%s" viewBox="0 0 %v %v" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">`, dec(width), opts.SizeUnits, dec(height), opts.SizeUnits, dec(width), dec(height))
	return &SVG{
		w:          w,
		width:      width,
		height:     height,
		fonts:      map[*canvas.Font]bool{},
		fontSubset: map[*canvas.Font]*canvas.FontSubsetter{},
		defs:       map[any][2]string{},
		opts:       opts,
	}
}

// Close finished and closes the SVG.
func (r *SVG) Close() error {
	if 0 < len(r.defs) {
		for _, v := range r.defs {
			fmt.Fprintf(r.w, "<defs>%s</defs>", v[1])
		}
	}
	if r.customStyle != "" || r.opts.EmbedFonts && 0 < len(r.fonts) {
		fmt.Fprintf(r.w, "<style>")
		if r.customStyle != "" {
			fmt.Fprintf(r.w, "%s\n", html.EscapeString(r.customStyle))
		}
		if r.opts.EmbedFonts && 0 < len(r.fonts) {
			for f := range r.fonts {
				sfnt := f.SFNT
				if r.opts.SubsetFonts {
					glyphIDs := r.fontSubset[f].List()
					sfntSubset, err := sfnt.Subset(glyphIDs, font.SubsetOptions{Tables: font.KeepMinTables})
					if err == nil {
						//	// TODO: report error?
						sfnt = sfntSubset
					}
				}
				fontProgram := sfnt.Write()

				fmt.Fprintf(r.w, "\n@font-face{font-family:'%s'", f.Name())
				if f.Style().Weight() != canvas.FontRegular {
					fmt.Fprintf(r.w, ";font-weight:%d", f.Style().CSS())
				}
				if f.Style().Italic() {
					fmt.Fprintf(r.w, ";font-style:italic")
				}
				fmt.Fprintf(r.w, ";src:url('data:type/opentype;base64,")
				encoder := base64.NewEncoder(base64.StdEncoding, r.w)
				encoder.Write(fontProgram)
				encoder.Close()
				fmt.Fprintf(r.w, "');}")
			}
		}
		fmt.Fprintf(r.w, "\n</style>")
	}
	_, err := fmt.Fprintf(r.w, "</svg>")
	if r.opts.Compression != 0 {
		r.w.(*gzip.Writer).Close() // does not close underlying writer
	}
	return err
}

func (r *SVG) writeClasses(w io.Writer) {
	if len(r.classes) != 0 {
		_, _ = io.WriteString(w, `" class="`)
		_, _ = io.WriteString(w, strings.Join(r.classes, " "))
	}
}

// SetClass sets the classes to be assigned to drawn objects.
func (r *SVG) SetClass(classes ...string) {
	r.classes = classes
}

// AddClass adds a class to the class list.
func (r *SVG) AddClass(class string) {
	if class == "" {
		return
	}
	for _, c := range r.classes {
		if c == class {
			return
		}
	}
	r.classes = append(r.classes, class)
}

// RemoveClass removes a class from the class list.
func (r *SVG) RemoveClass(class string) {
	for i, c := range r.classes {
		if c == class {
			r.classes = append(r.classes[:i], r.classes[i+1:]...)
			return
		}
	}
}

// SetImageEncoding sets the image encoding to Loss or Lossless.
func (r *SVG) SetImageEncoding(enc cimage.ImageEncoding) {
	r.opts.ImageEncoding = enc
}

// SetCustomStyle defines a custom CSS code to add in the SVG
func (r *SVG) SetCustomStyle(style string) {
	r.customStyle = style
}

// Size returns the size of the canvas in millimeters.
func (r *SVG) Size() (float64, float64) {
	return r.width, r.height
}

// RenderPath renders a path to the canvas using a style and a transformation matrix.
func (r *SVG) RenderPath(path *canvas.Path, style canvas.Style, m canvas.Matrix) {
	fillPaint, fillOpacity := r.writePaint(style.Fill, m)
	strokePaint, strokeOpacity := r.writePaint(style.Stroke, m)

	pageMatrix := canvas.Identity.ReflectYAbout(r.height / 2.0).Mul(m)
	_, _ = io.WriteString(r.w, `<path d="`)
	r.writePathData(path.CopyTo(&r.pathScratch).Transform(pageMatrix))

	strokeUnsupported := false
	if arcs, ok := style.StrokeJoiner.(canvas.ArcsJoiner); ok && math.IsNaN(arcs.Limit) {
		strokeUnsupported = true
	} else if miter, ok := style.StrokeJoiner.(canvas.MiterJoiner); ok {
		if math.IsNaN(miter.Limit) {
			strokeUnsupported = true
		} else if _, ok := miter.GapJoiner.(canvas.BevelJoiner); !ok {
			strokeUnsupported = true
		}
	}
	if !strokeUnsupported {
		if m.IsSimilarity() {
			scale := math.Sqrt(math.Abs(m.Det()))
			style.StrokeWidth *= scale
			style.DashOffset, style.Dashes = canvas.ScaleDash(style.StrokeWidth, style.DashOffset, style.Dashes)
		} else {
			strokeUnsupported = true
		}
	}

	if !style.HasStroke() {
		if style.HasFill() {
			if !style.Fill.IsColor() || style.Fill.Color != canvas.Black {
				_, _ = io.WriteString(r.w, `" fill="`)
				_, _ = io.WriteString(r.w, fillPaint)
				if fillOpacity != 1.0 {
					_, _ = io.WriteString(r.w, `" fill-opacity="`)
					r.writeDec(fillOpacity)
				}
			}
			if style.FillRule == canvas.EvenOdd {
				_, _ = io.WriteString(r.w, `" fill-rule="evenodd`)
			}
		} else {
			_, _ = io.WriteString(r.w, `" fill="none`)
		}
	} else {
		b := &strings.Builder{}
		if style.HasFill() {
			if !style.Fill.IsColor() || style.Fill.Color != canvas.Black {
				b.WriteString(";fill:")
				b.WriteString(fillPaint)
				if fillOpacity != 1.0 {
					b.WriteString(";fill-opacity:")
					var buf [32]byte
					b.Write(appendDec(buf[:0], fillOpacity))
				}
			}
			if style.FillRule == canvas.EvenOdd {
				b.WriteString(";fill-rule:evenodd")
			}
		} else {
			b.WriteString(";fill:none")
		}
		if style.HasStroke() && !strokeUnsupported {
			b.WriteString(";stroke:")
			b.WriteString(strokePaint)
			if strokeOpacity != 1.0 {
				b.WriteString(";stroke-opacity:")
				var buf [32]byte
				b.Write(appendDec(buf[:0], strokeOpacity))
			}
			if style.StrokeWidth != 1.0 {
				b.WriteString(";stroke-width:")
				var buf [32]byte
				b.Write(appendDec(buf[:0], style.StrokeWidth))
			}
			if _, ok := style.StrokeCapper.(canvas.RoundCapper); ok {
				b.WriteString(";stroke-linecap:round")
			} else if _, ok := style.StrokeCapper.(canvas.SquareCapper); ok {
				b.WriteString(";stroke-linecap:square")
			} else if _, ok := style.StrokeCapper.(canvas.ButtCapper); !ok {
				panic("SVG: line cap not support")
			}
			if _, ok := style.StrokeJoiner.(canvas.BevelJoiner); ok {
				b.WriteString(";stroke-linejoin:bevel")
			} else if _, ok := style.StrokeJoiner.(canvas.RoundJoiner); ok {
				b.WriteString(";stroke-linejoin:round")
			} else if arcs, ok := style.StrokeJoiner.(canvas.ArcsJoiner); ok && !math.IsNaN(arcs.Limit) {
				b.WriteString(";stroke-linejoin:arcs")
				if !canvas.Equal(arcs.Limit, 4.0) {
					b.WriteString(";stroke-miterlimit:")
					var buf [32]byte
					b.Write(appendDec(buf[:0], arcs.Limit))
				}
			} else if miter, ok := style.StrokeJoiner.(canvas.MiterJoiner); ok && !math.IsNaN(miter.Limit) {
				// a miter line join is the default
				if !canvas.Equal(miter.Limit, 4.0) {
					b.WriteString(";stroke-miterlimit:")
					var buf [32]byte
					b.Write(appendDec(buf[:0], miter.Limit))
				}
			} else {
				panic("SVG: line join not support")
			}

			if style.IsDashed() {
				b.WriteString(";stroke-dasharray:")
				var buf [32]byte
				b.Write(appendDec(buf[:0], style.Dashes[0]))
				for _, dash := range style.Dashes[1:] {
					b.WriteString(" ")
					b.Write(appendDec(buf[:0], dash))
				}
				if style.DashOffset != 0.0 {
					b.WriteString(";stroke-dashoffset:")
					b.Write(appendDec(buf[:0], style.DashOffset))
				}
			}
		}
		if 0 < b.Len() {
			_, _ = io.WriteString(r.w, `" style="`)
			_, _ = io.WriteString(r.w, b.String()[1:])
		}
	}
	r.writeClasses(r.w)
	_, _ = io.WriteString(r.w, `"/>`)

	if style.HasStroke() && strokeUnsupported {
		// stroke settings unsupported by SVG, draw stroke explicitly
		stroke := path
		if style.IsDashed() {
			stroke = stroke.Dash(style.DashOffset, style.Dashes...)
		}
		stroke = stroke.Stroke(style.StrokeWidth, style.StrokeCapper, style.StrokeJoiner, canvas.Tolerance)
		_, _ = io.WriteString(r.w, `<path d="`)
		r.writePathData(stroke.Transform(pageMatrix))
		if !style.Stroke.IsColor() || style.Stroke.Color != canvas.Black {
			_, _ = io.WriteString(r.w, `" fill="`)
			_, _ = io.WriteString(r.w, strokePaint)
			if strokeOpacity != 1.0 {
				_, _ = io.WriteString(r.w, `" fill-opacity="`)
				r.writeDec(strokeOpacity)
			}
		}
		if style.FillRule == canvas.EvenOdd {
			_, _ = io.WriteString(r.w, `" fill-rule="evenodd`)
		}
		r.writeClasses(r.w)
		_, _ = io.WriteString(r.w, `"/>`)
	}
}

func (r *SVG) writePathData(path *canvas.Path) {
	r.scratch = path.AppendSVG(r.scratch[:0])
	_, _ = r.w.Write(r.scratch)
}

func (r *SVG) writeFontStyle(face, faceMain *canvas.FontFace, rtl bool, fill string, fillOpacity float64) {
	differences := 0
	boldness := face.Style.CSS()
	if face.Style&canvas.FontItalic != faceMain.Style&canvas.FontItalic {
		differences++
	}
	if boldness != faceMain.Style.CSS() {
		differences++
	}
	if (face.Variant == canvas.FontSmallcaps) != (faceMain.Variant == canvas.FontSmallcaps) {
		differences++
	}
	if !face.Fill.Equal(faceMain.Fill) {
		differences++
	}
	if rtl {
		differences++
	}
	if face.Name() != faceMain.Name() || face.Size != faceMain.Size || differences == 3 {
		_, _ = io.WriteString(r.w, `" style="font:`)

		// 首字节是分隔用的空格，写出时去掉。
		buf := r.scratch[:0]
		if face.Style&canvas.FontItalic != faceMain.Style&canvas.FontItalic {
			buf = append(buf, ` italic`...)
		}

		if boldness != faceMain.Style.CSS() {
			buf = append(buf, ' ')
			buf = strconv.AppendInt(buf, int64(boldness), 10)
		}

		if face.Variant == canvas.FontSmallcaps && faceMain.Variant != canvas.FontSmallcaps {
			buf = append(buf, ` small-caps`...)
		} else if face.Variant != canvas.FontSmallcaps && faceMain.Variant == canvas.FontSmallcaps {
			buf = append(buf, ` normal`...)
		}

		buf = append(buf, ' ')
		buf = appendNum(buf, face.Size)
		buf = append(buf, "px "...)
		buf = append(buf, face.Name()...)
		_, _ = r.w.Write(buf[1:])
		r.scratch = buf

		if !face.Fill.Equal(faceMain.Fill) {
			_, _ = io.WriteString(r.w, ";fill:")
			_, _ = io.WriteString(r.w, fill)
			if fillOpacity != 1.0 {
				_, _ = io.WriteString(r.w, ";fill-opacity:")
				r.writeDec(fillOpacity)
			}
		}
		if rtl {
			_, _ = io.WriteString(r.w, `;direction:rtl`)
		}
	} else if differences == 1 && !face.Fill.Equal(faceMain.Fill) {
		_, _ = io.WriteString(r.w, `" fill="`)
		_, _ = io.WriteString(r.w, fill)
		if fillOpacity != 1.0 {
			_, _ = io.WriteString(r.w, `" fill-opacity="`)
			r.writeDec(fillOpacity)
		}
	} else if 0 < differences {
		_, _ = io.WriteString(r.w, `" style="`)
		// 首字节是分隔用的分号，写出时去掉。
		buf := r.scratch[:0]
		if face.Style&canvas.FontItalic != faceMain.Style&canvas.FontItalic {
			buf = append(buf, ";font-style:italic"...)
		}
		if boldness != faceMain.Style.CSS() {
			buf = append(buf, ";font-weight:"...)
			buf = strconv.AppendInt(buf, int64(boldness), 10)
		}
		if face.Variant == canvas.FontSmallcaps && faceMain.Variant != canvas.FontSmallcaps {
			buf = append(buf, ";font-variant:small-caps"...)
		} else if face.Variant != canvas.FontSmallcaps && faceMain.Variant == canvas.FontSmallcaps {
			buf = append(buf, ";font-variant:normal"...)
		}
		if !face.Fill.Equal(faceMain.Fill) {
			buf = append(buf, ";fill:"...)
			buf = append(buf, fill...)
			if fillOpacity != 1.0 {
				buf = append(buf, ";fill-opacity:"...)
				buf = appendDec(buf, fillOpacity)
			}
		}
		if rtl {
			_, _ = io.WriteString(r.w, `;direction:rtl`)
		}
		_, _ = r.w.Write(buf[1:])
		r.scratch = buf
	}
}

// RenderText renders a text object to the canvas using a transformation matrix.
func (r *SVG) RenderText(text *canvas.Text, m canvas.Matrix) {
	if text.Empty() {
		return
	}

	text.RenderDecorationsTo(r, m, 0.0)

	text.WalkSpans(func(x, y float64, span canvas.TextSpan) {
		if !span.IsText() {
			for _, obj := range span.Objects {
				obj.Canvas.RenderViewTo(r, m.Mul(obj.View(x, y, span.Face)))
			}
		}
	})

	faceMain := text.MostCommonFontFace()
	x0, y0 := 0.0, 0.0
	if m.IsTranslation() {
		x0, y0 = m.Pos()
		y0 = r.height - y0
		_, _ = io.WriteString(r.w, `<text x="`)
		r.writeNum(x0)
		_, _ = io.WriteString(r.w, `" y="`)
		r.writeNum(y0)
	} else {
		_, _ = io.WriteString(r.w, `<text transform="`)
		_, _ = io.WriteString(r.w, m.ToSVG(r.height))
	}
	_, _ = io.WriteString(r.w, `" style="font:`)
	if faceMain.Style&canvas.FontItalic != 0 {
		_, _ = io.WriteString(r.w, ` italic`)
	}
	if boldness := faceMain.Style.CSS(); boldness != 400 {
		_, _ = io.WriteString(r.w, " ")
		_, _ = io.WriteString(r.w, strconv.Itoa(boldness))
	}
	if faceMain.Variant == canvas.FontSmallcaps {
		_, _ = io.WriteString(r.w, ` small-caps`)
	}
	_, _ = io.WriteString(r.w, " ")
	r.writeNum(faceMain.Size)
	_, _ = io.WriteString(r.w, "px ")
	_, _ = io.WriteString(r.w, faceMain.Name())
	if !faceMain.Fill.IsColor() || faceMain.Fill.Color != canvas.Black {
		fill, fillOpacity := r.writePaint(faceMain.Fill, m)
		_, _ = io.WriteString(r.w, ";fill:")
		_, _ = io.WriteString(r.w, fill)
		if fillOpacity != 1.0 {
			_, _ = io.WriteString(r.w, ";fill-opacity:")
			r.writeDec(fillOpacity)
		}
	}
	if text.WritingMode != canvas.HorizontalTB {
		if text.WritingMode == canvas.VerticalLR {
			_, _ = io.WriteString(r.w, `;writing-mode:vertical-lr`)
		} else if text.WritingMode == canvas.VerticalRL {
			_, _ = io.WriteString(r.w, `;writing-mode:vertical-rl`)
		}
		if text.TextOrientation == canvas.Upright {
			_, _ = io.WriteString(r.w, `;text-orientation:upright`)
		}
	}
	r.writeClasses(r.w)
	// SVG collapses whitespace by default; text such as code blocks that relies on
	// leading or repeated spaces must preserve it.
	_, _ = io.WriteString(r.w, `" xml:space="preserve">`)

	text.WalkSpans(func(x, y float64, span canvas.TextSpan) {
		if span.IsText() {
			if ok, _ := r.fonts[span.Face.Font]; !ok {
				r.fonts[span.Face.Font] = true
				r.fontSubset[span.Face.Font] = canvas.NewFontSubsetter()
			}

			subset := r.fontSubset[span.Face.Font]
			for _, r := range span.Text {
				glyphID := span.Face.Font.SFNT.GlyphIndex(r)
				_ = subset.Get(glyphID) // register usage of glyph for subsetting
			}

			x += x0
			y = y0 - y
			if span.Direction == ctext.RightToLeft {
				x += span.Width
			}
			fill, fillOpacity := r.writePaint(span.Face.Fill, m)
			_, _ = io.WriteString(r.w, `<tspan x="`)
			r.writeNum(x)
			_, _ = io.WriteString(r.w, `" y="`)
			r.writeNum(y)
			r.writeFontStyle(span.Face, faceMain, span.Direction == ctext.RightToLeft, fill, fillOpacity)
			r.writeClasses(r.w)
			_, _ = io.WriteString(r.w, `">`)
			xml.EscapeText(r.w, []byte(span.Text))
			_, _ = io.WriteString(r.w, `</tspan>`)
		}
	})
	_, _ = io.WriteString(r.w, `</text>`)
}

// RenderImage renders an image to the canvas using a transformation matrix.
func (r *SVG) RenderImage(img image.Image, m canvas.Matrix) {
	if ink, ok := img.(*cimage.MultiplyImage); ok {
		fmt.Fprint(r.w, `<g style="mix-blend-mode:multiply">`)
		defer fmt.Fprint(r.w, `</g>`)
		img = ink.Image
	} else if ink, ok := img.(*cimage.DarkenImage); ok {
		fmt.Fprint(r.w, `<g style="mix-blend-mode:darken">`)
		defer fmt.Fprint(r.w, `</g>`)
		img = ink.Image
	}
	size := img.Bounds().Size()
	// 与默认 96 DPI 栅格输出一致：显著放大的极小图片使用最近邻采样。
	// SVG 可以任意缩放，浏览器按 image-rendering 自行选择采样实现。
	pixelated := size.X > 0 && size.Y > 0 && size.X <= 64 && size.Y <= 64/size.X &&
		math.Min(math.Hypot(m[0][0], m[1][0]), math.Hypot(m[0][1], m[1][1]))*96/25.4 >= 4
	sampling := ""
	if pixelated {
		sampling = ` style="image-rendering:pixelated"`
	}
	if id := r.embeddedJPEG(img); id != "" {
		m = m.Translate(0, float64(size.Y))
		fmt.Fprintf(r.w, `<use transform="%s"%s xlink:href="#%s`, m.ToSVG(r.height), sampling, id)
		r.writeClasses(r.w)
		_, _ = io.WriteString(r.w, `"/>`)
		return
	}
	writeTo, refMask, mimetype := r.encodableImage(img)

	m = m.Translate(0.0, float64(size.Y))
	fmt.Fprintf(r.w, `<image transform="%s" width="%d" height="%d"%s xlink:href="data:%s;base64,`,
		m.ToSVG(r.height), size.X, size.Y, sampling, mimetype)

	encoder := base64.NewEncoder(base64.StdEncoding, r.w)
	err := writeTo(encoder)
	if err != nil {
		panic(err)
	}
	if err := encoder.Close(); err != nil {
		panic(err)
	}

	if refMask != "" {
		fmt.Fprintf(r.w, `" mask="url(#%s)`, refMask)
	}
	r.writeClasses(r.w)
	fmt.Fprintf(r.w, `"/>`)
}

// WithMultiply 为图元建立局部正片叠底范围，不改变后续普通图元。
func (r *SVG) WithMultiply(draw func()) {
	fmt.Fprint(r.w, `<g style="mix-blend-mode:multiply">`)
	defer fmt.Fprint(r.w, `</g>`)
	draw()
}

// RenderCanvasMultiply 以正片叠底绘制场景，保留原生路径和文字。
func (r *SVG) RenderCanvasMultiply(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithMultiply(func() { scene.RenderViewTo(r, matrix) })
}

// WithDarken 为图元建立局部变暗混合范围。
func (r *SVG) WithDarken(draw func()) {
	fmt.Fprint(r.w, `<g style="mix-blend-mode:darken">`)
	defer fmt.Fprint(r.w, `</g>`)
	draw()
}

// RenderCanvasDarken 保留文字和路径的变暗混合。
func (r *SVG) RenderCanvasDarken(scene *canvas.Canvas, matrix canvas.Matrix) {
	r.WithDarken(func() { scene.RenderViewTo(r, matrix) })
}

// RenderClippedPath preserves the path and stroke under a native SVG clip.
// The clip and path share the object transform (GB/T 33190—2016 §8.4 and §8.5, Table 34).
func (r *SVG) RenderClippedPath(path *canvas.Path, style canvas.Style, matrix canvas.Matrix, clip *canvas.Path) {
	if path == nil || path.Empty() || clip == nil || clip.Empty() || matrix.Det() == 0 {
		return
	}
	r.withClip(matrix, clip, func() { r.RenderPath(path, style, matrix) })
}

// RenderClippedText draws native text under a clipPath in SVG page coordinates.
func (r *SVG) RenderClippedText(text *canvas.Text, m canvas.Matrix, clip *canvas.Path) {
	r.RenderClippedTextWith(text, m, clip, func() { r.RenderText(text, m) })
}

// RenderClippedTextWith applies a text-local clip around a custom text drawing
// callback, allowing callers to retain gradient outline adapters.
func (r *SVG) RenderClippedTextWith(text *canvas.Text, matrix canvas.Matrix, clip *canvas.Path, draw func()) {
	if text == nil || text.Empty() || clip == nil || clip.Empty() {
		return
	}
	r.withClip(matrix, clip, draw)
}

func (r *SVG) withClip(matrix canvas.Matrix, clip *canvas.Path, draw func()) {
	flip := canvas.Identity.Translate(0, r.height).ReflectY()
	path := clip.CopyTo(&r.pathScratch).Transform(flip.Mul(matrix))
	if r.clipCacheID == "" || !slices.Equal(path.Data(), r.clipCachePath) {
		r.clipCachePath = append(r.clipCachePath[:0], path.Data()...)
		r.clipCacheID = r.defineClip(path)
	}

	_, _ = io.WriteString(r.w, `<g clip-path="url(#`)
	_, _ = io.WriteString(r.w, r.clipCacheID)
	_, _ = io.WriteString(r.w, `)">`)

	draw()

	_, _ = io.WriteString(r.w, `</g>`)
}

func (r *SVG) defineClip(path *canvas.Path) string {
	id := "clip" + strconv.Itoa(r.clipID)
	r.clipID++
	_, _ = io.WriteString(r.w, `<defs><clipPath id="`)
	_, _ = io.WriteString(r.w, id)
	_, _ = io.WriteString(r.w, `" clipPathUnits="userSpaceOnUse"><path d="`)
	r.writePathData(path)
	_, _ = io.WriteString(r.w, `"/></clipPath></defs>`)
	return id
}

// RenderClippedImage embeds an image with a vector clip path in image-local coordinates.
func (r *SVG) RenderClippedImage(img image.Image, m canvas.Matrix, clip *canvas.Path) {
	if img == nil || clip == nil || clip.Empty() {
		return
	}
	if ink, ok := img.(*cimage.MultiplyImage); ok {
		fmt.Fprint(r.w, `<g style="mix-blend-mode:multiply">`)
		defer fmt.Fprint(r.w, `</g>`)
		img = ink.Image
	} else if ink, ok := img.(*cimage.DarkenImage); ok {
		fmt.Fprint(r.w, `<g style="mix-blend-mode:darken">`)
		defer fmt.Fprint(r.w, `</g>`)
		img = ink.Image
	}
	size := img.Bounds().Size()
	imageID := r.embeddedJPEG(img)
	if imageID != "" {
		id := r.defineClip(clip)
		m = m.Translate(0, float64(size.Y))
		fmt.Fprintf(r.w, `<g transform="%s" clip-path="url(#%s)"><use xlink:href="#%s`, m.ToSVG(r.height), id, imageID)
		r.writeClasses(r.w)
		_, _ = io.WriteString(r.w, `"/></g>`)
		return
	}
	writeTo, refMask, mimetype := r.encodableImage(img)
	id := r.defineClip(clip)
	m = m.Translate(0, float64(size.Y))
	fmt.Fprintf(r.w, `<g transform="%s" clip-path="url(#%s)"><image width="%d" height="%d" xlink:href="data:%s;base64,`, m.ToSVG(r.height), id, size.X, size.Y, mimetype)
	encoder := base64.NewEncoder(base64.StdEncoding, r.w)
	if err := writeTo(encoder); err != nil {
		panic(err)
	}
	if err := encoder.Close(); err != nil {
		panic(err)
	}
	if refMask != "" {
		fmt.Fprintf(r.w, `" mask="url(#%s)`, refMask)
	}
	r.writeClasses(r.w)
	fmt.Fprintf(r.w, `"/></g>`)
}

type embeddedJPEGKey struct {
	digest        [32]byte
	width, height int
}

// embeddedJPEG 仅复用保留原始字节且无需额外掩码的 JPEG，缓存随单页写出结束释放。
// 内容摘要也用作 ID，使多个内联 SVG 中的同名引用始终指向相同数据。
func (r *SVG) embeddedJPEG(img image.Image) string {
	cimg, ok := img.(*cimage.Image)
	if !ok || cimg.Mimetype != "image/jpeg" || cimg.Mask != nil {
		return ""
	}
	// Repeated placements of the same immutable image can skip hashing its bytes.
	if cimg == r.lastJPEG {
		return r.lastJPEGID
	}
	key := embeddedJPEGKey{digest: sha256.Sum256(cimg.Bytes), width: cimg.Width, height: cimg.Height}
	if id := r.images[key]; id != "" {
		r.lastJPEG, r.lastJPEGID = cimg, id
		return id
	}
	// 限制每页的索引大小；超出后保留原来的直接写出方式。
	if len(r.images) >= 1024 {
		return ""
	}
	if r.images == nil {
		r.images = make(map[embeddedJPEGKey]string)
	}
	id := fmt.Sprintf("ofd-img-%x-%d-%d", key.digest, key.width, key.height)
	r.images[key] = id
	fmt.Fprintf(r.w, `<defs><image id="%s" width="%d" height="%d" xlink:href="data:image/jpeg;base64,`, id, cimg.Width, cimg.Height)
	encoder := base64.NewEncoder(base64.StdEncoding, r.w)
	if _, err := encoder.Write(cimg.Bytes); err != nil {
		panic(err)
	}
	if err := encoder.Close(); err != nil {
		panic(err)
	}
	_, _ = io.WriteString(r.w, `"/></defs>`)
	r.lastJPEG, r.lastJPEGID = cimg, id
	return id
}

// return a WriterTo, a refMask and a mimetype
func (r *SVG) encodableImage(img image.Image) (func(io.Writer) error, string, string) {
	// lossy: jpeg
	if r.opts.ImageEncoding == cimage.Lossy {
		if cimg, ok := img.(*cimage.Image); ok && cimg.Mimetype == "image/jpeg" {
			return func(w io.Writer) error {
				_, err := w.Write(cimg.Bytes)
				return err
			}, "", cimg.Mimetype
		} else if ok {
			img, _ = cimg.Image() // allow optimisation in jpeg.Encode
		}

		var refMask string
		if opaqueImg, ok := img.(interface{ Opaque() bool }); !ok || !opaqueImg.Opaque() {
			img, refMask = r.renderOpacityMask(img)
		}
		return func(w io.Writer) error {
			return jpeg.Encode(w, img, nil)
		}, refMask, "image/jpeg"
	}

	// any other
	if cimg, ok := img.(*cimage.Image); ok {
		return func(w io.Writer) error {
			_, err := w.Write(cimg.Bytes)
			return err
		}, "", cimg.Mimetype
	}

	return func(w io.Writer) error {
		return media.EncodePNG(w, img)
	}, "", "image/png"
}

func (r *SVG) renderOpacityMask(img image.Image) (image.Image, string) {
	opaque, mask := splitImageAlphaChannel(img)
	if mask == nil {
		return opaque, ""
	}

	refMask := fmt.Sprintf("m%v", r.maskID)
	r.maskID++

	size := img.Bounds().Size()
	fmt.Fprintf(r.w, `<mask id="%s"><image width="%d" height="%d" xlink:href="data:image/jpeg;base64,`, refMask, size.X, size.Y)

	encoder := base64.NewEncoder(base64.StdEncoding, r.w)
	if err := jpeg.Encode(encoder, mask, nil); err != nil {
		panic(err)
	}
	if err := encoder.Close(); err != nil {
		panic(err)
	}
	fmt.Fprintf(r.w, `"/></mask>`)
	return opaque, refMask
}

func splitImageAlphaChannel(img image.Image) (image.Image, image.Image) {
	hasMask := false
	size := img.Bounds().Size()
	opaque := image.NewRGBA(img.Bounds())
	mask := image.NewGray(img.Bounds())
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			R, G, B, A := img.At(x, y).RGBA()
			if A != 0 {
				r := byte((R * 65535 / A) >> 8)
				g := byte((G * 65535 / A) >> 8)
				b := byte((B * 65535 / A) >> 8)
				opaque.SetRGBA(x, y, color.RGBA{r, g, b, 255})
				mask.SetGray(x, y, color.Gray{byte(A >> 8)})
			}
			if A>>8 != 255 {
				hasMask = true
			}
		}
	}
	if !hasMask {
		return img, nil
	}

	return opaque, mask
}

// writePaint returns the value for a fill or stroke property, and the opacity to write to the
// accompanying fill-opacity or stroke-opacity property. The alpha is never baked into the returned
// color, see splitAlpha.
func (r *SVG) writePaint(paint canvas.Paint, m canvas.Matrix) (string, float64) {
	if paint.IsPattern() {
		// TODO
		return "", 1.0
	} else if paint.IsGradient() {
		var def string
		ref := fmt.Sprintf("d%v", len(r.defs))
		if v, ok := r.defs[[2]any{paint.Gradient, m}]; ok {
			return fmt.Sprintf("url(#%v)", v[0]), 1.0
		} else if linearGradient, ok := paint.Gradient.(*canvas.LinearGradient); ok {
			sb := strings.Builder{}
			if m.IsSimilarity() {
				start := m.Dot(linearGradient.Start)
				end := m.Dot(linearGradient.End)
				fmt.Fprintf(&sb, `<linearGradient id="%v" gradientUnits="userSpaceOnUse" x1="%v" y1="%v" x2="%v" y2="%v">`, ref, dec(start.X), dec(r.height-start.Y), dec(end.X), dec(r.height-end.Y))
			} else {
				// negate the Y coordinates because ToSVG(r.height) applies Y-axis reflection in its translation component,
				// so negating the gradient coordinates cancels out the double Y-axis reflection to achieve correct positioning.
				fmt.Fprintf(&sb, `<linearGradient id="%v" gradientUnits="userSpaceOnUse" gradientTransform="%v" x1="%v" y1="%v" x2="%v" y2="%v">`, ref, m.ToSVG(r.height), dec(linearGradient.Start.X), -dec(linearGradient.Start.Y), dec(linearGradient.End.X), -dec(linearGradient.End.Y))
			}
			for _, stop := range linearGradient.Grad {
				writeStop(&sb, stop)
			}
			fmt.Fprintf(&sb, `</linearGradient>`)
			def = sb.String()
		} else if radialGradient, ok := paint.Gradient.(*canvas.RadialGradient); ok {
			sb := strings.Builder{}
			if m.IsSimilarity() {
				c0 := m.Dot(radialGradient.C0)
				c1 := m.Dot(radialGradient.C1)
				scale := math.Sqrt(math.Abs(m.Det()))
				r0 := scale * radialGradient.R0
				r1 := scale * radialGradient.R1
				fmt.Fprintf(&sb, `<radialGradient id="%v" gradientUnits="userSpaceOnUse" fx="%v" fy="%v" fr="%v" cx="%v" cy="%v" r="%v">`, ref, dec(c0.X), dec(r.height-c0.Y), dec(r0), dec(c1.X), dec(r.height-c1.Y), dec(r1))
			} else {
				// negate the Y coordinates because ToSVG(r.height) applies Y-axis reflection in its translation component,
				// so negating the gradient coordinates cancels out the double Y-axis reflection to achieve correct positioning.
				fmt.Fprintf(&sb, `<radialGradient id="%v" gradientUnits="userSpaceOnUse" gradientTransform="%v" fx="%v" fy="%v" fr="%v" cx="%v" cy="%v" r="%v">`, ref, m.ToSVG(r.height), dec(radialGradient.C0.X), -dec(radialGradient.C0.Y), dec(radialGradient.R0), dec(radialGradient.C1.X), -dec(radialGradient.C1.Y), dec(radialGradient.R1))
			}
			for _, stop := range radialGradient.Grad {
				writeStop(&sb, stop)
			}
			fmt.Fprintf(&sb, `</radialGradient>`)
			def = sb.String()
		}
		r.defs[[2]any{paint.Gradient, m}] = [2]string{ref, def}
		return fmt.Sprintf("url(#%v)", ref), 1.0
	} else {
		col, opacity := splitAlpha(paint.Color)
		return col.String(), opacity
	}
}

// writeStop writes a gradient stop, keeping the alpha out of stop-color and in stop-opacity.
func writeStop(sb *strings.Builder, stop canvas.Stop) {
	col, opacity := splitAlpha(stop.Color)
	fmt.Fprintf(sb, `<stop offset="%v" stop-color="%v"`, dec(stop.Offset), col)
	if opacity != 1.0 {
		fmt.Fprintf(sb, ` stop-opacity="%v"`, dec(opacity))
	}
	fmt.Fprintf(sb, `/>`)
}
