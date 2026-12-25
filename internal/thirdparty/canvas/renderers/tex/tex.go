package tex

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"io"
	"maps"
	"math"
	"strings"

	"github.com/klauspost/compress/zlib"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// TeX writes a PGF picture for pdfLaTeX or LuaLaTeX in PDF mode.
type TeX struct {
	w             *errorWriter
	width, height float64
	closed        bool

	style      canvas.Style
	miterLimit float64
	colors     map[color.RGBA]string
}

// New returns a TeX/PGF renderer.
func New(w io.Writer, width, height float64) *TeX {
	writer := &errorWriter{output: w}
	fmt.Fprintf(writer, "\\begin{pgfpicture}\n\\pgfpathrectangle{\\pgfpointorigin}{\\pgfpoint{%vmm}{%vmm}}\n\\pgfusepath{use as bounding box,clip}\n\\begin{pgfinterruptboundingbox}", dec(width), dec(height))
	style := canvas.DefaultStyle
	style.StrokeWidth = 0.0
	return &TeX{
		w:          writer,
		width:      width,
		height:     height,
		style:      style,
		miterLimit: 10.0,
		colors:     map[color.RGBA]string{},
	}
}

// Close finished and closes the TeX file.
func (r *TeX) Close() error {
	if !r.closed {
		r.closed = true
		fmt.Fprint(r.w, "\n\\end{pgfinterruptboundingbox}\n\\end{pgfpicture}")
	}
	return r.w.err
}

// Err returns the first output or image decoding failure.
func (r *TeX) Err() error { return r.w.err }

// Size returns the size of the canvas in millimeters.
func (r *TeX) Size() (float64, float64) {
	return r.width, r.height
}

func (r *TeX) getColor(col color.RGBA) string {
	if name, ok := r.colors[col]; ok {
		return name
	}

	name := fmt.Sprintf("canvasColor%v", len(r.colors))
	A := float64(col.A) / 255.0
	R := float64(col.R) / A
	G := float64(col.G) / A
	B := float64(col.B) / A
	fmt.Fprintf(r.w, "\n\\definecolor{%v}{RGB}{%v,%v,%v}", name, dec(R), dec(G), dec(B))
	r.colors[col] = name
	return name
}

func (r *TeX) writePath(path *canvas.Path) {
	path = path.ReplaceArcs() // sometimes arcs generate errors of the form: Dimension too large
	for scanner := path.Scanner(); scanner.Scan(); {
		end := scanner.End()
		switch scanner.Cmd() {
		case canvas.MoveToCmd:
			fmt.Fprintf(r.w, "\n\\pgfpathmoveto{\\pgfpoint{%vmm}{%vmm}}", dec(end.X), dec(end.Y))
		case canvas.LineToCmd:
			fmt.Fprintf(r.w, "\n\\pgfpathlineto{\\pgfpoint{%vmm}{%vmm}}", dec(end.X), dec(end.Y))
		case canvas.QuadToCmd:
			cp := scanner.CP1()
			fmt.Fprintf(r.w, "\n\\pgfpathquadraticcurveto{\\pgfpoint{%vmm}{%vmm}}{\\pgfpoint{%vmm}{%vmm}}", dec(cp.X), dec(cp.Y), dec(end.X), dec(end.Y))
		case canvas.CubeToCmd:
			cp1, cp2 := scanner.CP1(), scanner.CP2()
			fmt.Fprintf(r.w, "\n\\pgfpathcurveto{\\pgfpoint{%vmm}{%vmm}}{\\pgfpoint{%vmm}{%vmm}}{\\pgfpoint{%vmm}{%vmm}}", dec(cp1.X), dec(cp1.Y), dec(cp2.X), dec(cp2.Y), dec(end.X), dec(end.Y))
		case canvas.ArcToCmd:
			rx, ry, rot, large, sweep := scanner.Arc()
			iLarge := 0
			if large {
				iLarge = 1
			}
			iSweep := 0
			if sweep {
				iSweep = 1
			}
			fmt.Fprintf(r.w, "\n\\pgfpatharcto{%v}{%v}{%v}{%v}{%v}{\\pgfpoint{%v}{%v}}", dec(rx), dec(ry), dec(rot), iLarge, iSweep, dec(end.X), dec(end.Y))
		case canvas.CloseCmd:
			fmt.Fprintf(r.w, "\n\\pgfpathclose")
		}
	}
}

func (r *TeX) setFill(paint canvas.Paint) {
	color := paint.Color
	if color != r.style.Fill.Color {
		fmt.Fprintf(r.w, "\n\\pgfsetfillcolor{%v}", r.getColor(color))
		r.style.Fill.Color.R = color.R
		r.style.Fill.Color.G = color.G
		r.style.Fill.Color.B = color.B
	}
	if color.A != r.style.Fill.Color.A {
		fmt.Fprintf(r.w, "\n\\pgfsetfillopacity{%v}", dec(float64(color.A)/255.0))
		r.style.Fill.Color.A = color.A
	}
}

