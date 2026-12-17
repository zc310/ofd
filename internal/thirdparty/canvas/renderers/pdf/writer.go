package pdf

import (
	"bytes"
	"image"
	"io"
	"time"

	"github.com/klauspost/compress/zlib"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// TODO: Invalid graphics transparency, Group has a transparency S entry or the S entry is null
// TODO: Invalid Color space, The operator "g" can't be used without Color Profile

type pdfWriter struct {
	w   io.Writer
	err error

	pos                 int
	objOffsets          []int
	pages               []pdfRef
	objectStreamRef     pdfRef
	objectStreamData    bytes.Buffer
	objectStreamRefs    []pdfRef
	objectStreamOffsets []int
	compressedObjects   map[pdfRef]objectStreamLocation

	page            *pdfPageWriter
	fontSubset      map[*canvas.Font]*pdfFontSubsetter
	fontsH          map[*canvas.Font]pdfRef
	fontsV          map[*canvas.Font]pdfRef
	fontsStd        map[*canvas.Font]pdfRef
	fontsOtherH     map[*canvas.Font]map[int]pdfRef
	fontsOtherV     map[*canvas.Font]map[int]pdfRef
	fontOtherSubset map[*canvas.Font]*pdfFontSubsetter
	externalFonts   map[pdfExternalFontKey]*canvas.Font
	externalNames   map[*canvas.Font]pdfExternalReference
	images          map[image.Image]pdfRef
	forms           map[*canvas.Canvas]pdfRef
	formBytes       int64
	// flateWriter 使用项目已有的优化 zlib 编码器；复用状态，输出仍是标准 FlateDecode。
	flateWriter       *zlib.Writer
	flateLevel        int
	pngAlpha          *pngAlphaDecoder
	anchors           []pdfAnchor
	outlines          []pdfOutline
	compress          bool
	subset            bool
	omitExternalFonts bool
	title             string
	subject           string
	keywords          string
	author            string
	creator           string
	producer          string
	creationDate      string
	modDate           string
	omitCreationDate  bool
	lang              string

	// Gradient functions depend only on the function dictionary, not geometry or
	// transforms, and can be shared across pages and Forms in this document.
	gradientFunctions     map[string]pdfRef
	gradientFunctionBytes int

	// textBuf 复用文字编码缓冲区；WriteText 同步执行，不跨文档共享。
	textBuf       []byte
	externalCache *[256]externalGlyphEntry
	cjkFont       *canvas.Font
	isCJK         bool
}

func newPDFWriter(writer io.Writer) *pdfWriter {
	w := &pdfWriter{
		w:               writer,
		objOffsets:      []int{0, 0, 0}, // catalog, metadata, page tree
		fontSubset:      map[*canvas.Font]*pdfFontSubsetter{},
		fontsH:          map[*canvas.Font]pdfRef{},
		fontsV:          map[*canvas.Font]pdfRef{},
		fontsStd:        map[*canvas.Font]pdfRef{},
		fontsOtherH:     map[*canvas.Font]map[int]pdfRef{},
		fontsOtherV:     map[*canvas.Font]map[int]pdfRef{},
		fontOtherSubset: map[*canvas.Font]*pdfFontSubsetter{},
		externalFonts:   map[pdfExternalFontKey]*canvas.Font{},
		externalNames:   map[*canvas.Font]pdfExternalReference{},
		images:          map[image.Image]pdfRef{},
		compress:        true,
		subset:          true,
	}

	w.write("%%PDF-1.7\n%%Ŧǟċơ\n")
	return w
}

// SetCompression enable the compression of the streams.
func (w *pdfWriter) SetCompression(compress bool) {
	w.compress = compress
}

// SetFontSubsetting enables the subsetting of embedded fonts.
func (w *pdfWriter) SetFontSubsetting(subset bool) {
	w.subset = subset
}

// SetTitle sets the document's title.
func (w *pdfWriter) SetTitle(title string) {
	w.title = title
}

// SetSubject sets the document's subject.
func (w *pdfWriter) SetSubject(subject string) {
	w.subject = subject
}

// SetKeywords sets the document's keywords.
func (w *pdfWriter) SetKeywords(keywords string) {
	w.keywords = keywords
}

// SetAuthor sets the document's author.
func (w *pdfWriter) SetAuthor(author string) {
	w.author = author
}

// SetCreator sets the document's creator.
func (w *pdfWriter) SetCreator(creator string) {
	w.creator = creator
}

// SetProducer 设置 PDF 信息字典中的生产者；空值保留默认生产者。
func (w *pdfWriter) SetProducer(producer string) {
	if producer != "" {
		w.producer = producer
	}
}

// SetLang sets the document's language.
func (w *pdfWriter) SetLang(lang string) {
	w.lang = lang
}

// Close finished the document.
func (w *pdfWriter) Close() error {
	defer func() {
		w.forms = nil
		w.formBytes = 0
		w.gradientFunctions = nil
		w.gradientFunctionBytes = 0
		releaseFlateWriter(w.flateWriter, w.flateLevel)
		w.flateWriter = nil
		w.pngAlpha = nil
		w.textBuf = nil
		w.externalCache = nil
		w.cjkFont = nil
		w.externalFonts = nil
		w.externalNames = nil
	}()
	if w.page != nil {
		w.pages = append(w.pages, w.page.writePage(pdfRef(3)))
	}
	w.flushObjectStream()

	kids := pdfArray{}
	for _, page := range w.pages {
		kids = append(kids, page)
	}

	// write fonts
	w.writeFonts(w.fontsH, false)
	w.writeFonts(w.fontsV, true)
	w.writeOtherFonts(w.fontsOtherH)
	w.writeOtherFonts(w.fontsOtherV)

	// document catalog
	catalog := pdfDict{
		"Type":  pdfName("Catalog"),
		"Pages": pdfRef(3),
		// TODO: add metadata?
	}

	if names := w.writeAnchors(); names != nil {
		catalog["Names"] = names
	}

	if ref, ok := w.writeOutlines(); ok {
		catalog["Outlines"] = ref
	}

	// document info
	producer := w.producer
	if producer == "" {
		producer = "tdewolff/canvas"
	}
	info := pdfDict{"Producer": producer}
	if w.creationDate != "" {
		info["CreationDate"] = w.creationDate
	} else if !w.omitCreationDate {
		info["CreationDate"] = time.Now().Format("D:20060102150405Z0700")
	}
	if w.modDate != "" {
		info["ModDate"] = w.modDate
	}

	if w.title != "" {
		info["Title"] = pdfTextString(w.title)
	}
	if w.subject != "" {
		info["Subject"] = pdfTextString(w.subject)
	}
	if w.keywords != "" {
		info["Keywords"] = pdfTextString(w.keywords)
	}
	if w.author != "" {
		info["Author"] = pdfTextString(w.author)
	}
	if w.creator != "" {
		info["Creator"] = pdfTextString(w.creator)
	}
	if w.lang != "" {
		catalog["Lang"] = pdfTextString(w.creator)
	}

	// document catalog
	w.objOffsets[0] = w.pos
	w.write("%v 0 obj\n", 1)
	w.writeVal(catalog)
	w.write("\nendobj\n")

	// document info
	w.objOffsets[1] = w.pos
	w.write("%v 0 obj\n", 2)
	w.writeVal(info)
	w.write("\nendobj\n")

	// page tree
	w.objOffsets[2] = w.pos
	w.write("%v 0 obj\n", 3)
	w.writeVal(pdfDict{
		"Type":  pdfName("Pages"),
		"Kids":  pdfArray(kids),
		"Count": len(kids),
	})
	w.write("\nendobj\n")

	if len(w.compressedObjects) != 0 {
		w.writeCrossReferenceStream()
		return w.err
	}
	xrefOffset := w.pos
	w.write("xref\n0 %d\n0000000000 65535 f \n", len(w.objOffsets)+1)
	for _, objOffset := range w.objOffsets {
		w.write("%010d 00000 n \n", objOffset)
	}
	w.write("trailer\n")
	w.writeVal(pdfDict{
		"Root": pdfRef(1),
		"Size": len(w.objOffsets) + 1,
		"Info": pdfRef(2),
		// TODO: write document ID
	})
	w.write("\nstartxref\n%v\n%%%%EOF\n", xrefOffset)
	return w.err
}
