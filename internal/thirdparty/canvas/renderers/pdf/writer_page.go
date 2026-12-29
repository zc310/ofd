package pdf

import (
	"bytes"
	"fmt"
	"math"
	"slices"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	ctext "github.com/zc310/ofd/internal/thirdparty/canvas/text"
)

type pdfPageWriter struct {
	*bytes.Buffer
	pdfGraphicsState

	pdf           *pdfWriter
	width, height float64
	resources     pdfDict
	fontNames     map[pdfRef]pdfName
	patterns      map[pdfPatternKey]pdfName
	annots        pdfArray

	graphicsStates map[float64]pdfName
}

// pdfGraphicsState groups every cached drawing setting restored by q/Q.
// Resources and output belong to the content writer and survive a pop.
type pdfGraphicsState struct {
	alpha          float64
	fill           canvas.Paint
	stroke         canvas.Paint
	lineWidth      float64
	lineCap        int
	lineJoin       int
	miterLimit     float64
	dashes         []float64
	dashPhase      float64
	font           *canvas.Font
	fontRef        pdfRef
	fontSize       float64
	fontDirection  ctext.Direction
	inTextObject   bool
	textPosition   canvas.Matrix
	textCharSpace  float64
	textRenderMode int
}

// pushState closes any text object so q/Q scopes never cross a BT/ET pair.
func (w *pdfPageWriter) pushState() pdfGraphicsState {
	if w.inTextObject {
		w.EndTextObject()
	}
	state := w.pdfGraphicsState
	_, _ = w.WriteString(" q")
	return state
}

func (w *pdfPageWriter) popState(state pdfGraphicsState) {
	if w.inTextObject {
		w.EndTextObject()
	}
	_, _ = w.WriteString(" Q")
	w.pdfGraphicsState = state
}

// NewPage starts a new page.
func (w *pdfWriter) NewPage(width, height float64) *pdfPageWriter {
	var content *bytes.Buffer
	if w.page != nil {
		w.pages = append(w.pages, w.page.writePage(pdfRef(3)))
		// 内容流已同步写出。只转移普通页面的缓冲区，不共享图形状态或 Form 资源。
		if w.page.Cap() <= 1<<20 {
			content = w.page.Buffer
			w.page.Buffer = &bytes.Buffer{}
			content.Reset()
		}
	}

	// for defaults see https://help.adobe.com/pdfl_sdk/15/PDFL_SDK_HTMLHelp/PDFL_SDK_HTMLHelp/API_References/PDFL_API_Reference/PDFEdit_Layer/General.html#_t_PDEGraphicState
	w.page = w.newContentWriter(width, height)
	if content != nil {
		w.page.Buffer = content
	}
	m := canvas.Identity.Scale(ptPerMm, ptPerMm)
	_, _ = fmt.Fprintf(w.page, " %v %v %v %v %v %v cm", dec(m[0][0]), dec(m[1][0]), dec(m[0][1]), dec(m[1][1]), dec(m[0][2]), dec(m[1][2]))
	return w.page
}

// newContentWriter creates an independent graphics state and resource dictionary
// for a page or Form. Form coordinates use the caller's millimetre coordinate
// system, so only NewPage writes the initial millimetre-to-point transform.
func (w *pdfWriter) newContentWriter(width, height float64) *pdfPageWriter {
	return &pdfPageWriter{
		Buffer:         &bytes.Buffer{},
		pdf:            w,
		width:          width,
		height:         height,
		resources:      pdfDict{},
		patterns:       map[pdfPatternKey]pdfName{},
		graphicsStates: map[float64]pdfName{},
		pdfGraphicsState: pdfGraphicsState{
			alpha:          1.0,
			fill:           canvas.Paint{Color: canvas.Black},
			stroke:         canvas.Paint{Color: canvas.Black},
			lineWidth:      1.0,
			lineCap:        0,
			lineJoin:       0,
			miterLimit:     10.0,
			font:           nil,
			fontSize:       0.0,
			fontDirection:  ctext.LeftToRight,
			inTextObject:   false,
			textPosition:   canvas.Identity,
			textCharSpace:  0.0,
			textRenderMode: 0,
		},
	}
}