func (r *TeX) setStroke(paint canvas.Paint) {
	color := paint.Color
	if color != r.style.Stroke.Color {
		fmt.Fprintf(r.w, "\n\\pgfsetstrokecolor{%v}", r.getColor(color))
		r.style.Stroke.Color.R = color.R
		r.style.Stroke.Color.G = color.G
		r.style.Stroke.Color.B = color.B
	}
	if color.A != r.style.Stroke.Color.A {
		fmt.Fprintf(r.w, "\n\\pgfsetstrokeopacity{%v}", dec(float64(color.A)/255.0))
		r.style.Stroke.Color.A = color.A
	}
}

func (r *TeX) setStrokeWidth(width float64) {
	if width != r.style.StrokeWidth {
		fmt.Fprintf(r.w, "\n\\pgfsetlinewidth{%vmm}", dec(width))
		r.style.StrokeWidth = width
	}
}

func (r *TeX) setMiterLimit(limit float64) {
	if limit != r.miterLimit {
		fmt.Fprintf(r.w, "\n\\pgfsetmiterlimit{%v}", dec(limit))
		r.miterLimit = limit
	}
}

func (r *TeX) setStrokeCap(capper canvas.Capper) {
	if capper != r.style.StrokeCapper {
		if _, ok := capper.(canvas.RoundCapper); ok {
			fmt.Fprintf(r.w, "\n\\pgfsetroundcap")
		} else if _, ok := capper.(canvas.SquareCapper); ok {
			fmt.Fprintf(r.w, "\n\\pgfsetrectcap")
		} else if _, ok := capper.(canvas.ButtCapper); ok {
			fmt.Fprintf(r.w, "\n\\pgfsetbuttcap")
		} else {
			panic("TeX: line cap not support")
		}
		r.style.StrokeCapper = capper
	}
}

func (r *TeX) setStrokeJoin(joiner canvas.Joiner) {
	if joiner != r.style.StrokeJoiner {
		if _, ok := joiner.(canvas.BevelJoiner); ok {
			fmt.Fprintf(r.w, "\n\\pgfsetbeveljoin")
		} else if _, ok := joiner.(canvas.RoundJoiner); ok {
			fmt.Fprintf(r.w, "\n\\pgfsetroundjoin")
		} else if miter, ok := joiner.(canvas.MiterJoiner); ok && !math.IsNaN(miter.Limit) && miter.GapJoiner == canvas.BevelJoin {
			fmt.Fprintf(r.w, "\n\\pgfsetmiterjoin")
			r.setMiterLimit(miter.Limit)
		} else {
			panic("TeX: line join not support")
		}
		r.style.StrokeJoiner = joiner
	}
}

func (r *TeX) setDashes(offset float64, dashes []float64) {
	if !float64sEqual(dashes, r.style.Dashes) || offset != r.style.DashOffset {
		if 0 < len(dashes) {
			var pgfDashes strings.Builder
			for _, dash := range dashes {
				fmt.Fprintf(&pgfDashes, "{%vmm}", dec(dash))
			}
			fmt.Fprintf(r.w, "\n\\pgfsetdash{%v}{%vmm}", pgfDashes.String(), dec(offset))
		} else {
			fmt.Fprintf(r.w, "\n\\pgfsetdash{}{0}")
		}
		r.style.DashOffset = offset
		r.style.Dashes = dashes
	}
}

