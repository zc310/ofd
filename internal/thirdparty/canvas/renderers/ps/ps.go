package ps

import (
	"encoding/ascii85"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strings"

	"github.com/klauspost/compress/zlib"
	"github.com/tdewolff/minify/v2"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

const psEllipseDef = `/ellipse{/rot exch def /a1 exch def /a0 exch def /ry exch def /rx exch def /y exch def /x exch def /m matrix currentmatrix def x y translate rot rotate rx ry scale 0 0 1 a0 a1 arc m setmatrix}def
/ellipsen{/rot exch def /a1 exch def /a0 exch def /ry exch def /rx exch def /y exch def /x exch def /m matrix currentmatrix def x y translate rot rotate rx ry scale 0 0 1 a0 a1 arcn m setmatrix}def`

type Format int

const (
	PostScript Format = iota
	EncapsulatedPostScript
)

type Options struct {
	Format

	Creator string
}

//nolint:gochecknoglobals // Renderer defaults follow the canvas renderer API.
var DefaultOptions = Options{}

var (
	errClosed   = errors.New("PS document is closed")
	errPageSize = errors.New("invalid PS page size")
	errEPSPages = errors.New("EPS supports only one page")
)

// PS is an PostScript renderer. Be aware that PostScript does not support transparency of colors.
type PS struct {
	w             *errorWriter
	width, height float64
	opts          *Options
	pages         int
	maxW, maxH    float64
	closed        bool

	paint      canvas.Paint
	lineWidth  float64
	miterLimit float64
	lineCap    canvas.Capper
	lineJoin   canvas.Joiner
	dashOffset float64
	dashes     []float64
}

// New returns an PostScript renderer.
func New(w io.Writer, width, height float64, opts *Options) *PS {
	options := DefaultOptions
	if opts == nil {
		opts = &options
	}
	options = *opts
	opts = &options
	if opts.Creator == "" {
		opts.Creator = "tdewolff/canvas"
	}
	writer := &errorWriter{output: w}
	r := &PS{w: writer, opts: opts}

	switch opts.Format {
	case PostScript:
		_, _ = io.WriteString(writer, "%!PS-Adobe-3.0\n%%Pages: (atend)\n%%BoundingBox: (atend)\n")
	case EncapsulatedPostScript:
		fmt.Fprintf(writer, "%%!PS-Adobe-3.0 EPSF-3.0\n%%%%BoundingBox: 0 0 %d %d\n",
			int(math.Ceil(width*pointsPerMM)), int(math.Ceil(height*pointsPerMM)))
	}
	fmt.Fprintf(writer, "%%%%Creator: %s\n%%%%LanguageLevel: 3\n%%%%EndComments\n%%%%BeginProlog\n",
		strings.NewReplacer("\r", " ", "\n", " ").Replace(opts.Creator))
	fmt.Fprintln(writer, psEllipseDef)
	_, _ = io.WriteString(writer, "%%EndProlog\n")
	_ = r.NewPage(width, height)
	return r
}

const pointsPerMM = 72.0 / 25.4

// NewPage finishes the previous page and starts a page with millimeter dimensions.
func (r *PS) NewPage(width, height float64) error {
	if r.closed {
		return errClosed
	}
	if r.w.err != nil {
		return r.w.err
	}
	if width <= 0 || height <= 0 || math.IsNaN(width+height) || math.IsInf(width+height, 0) {
		r.w.err = errPageSize
		return r.w.err
	}
	if r.pages != 0 {
		if r.opts.Format == EncapsulatedPostScript {
			return errEPSPages
		}
		_, _ = io.WriteString(r.w, "\ngrestore\nshowpage\n%%PageTrailer\n")
	}
	r.pages++
	r.width, r.height = width, height
	w, h := width*pointsPerMM, height*pointsPerMM
	r.maxW, r.maxH = math.Max(r.maxW, w), math.Max(r.maxH, h)
	fmt.Fprintf(r.w, "%%%%Page: %d %d\n%%%%PageBoundingBox: 0 0 %d %d\n%%%%BeginPageSetup\n",
		r.pages, r.pages, int(math.Ceil(w)), int(math.Ceil(h)))
	if r.opts.Format == PostScript {
		fmt.Fprintf(r.w, "<< /PageSize [%v %v] >> setpagedevice\n", dec(w), dec(h))
	}
	fmt.Fprintf(r.w, "gsave\n%v %v scale\n0 setgray 1 setlinewidth 0 setlinecap 0 setlinejoin 10 setmiterlimit [] 0 setdash\n",
		dec(pointsPerMM), dec(pointsPerMM))
	fmt.Fprintf(r.w, "newpath 0 0 moveto %v 0 lineto %v %v lineto 0 %v lineto closepath clip newpath\n%%%%EndPageSetup\n",
		dec(width), dec(width), dec(height), dec(height))
	r.paint = canvas.Paint{Color: canvas.Black}
	r.lineWidth, r.miterLimit = 1, 10
	r.lineCap, r.lineJoin = canvas.ButtCap, canvas.MiterJoin
	r.dashOffset, r.dashes = 0, nil
	return r.w.err
}

// Err returns the first output error, including short writes.
func (r *PS) Err() error { return r.w.err }

// Close finishes the document once and preserves the first output error.
func (r *PS) Close() error {
	if !r.closed {
		r.closed = true
		fmt.Fprint(r.w, "\ngrestore\n")
		if r.opts.Format == PostScript {
			_, _ = io.WriteString(r.w, "showpage\n%%PageTrailer\n%%Trailer\n")
			fmt.Fprintf(r.w, "%%%%Pages: %d\n%%%%BoundingBox: 0 0 %d %d\n%%%%HiResBoundingBox: 0 0 %v %v\n",
				r.pages, int(math.Ceil(r.maxW)), int(math.Ceil(r.maxH)), dec(r.maxW), dec(r.maxH))
		}
		_, _ = io.WriteString(r.w, "%%EOF\n")
	}
	return r.w.err
}

func (r *PS) setPaint(paint canvas.Paint) {
	if paint.Equal(r.paint) {
		return
	}
	color := toNRGBA(paint.Color)
	previous := toNRGBA(r.paint.Color)
	if color.R != previous.R || color.G != previous.G || color.B != previous.B {
		if color.R == color.G && color.G == color.B {
			fmt.Fprintf(r.w, " %v setgray", dec(float64(color.R)/255.0))
		} else {
			fmt.Fprintf(r.w, " %v %v %v setrgbcolor", dec(float64(color.R)/255.0), dec(float64(color.G)/255.0), dec(float64(color.B)/255.0))
		}
	}
	r.paint = paint
}

func (r *PS) setLineWidth(width float64) {
	if width != r.lineWidth {
		fmt.Fprintf(r.w, " %v setlinewidth", dec(width))
		r.lineWidth = width
	}
}

func (r *PS) setMiterLimit(limit float64) {
	if limit != r.miterLimit {
		fmt.Fprintf(r.w, " %v setmiterlimit", dec(limit))
		r.miterLimit = limit
	}
}

func (r *PS) setLineCap(capper canvas.Capper) {
	if capper != r.lineCap {
		if _, ok := capper.(canvas.RoundCapper); ok {
			fmt.Fprintf(r.w, " 1 setlinecap")
		} else if _, ok := capper.(canvas.SquareCapper); ok {
			fmt.Fprintf(r.w, " 2 setlinecap")
		} else if _, ok := capper.(canvas.ButtCapper); ok {
			fmt.Fprintf(r.w, " 0 setlinecap")
		} else {
			panic("PS: line cap not support")
		}
		r.lineCap = capper
	}
}

func (r *PS) setLineJoin(joiner canvas.Joiner) {
	if joiner != r.lineJoin {
		if _, ok := joiner.(canvas.BevelJoiner); ok {
			fmt.Fprintf(r.w, " 2 setlinejoin")
		} else if _, ok := joiner.(canvas.RoundJoiner); ok {
			fmt.Fprintf(r.w, " 1 setlinejoin")
		} else if miter, ok := joiner.(canvas.MiterJoiner); ok && !math.IsNaN(miter.Limit) && miter.GapJoiner == canvas.BevelJoin {
			fmt.Fprintf(r.w, " 0 setlinejoin")
			r.setMiterLimit(miter.Limit)
		} else {
			panic("PS: line join not support")
		}
		r.lineJoin = joiner
	}
}

func (r *PS) setDashes(offset float64, dashes []float64) {
	if !float64sEqual(dashes, r.dashes) || offset != r.dashOffset {
		if len(dashes) == 0 {
			fmt.Fprintf(r.w, "[")
		} else {
			fmt.Fprintf(r.w, "[%v", dec(dashes[0]))
			for _, dash := range dashes[1:] {
				fmt.Fprintf(r.w, " %v", dec(dash))
			}
		}
		fmt.Fprintf(r.w, "]%v setdash", dec(offset))
		r.dashOffset = offset
		r.dashes = dashes
	}
}

// Size returns the size of the canvas in millimeters.
func (r *PS) Size() (float64, float64) {
	return r.width, r.height
}

// RenderPath renders a path to the canvas using a style and a transformation matrix.
func (r *PS) RenderPath(path *canvas.Path, style canvas.Style, m canvas.Matrix) {
	if r.closed || r.w.err != nil || path == nil || path.Empty() {
		return
	}
	// Transparency is flattened by the OFD adapter before replay.

	strokeUnsupported := false
	if _, ok := style.StrokeJoiner.(canvas.ArcsJoiner); ok {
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

	if style.HasFill() || style.HasStroke() && !strokeUnsupported {
		_, _ = r.w.Write([]byte("\n"))
		_, _ = r.w.Write([]byte(path.Copy().Transform(m).ToPS()))
	}

	if style.HasFill() {
		r.setPaint(style.Fill)
		if style.HasStroke() && !strokeUnsupported {
			_, _ = r.w.Write([]byte(" gsave"))
		}
		if style.FillRule == canvas.EvenOdd {
			_, _ = r.w.Write([]byte(" eofill"))
		} else {
			_, _ = r.w.Write([]byte(" fill"))
		}
		if style.HasStroke() && !strokeUnsupported {
			_, _ = r.w.Write([]byte(" grestore"))
		}
	}
	if style.HasStroke() {
		if !strokeUnsupported {
			r.setPaint(style.Stroke)
			r.setLineWidth(style.StrokeWidth)
			r.setLineCap(style.StrokeCapper)
			r.setLineJoin(style.StrokeJoiner)
			r.setDashes(style.DashOffset, style.Dashes)
			_, _ = r.w.Write([]byte(" stroke"))
		} else {
			// Draw unsupported strokes as outlines in the original path space.
			if style.IsDashed() {
				offset, dashes := canvas.ScaleDash(style.StrokeWidth, style.DashOffset, style.Dashes)
				path = path.Dash(offset, dashes...)
			}
			path = path.Stroke(style.StrokeWidth, style.StrokeCapper, style.StrokeJoiner, canvas.Tolerance)

			_, _ = r.w.Write([]byte("\n"))
			_, _ = r.w.Write([]byte(path.Transform(m).ToPS()))
			r.setPaint(style.Stroke)
			_, _ = r.w.Write([]byte(" fill"))
		}
	}
}

// RenderText renders a text object to the canvas using a transformation matrix.
func (r *PS) RenderText(text *canvas.Text, m canvas.Matrix) {
	// Glyph outlines avoid external font dependencies.
	text.RenderTo(r, m, 0.0)
}

// withClip keeps the parent renderer's cached graphics state intact.
func (r *PS) withClip(clip *canvas.Path, m canvas.Matrix, draw func(*PS)) {
	if r.closed || r.w.err != nil || clip == nil || clip.Empty() || m.Det() == 0 {
		return
	}
	fmt.Fprintf(r.w, "\ngsave newpath %s clip newpath\n", clip.Copy().Transform(m).ToPS())
	child := *r
	draw(&child)
	fmt.Fprint(r.w, "\ngrestore\n")
}

// RenderClippedPath preserves path-local clipping without intersecting outlines.
func (r *PS) RenderClippedPath(path *canvas.Path, style canvas.Style, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *PS) { child.RenderPath(path, style, m) })
}