func (w *pdfPageWriter) writePage(parent pdfRef) pdfRef {
	b := w.Bytes()
	if 0 < len(b) && b[0] == ' ' {
		b = b[1:]
	}
	stream := pdfStream{
		dict:   pdfDict{},
		stream: b,
	}
	if w.pdf.compress {
		stream.dict["Filter"] = pdfFilterFlate
	}
	contents := w.pdf.writeObject(stream)
	page := pdfDict{
		"Type":      pdfName("Page"),
		"Parent":    parent,
		"MediaBox":  pdfArray{0.0, 0.0, w.width * ptPerMm, w.height * ptPerMm},
		"Resources": w.resources,
		"Group": pdfDict{
			"Type": pdfName("Group"),
			"S":    pdfName("Transparency"),
			"I":    true,
			"CS":   pdfName("DeviceRGB"),
		},
		"Contents": contents,
	}
	if 0 < len(w.annots) {
		page["Annots"] = w.annots
	}
	return w.pdf.writeObject(page)
}

// SetAlpha sets the transparency value.
func (w *pdfPageWriter) SetAlpha(alpha float64) {
	if alpha != w.alpha {
		gs := w.getOpacityGS(alpha)
		_, _ = fmt.Fprintf(w, " /%v gs", gs)
		w.alpha = alpha
	}
}

// SetFill sets the filling paint.
func (w *pdfPageWriter) SetFill(fill canvas.Paint, m canvas.Matrix) {
	if fill.IsPattern() {
		// TODO
	} else if fill.IsGradient() {
		_, _ = fmt.Fprintf(w, " /Pattern cs /%v scn", w.getPattern(fill.Gradient, m))
	} else {
		a := float64(fill.Color.A) / 255.0
		if fill.Equal(w.fill) {
			// Stroke and image paints may change the shared opacity even when
			// the cached fill color is unchanged.
			w.SetAlpha(a)
			return
		} else if fill.Color.A == 0 {
			_, _ = fmt.Fprintf(w, " 0 g")
		} else if fill.Color.R == fill.Color.G && fill.Color.R == fill.Color.B {
			_, _ = fmt.Fprintf(w, " %v g", dec(float64(fill.Color.R)/255.0/a))
		} else {
			_, _ = fmt.Fprintf(w, " %v %v %v rg", dec(float64(fill.Color.R)/255.0/a), dec(float64(fill.Color.G)/255.0/a), dec(float64(fill.Color.B)/255.0/a))
		}
		w.SetAlpha(a)
	}
	w.fill = fill
}

// SetStroke sets the stroking paint.
func (w *pdfPageWriter) SetStroke(stroke canvas.Paint, m canvas.Matrix) {
	if stroke.IsPattern() {
		// TODO
	} else if stroke.IsGradient() {
		// TODO: should we unset CS?
		_, _ = fmt.Fprintf(w, " /Pattern CS /%v SCN", w.getPattern(stroke.Gradient, m))
	} else {
		a := float64(stroke.Color.A) / 255.0
		if stroke.Equal(w.stroke) {
			// Restore opacity independently of the cached stroking color.
			w.SetAlpha(a)
			return
		} else if stroke.Color.A == 0 {
			_, _ = fmt.Fprintf(w, " 0 G")
		} else if stroke.Color.R == stroke.Color.G && stroke.Color.R == stroke.Color.B {
			_, _ = fmt.Fprintf(w, " %v G", dec(float64(stroke.Color.R)/255.0/a))
		} else {
			_, _ = fmt.Fprintf(w, " %v %v %v RG", dec(float64(stroke.Color.R)/255.0/a), dec(float64(stroke.Color.G)/255.0/a), dec(float64(stroke.Color.B)/255.0/a))
		}
		w.SetAlpha(a)
	}
	w.stroke = stroke
}

// SetLineWidth sets the stroke width.
func (w *pdfPageWriter) SetLineWidth(lineWidth float64) {
	if lineWidth != w.lineWidth {
		_, _ = fmt.Fprintf(w, " %v w", dec(lineWidth))
		w.lineWidth = lineWidth
	}
}