// RenderPath renders a path to the canvas using a style and a transformation matrix.
func (r *TeX) RenderPath(path *canvas.Path, style canvas.Style, m canvas.Matrix) {
	if r.closed || r.w.err != nil || path == nil || path.Empty() {
		return
	}

	strokeUnsupported := !m.IsSimilarity()
	switch join := style.StrokeJoiner.(type) {
	case canvas.BevelJoiner, canvas.RoundJoiner:
	case canvas.MiterJoiner:
		_, bevel := join.GapJoiner.(canvas.BevelJoiner)
		strokeUnsupported = strokeUnsupported || !bevel || math.IsNaN(join.Limit)
	default:
		strokeUnsupported = true
	}
	switch style.StrokeCapper.(type) {
	case canvas.RoundCapper, canvas.SquareCapper, canvas.ButtCapper:
	default:
		strokeUnsupported = true
	}
	if !strokeUnsupported {
		scale := math.Sqrt(math.Abs(m.Det()))
		style.StrokeWidth *= scale
		style.DashOffset, style.Dashes = canvas.ScaleDash(style.StrokeWidth, style.DashOffset, style.Dashes)
	}

	if style.FillRule == canvas.EvenOdd {
		fmt.Fprint(r.w, "\n\\pgfseteorule")
	} else {
		fmt.Fprint(r.w, "\n\\pgfsetnonzerorule")
	}
	if style.HasFill() || style.HasStroke() && !strokeUnsupported {
		r.writePath(path.Copy().Transform(m))
	}

	if style.HasFill() {
		r.setFill(style.Fill)
	}

	if style.HasStroke() && !strokeUnsupported {
		r.setStroke(style.Stroke)
		r.setStrokeWidth(style.StrokeWidth)
		r.setStrokeCap(style.StrokeCapper)
		r.setStrokeJoin(style.StrokeJoiner)
		r.setDashes(style.DashOffset, style.Dashes)
	}
	switch {
	case style.HasFill() && style.HasStroke() && !strokeUnsupported:
		fmt.Fprintf(r.w, "\n\\pgfusepath{fill,stroke}")
	case style.HasFill():
		fmt.Fprintf(r.w, "\n\\pgfusepath{fill}")
	case style.HasStroke() && !strokeUnsupported:
		fmt.Fprintf(r.w, "\n\\pgfusepath{stroke}")
	}

	if style.HasStroke() && strokeUnsupported {
		// stroke settings unsupported by TeX, draw stroke explicitly
		if style.IsDashed() {
			path = path.Dash(style.DashOffset, style.Dashes...)
		}
		path = path.Stroke(style.StrokeWidth, style.StrokeCapper, style.StrokeJoiner, canvas.Tolerance)
		fmt.Fprint(r.w, "\n\\pgfsetnonzerorule")
		r.writePath(path.Transform(m))
		r.setFill(style.Stroke)
		fmt.Fprintf(r.w, "\n\\pgfusepath{fill}")
	}
}

// RenderText renders a text object to the canvas using a transformation matrix.
func (r *TeX) RenderText(text *canvas.Text, m canvas.Matrix) {
	// Glyph outlines avoid TeX font dependencies and text escaping.
	text.RenderTo(r, m, 0.0)
}

// withClip keeps the parent renderer's cached graphics state intact.
func (r *TeX) withClip(clip *canvas.Path, m canvas.Matrix, draw func(*TeX)) {
	if r.closed || r.w.err != nil || clip == nil || clip.Empty() || m.Det() == 0 {
		return
	}
	fmt.Fprint(r.w, "\n\\begin{pgfscope}\n\\pgfsetnonzerorule")
	r.writePath(clip.Copy().Transform(m))
	fmt.Fprint(r.w, "\n\\pgfusepath{clip}")
	child := *r
	child.colors = maps.Clone(r.colors)
	draw(&child)
	fmt.Fprint(r.w, "\n\\end{pgfscope}")
}

// RenderClippedPath preserves path-local clipping.
func (r *TeX) RenderClippedPath(path *canvas.Path, style canvas.Style, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *TeX) { child.RenderPath(path, style, m) })
}

// RenderClippedText clips outlined glyphs in text-local space.
func (r *TeX) RenderClippedText(text *canvas.Text, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *TeX) { child.RenderText(text, m) })
}

// RenderClippedImage uses the image-local, Y-up clip supplied by canvas.
func (r *TeX) RenderClippedImage(img image.Image, m canvas.Matrix, clip *canvas.Path) {
	r.withClip(clip, m, func(child *TeX) { child.RenderImage(img, m) })
}

// RenderImage renders an image to the canvas using a transformation matrix.
func (r *TeX) RenderImage(img image.Image, m canvas.Matrix) {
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
	bounds := img.Bounds()
	var compressed bytes.Buffer
	compressor := zlib.NewWriter(&compressed)
	row := make([]byte, bounds.Dx()*3)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			red, green, blue, alpha := img.At(x, y).RGBA()
			// The OFD adapter composites translucent pages against their backdrop.
			i := (x - bounds.Min.X) * 3
			row[i], row[i+1], row[i+2] = byte((red+65535-alpha)>>8), byte((green+65535-alpha)>>8), byte((blue+65535-alpha)>>8)
		}
		if _, err := compressor.Write(row); err != nil {
			r.w.err = err
			return
		}
	}
	if err := compressor.Close(); err != nil {
		r.w.err = err
		return
	}
	// PDF inline images keep the TeX document self-contained. PDF uses bp units.
	m = canvas.Identity.Scale(72.0/25.4, 72.0/25.4).Mul(m.Scale(float64(bounds.Dx()), float64(bounds.Dy())))
	fmt.Fprintf(r.w, "\n\\csname pgfsys@invoke\\endcsname{q %v %v %v %v %v %v cm BI /W %d /H %d /CS /RGB /BPC 8 /F [/AHx /Fl] ID\n",
		dec(m[0][0]), dec(m[1][0]), dec(m[0][1]), dec(m[1][1]), dec(m[0][2]), dec(m[1][2]), bounds.Dx(), bounds.Dy())
	data := compressed.Bytes()
	for len(data) > 0 {
		n := min(64, len(data))
		fmt.Fprintln(r.w, hex.EncodeToString(data[:n]))
		data = data[n:]
	}
	fmt.Fprint(r.w, "> EI Q}")
}