// RenderClippedText preserves text-local clipping around glyph outlines.
func (r *PS) RenderClippedText(text *canvas.Text, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *PS) { child.RenderText(text, m) })
}

// RenderClippedImage uses the image-local, Y-up clip supplied by canvas.
func (r *PS) RenderClippedImage(img image.Image, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *PS) { child.RenderImage(img, m) })
}

// RenderImage renders an image to the canvas using a transformation matrix.
func (r *PS) RenderImage(img image.Image, m canvas.Matrix) {
	if r.closed || r.w.err != nil || img == nil || img.Bounds().Empty() {
		return
	}
	if lazy, ok := img.(interface{ Image() (image.Image, error) }); ok {
		var err error
		img, err = lazy.Image()
		if err != nil {
			r.w.err = err
			return
		}
	}
	size := img.Bounds().Size()
	sp := img.Bounds().Min // starting point
	b := make([]byte, size.X*size.Y*3)
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			i := (y*size.X + x) * 3
			R, G, B, A := img.At(sp.X+x, sp.Y+y).RGBA()
			if A != 0 {
				b[i+0] = byte((R * 65535 / A) >> 8)
				b[i+1] = byte((G * 65535 / A) >> 8)
				b[i+2] = byte((B * 65535 / A) >> 8)
			}
		}
	}

	m = m.Scale(float64(size.X), float64(size.Y))
	fmt.Fprintf(r.w, " gsave")
	fmt.Fprintf(r.w, " /DeviceRGB setcolorspace")
	fmt.Fprintf(r.w, " [%v %v %v %v %v %v] concat", dec(m[0][0]), dec(m[1][0]), dec(m[0][1]), dec(m[1][1]), dec(m[0][2]), dec(m[1][2]))
	fmt.Fprintf(r.w, "<</ImageType 1 /BitsPerComponent 8 /Decode [0 1 0 1 0 1] /Interpolate true")
	fmt.Fprintf(r.w, " /Width %d /Height %d", size.X, size.Y)
	fmt.Fprintf(r.w, " /ImageMatrix [%d %d %d %d %d %d]", size.X, 0, 0, -size.Y, 0, size.Y)
	fmt.Fprintf(r.w, " /DataSource currentfile /ASCII85Decode filter /FlateDecode filter>>image\n")

	wASCII := ascii85.NewEncoder(r.w)
	wZlib := zlib.NewWriter(wASCII)
	_, err := wZlib.Write(b)
	r.w.recordError(err)
	r.w.recordError(wZlib.Close())
	r.w.recordError(wASCII.Close())
	fmt.Fprintf(r.w, "~>\n")
	fmt.Fprintf(r.w, " grestore")
}

type dec float64

func (f dec) String() string {
	s := fmt.Sprintf("%.*f", canvas.Precision, f)
	s = string(minify.Decimal([]byte(s), canvas.Precision))
	if dec(math.MaxInt32) < f || f < dec(math.MinInt32) {
		if i := strings.IndexByte(s, '.'); i == -1 {
			s += ".0"
		}
	}
	return s
}
