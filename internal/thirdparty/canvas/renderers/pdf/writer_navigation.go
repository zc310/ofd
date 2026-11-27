package pdf

import (
	"slices"
	"strings"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// DestKind is a named destination type, matching the PDF destination styles.
type DestKind int

const (
	// DestFit fits the whole page in the window.
	DestFit DestKind = iota
	// DestFitH fits the page height and scrolls to Y.
	DestFitH
	// DestFitV fits the page width and scrolls to X.
	DestFitV
	// DestXYZ scrolls to X, Y and applies Zoom. A Zoom of 0 keeps the current one.
	DestXYZ
	// DestFitR fits the X0, Y0 to X1, Y1 rectangle in the window.
	DestFitR
)

// Dest describes a named destination. Coordinates are in millimetres with the
// origin at the top left of the target page, matching the source formats this is
// fed from; they are converted to PDF's bottom-left origin when written.
//
// Which fields matter depends on Kind: Fit uses none, FitH uses Y, FitV uses X,
// XYZ uses X, Y and Zoom, and FitR uses X0, Y0, X1 and Y1.
type Dest struct {
	Kind           DestKind
	X, Y, Zoom     float64
	X0, Y0, X1, Y1 float64
}

// destArray renders the destination as a PDF array for the given page reference
// and page height. height is needed because the source origin is the top left
// while PDF's is the bottom left.
func (d Dest) destArray(page pdfRef, height float64) pdfArray {
	up := func(v float64) float64 { return (height - v) * ptPerMm }
	switch d.Kind {
	case DestFit:
		return pdfArray{page, pdfName("Fit")}
	case DestFitH:
		return pdfArray{page, pdfName("FitH"), up(d.Y)}
	case DestFitV:
		return pdfArray{page, pdfName("FitV"), d.X * ptPerMm}
	case DestXYZ:
		// ISO 32000-1 section 12.3.2, Table 151: Zoom is dimensionless.
		return pdfArray{page, pdfName("XYZ"), d.X * ptPerMm, up(d.Y), d.Zoom}
	case DestFitR:
		return pdfArray{page, pdfName("FitR"), d.X0 * ptPerMm, up(d.Y1), d.X1 * ptPerMm, up(d.Y0)}
	}
	return pdfArray{page, pdfName("Fit")}
}

type pdfAnchor struct {
	page int
	name string
	rect canvas.Rect
	// dest is set by AddDestToPage and takes precedence over rect. rect stays
	// for the rectangle-based AddAnchor, whose destination type is inferred from
	// the rectangle's shape.
	dest     *Dest
	pageSize float64
}

type pdfOutline struct {
	page  int
	name  string
	level int
	y     float64
	uri   string

	// dest is set by AddOutlineToPage and takes precedence over y. y stays for
	// the AddOutline form, which infers Fit or FitH from whether y is zero.
	dest     *Dest
	pageSize float64

	parent, prev, next, first, last, count int
}

// writeAnchors 写入锚点目标并返回目录所需的名称树；未注册锚点时返回 nil。
func (w *pdfWriter) writeAnchors() pdfDict {
	if len(w.anchors) == 0 {
		return nil
	}
	names := pdfArray{}
	slices.SortFunc(w.anchors, func(a, b pdfAnchor) int {
		return strings.Compare(a.name, b.name) // sort lexically
	})
	for _, anchor := range w.anchors {
		// An anchor registered by AddAnchorToPage may name a page that never
		// got written, for instance when the caller stopped early. The page
		// index is only known to be valid once every page exists, so a
		// dangling anchor is dropped here instead of indexing past w.pages.
		if anchor.page < 0 || len(w.pages) <= anchor.page {
			continue
		}
		var dest pdfArray
		if anchor.dest != nil {
			dest = anchor.dest.destArray(w.pages[anchor.page], anchor.pageSize)
		} else if anchor.rect.X0 == 0.0 && anchor.rect.X1 == 0.0 && anchor.rect.Y0 == 0.0 && anchor.rect.Y1 == 0.0 {
			dest = pdfArray{w.pages[anchor.page], pdfName("Fit")}
		} else if anchor.rect.X0 == 0.0 && anchor.rect.X1 == 0.0 && anchor.rect.Y0 == anchor.rect.Y1 {
			dest = pdfArray{w.pages[anchor.page], pdfName("FitH"), anchor.rect.Y0 * ptPerMm}
		} else if anchor.rect.Y0 == 0.0 && anchor.rect.Y1 == 0.0 && anchor.rect.X0 == anchor.rect.X1 {
			dest = pdfArray{w.pages[anchor.page], pdfName("FitV"), anchor.rect.X0 * ptPerMm}
		} else if anchor.rect.X0 == anchor.rect.X1 || anchor.rect.Y0 == anchor.rect.Y1 {
			dest = pdfArray{w.pages[anchor.page], pdfName("XYZ"), anchor.rect.X0 * ptPerMm, anchor.rect.Y0 * ptPerMm, 0}
		} else {
			dest = pdfArray{w.pages[anchor.page], pdfName("FitR"), anchor.rect.X0 * ptPerMm, anchor.rect.Y0 * ptPerMm, anchor.rect.X1 * ptPerMm, anchor.rect.Y1 * ptPerMm}
		}
		names = append(names, anchor.name, w.writeObject(pdfDict{
			"D": dest,
		}))
	}
	return pdfDict{
		"Dests": pdfDict{
			"Names": names,
		},
	}
}

// validOutlines drops entries whose target page was never written, together with
// their descendants.
//
// AddOutlineToPage accepts a page index that does not exist yet, and the index is
// only checkable once every page exists, so a caller that stopped early can leave
// entries behind. Filtering before the tree is built keeps the positional object
// references contiguous; dropping a parent would otherwise leave its children
// pointing at a level the tree builder treats as disconnected and skips.
func (w *pdfWriter) validOutlines() []pdfOutline {
	kept := make([]pdfOutline, 0, len(w.outlines))
	skipDepth := -1
	for _, entry := range w.outlines {
		if skipDepth >= 0 {
			if entry.level > skipDepth {
				continue
			}
			skipDepth = -1
		}
		if entry.uri == "" && (entry.page < 0 || len(w.pages) <= entry.page) {
			skipDepth = entry.level
			continue
		}
		kept = append(kept, entry)
	}
	return kept
}

func (w *pdfWriter) writeOutlines() (pdfRef, bool) {
	if len(w.outlines) == 0 {
		return 0, false
	}
	w.outlines = w.validOutlines()
	if len(w.outlines) == 0 {
		return 0, false
	}
	last := -1       // last top-level
	stack := []int{} // index into outlines and refs
	firstRef := pdfRef(len(w.objOffsets) + 1)
	for i := range w.outlines {
		if w.outlines[i].level == 0 {
			w.outlines[i].prev = last
			if last != -1 {
				w.outlines[last].next = i
			}
			stack = append(stack[:0], i)
			last = i
		} else if len(stack) == 0 || w.outlines[stack[len(stack)-1]].level+1 < w.outlines[i].level {
			continue // ignore disconnected level
		} else {
			for w.outlines[i].level <= w.outlines[stack[len(stack)-1]].level {
				w.outlines[stack[len(stack)-2]].count += w.outlines[stack[len(stack)-1]].count
				stack = stack[:len(stack)-1]
			}
			parent := stack[len(stack)-1]
			w.outlines[i].parent = parent
			if w.outlines[parent].first == -1 {
				w.outlines[parent].first = i
			} else if prev := w.outlines[parent].last; prev != -1 {
				w.outlines[i].prev = prev
				w.outlines[prev].next = i
			}
			w.outlines[parent].last = i
			w.outlines[parent].count++
			stack = append(stack, i)
		}
	}
	for 1 < len(stack) {
		w.outlines[stack[len(stack)-2]].count += w.outlines[stack[len(stack)-1]].count
		stack = stack[:len(stack)-1]
	}
	for i := range w.outlines {
		outline := pdfDict{
			"Title": pdfTextString(w.outlines[i].name),
		}
		entry := &w.outlines[i]
		if entry.uri != "" {
			outline["A"] = pdfDict{"S": pdfName("URI"), "URI": entry.uri}
		} else if entry.dest != nil {
			outline["Dest"] = entry.dest.destArray(w.pages[entry.page], entry.pageSize)
		} else if entry.y == 0.0 {
			outline["Dest"] = pdfArray{w.pages[entry.page], pdfName("Fit")}
		} else {
			outline["Dest"] = pdfArray{w.pages[entry.page], pdfName("FitH"), entry.y * ptPerMm}
		}
		if w.outlines[i].parent != -1 {
			outline["Parent"] = firstRef + pdfRef(w.outlines[i].parent)
		}
		if w.outlines[i].prev != -1 {
			outline["Prev"] = firstRef + pdfRef(w.outlines[i].prev)
		}
		if w.outlines[i].next != -1 {
			outline["Next"] = firstRef + pdfRef(w.outlines[i].next)
		}
		if w.outlines[i].first != -1 {
			outline["First"] = firstRef + pdfRef(w.outlines[i].first)
		}
		if w.outlines[i].last != -1 {
			outline["Last"] = firstRef + pdfRef(w.outlines[i].last)
		}
		if w.outlines[i].count != 0 {
			outline["Count"] = w.outlines[i].count
		}
		w.writeObject(outline)
	}
	if last == -1 {
		return 0, false
	}
	return w.writeObject(pdfDict{
		"Type":  pdfName("Outlines"),
		"First": firstRef,
		"Last":  firstRef + pdfRef(last),
		"Count": len(w.outlines),
	}), true
}

// AddAnchor adds an anchor to which a link can point.
func (w *pdfPageWriter) AddAnchor(name string, rect canvas.Rect) {
	w.pdf.anchors = append(w.pdf.anchors, pdfAnchor{page: len(w.pdf.pages), name: name, rect: rect})
}

// AddLink adds a local or external link. Local links are # + anchor name (see AddAnchor).
func (w *pdfPageWriter) AddLink(uri string, rect canvas.Rect) {
	annot := pdfDict{
		"Type":    pdfName("Annot"),
		"Subtype": pdfName("Link"),
		"Border":  pdfArray{0, 0, 0},
		"Rect":    pdfArray{rect.X0 * ptPerMm, rect.Y0 * ptPerMm, rect.X1 * ptPerMm, rect.Y1 * ptPerMm},
	}
	if 0 < len(uri) && uri[0] == '#' {
		// local link; the destination is named, so it must be written as a name
		// object. PDF 32000-2 table 176 only accepts a name here, while 32000-1
		// table 173 also allowed a byte string. The name tree key is a string
		// either way and both forms compare equal by value.
		annot["Dest"] = pdfName(uri[1:])
	} else {
		annot["Contents"] = uri
		annot["A"] = pdfDict{
			"S":   pdfName("URI"),
			"URI": uri,
		}
	}
	w.annots = append(w.annots, annot)
}

// AddOutline adds an outline element.
func (w *pdfPageWriter) AddOutline(name string, level int, y float64) {
	w.pdf.outlines = append(w.pdf.outlines, pdfOutline{
		page:   len(w.pdf.pages),
		name:   name,
		level:  level,
		y:      y,
		parent: -1,
		prev:   -1,
		next:   -1,
		first:  -1,
		last:   -1,
	})
}