// SetLineCap sets the stroke cap type.
func (w *pdfPageWriter) SetLineCap(capper canvas.Capper) {
	var lineCap int
	if _, ok := capper.(canvas.ButtCapper); ok {
		lineCap = 0
	} else if _, ok := capper.(canvas.RoundCapper); ok {
		lineCap = 1
	} else if _, ok := capper.(canvas.SquareCapper); ok {
		lineCap = 2
	} else {
		panic("PDF: line cap not support")
	}
	if lineCap != w.lineCap {
		_, _ = fmt.Fprintf(w, " %d J", lineCap)
		w.lineCap = lineCap
	}
}

// SetLineJoin sets the stroke join type.
func (w *pdfPageWriter) SetLineJoin(joiner canvas.Joiner) {
	var lineJoin int
	var miterLimit float64
	if _, ok := joiner.(canvas.BevelJoiner); ok {
		lineJoin = 2
	} else if _, ok := joiner.(canvas.RoundJoiner); ok {
		lineJoin = 1
	} else if miter, ok := joiner.(canvas.MiterJoiner); ok {
		lineJoin = 0
		if math.IsNaN(miter.Limit) {
			panic("PDF: line join not support")
		} else {
			miterLimit = miter.Limit
		}
	} else {
		panic("PDF: line join not support")
	}
	if lineJoin != w.lineJoin {
		_, _ = fmt.Fprintf(w, " %d j", lineJoin)
		w.lineJoin = lineJoin
	}
	if lineJoin == 0 && miterLimit != w.miterLimit {
		_, _ = fmt.Fprintf(w, " %v M", dec(miterLimit))
		w.miterLimit = miterLimit
	}
}

// SetDashes sets the dash phase and array.
func (w *pdfPageWriter) SetDashes(dashPhase float64, dashArray []float64) {
	repeats := 1
	if len(dashArray)%2 == 1 {
		repeats = 2
	}

	// 实线没有相位。虚线的负相位按整个周期取模，避免逐周期累加。
	if len(dashArray) == 0 {
		dashPhase = 0
	} else if dashPhase < 0.0 {
		totalLength := 0.0
		for _, dash := range dashArray {
			totalLength += dash
		}
		totalLength *= float64(repeats)
		if totalLength > 0 {
			dashPhase = math.Mod(dashPhase, totalLength)
			if dashPhase < 0 {
				dashPhase += totalLength
			} else {
				dashPhase = 0 // 将整周期余数的负零写成零。
			}
		} else {
			dashArray, dashPhase = nil, 0
		}
	}

	n := len(dashArray)
	if dashPhase == w.dashPhase && len(w.dashes) == n*repeats &&
		slices.Equal(w.dashes[:n], dashArray) && (repeats == 1 || slices.Equal(w.dashes[n:], dashArray)) {
		return
	}
	// 缓存只读副本，使 q/Q 可以共享它，调用方仍可复用原切片。
	w.dashes = slices.Repeat(dashArray, repeats)
	w.dashPhase = dashPhase
	if n == 0 {
		_, _ = w.WriteString(" [] 0 d")
		return
	}
	_, _ = fmt.Fprintf(w, " [%v", dec(w.dashes[0]))
	for _, dash := range w.dashes[1:] {
		_, _ = fmt.Fprintf(w, " %v", dec(dash))
	}
	_, _ = fmt.Fprintf(w, "] %v d", dec(dashPhase))
}

func (w *pdfPageWriter) getOpacityGS(a float64) pdfName {
	if name, ok := w.graphicsStates[a]; ok {
		return name
	}
	name := pdfName(fmt.Sprintf("A%d", len(w.graphicsStates)))
	w.graphicsStates[a] = name

	if _, ok := w.resources["ExtGState"]; !ok {
		w.resources["ExtGState"] = pdfDict{}
	}
	w.resources["ExtGState"].(pdfDict)[name] = pdfDict{
		"CA": a,
		"ca": a,
	}
	return name
}
