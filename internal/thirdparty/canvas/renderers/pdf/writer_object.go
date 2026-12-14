package pdf

import (
	"bytes"
	"encoding/ascii85"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/klauspost/compress/zlib"
	"github.com/valyala/bytebufferpool"
)

type objectStreamLocation struct {
	stream pdfRef
	index  int
}

func (w *pdfWriter) writeBytes(b []byte) {
	if w.err != nil {
		return
	}
	n, err := w.w.Write(b)
	w.pos += n
	w.err = err
}

func (w *pdfWriter) writeString(s string) {
	if w.err != nil {
		return
	}
	n, err := io.WriteString(w.w, s)
	w.pos += n
	w.err = err
}

func (w *pdfWriter) write(s string, v ...interface{}) {
	if w.err != nil {
		return
	}
	n, err := fmt.Fprintf(w.w, s, v...)
	w.pos += n
	w.err = err
}

type pdfRef int

type pdfName string

type pdfArray []interface{}

type pdfDict map[pdfName]interface{}

type pdfFilter string

type pdfStream struct {
	dict      pdfDict
	stream    []byte
	fastFlate bool
}

const (
	pdfFilterASCII85 pdfFilter = "ASCII85Decode"
	pdfFilterFlate   pdfFilter = "FlateDecode"
	pdfFilterDCT     pdfFilter = "DCTDecode"
	// pdfFilterStoredFlate marks a stream that already holds zlib data: it is written
	// verbatim while the dict still declares FlateDecode.
	pdfFilterStoredFlate pdfFilter = "StoredFlate"
)

func pdfValContinuesName(val any) bool {
	switch val.(type) {
	case string, pdfName, pdfFilter, pdfArray, pdfDict, pdfStream:
		return false
	}
	return true
}

func (w *pdfWriter) writeVal(i interface{}) {
	switch v := i.(type) {
	case bool:
		w.writeString(strconv.FormatBool(v))
	case int:
		w.writeString(strconv.Itoa(v))
	case float64:
		w.writeString(dec(v).String())
	case string:
		v = strings.Replace(v, `\`, `\\`, -1)
		v = strings.Replace(v, `(`, `\(`, -1)
		v = strings.Replace(v, `)`, `\)`, -1)
		w.write("(%v)", v)
	case pdfRef:
		w.write("%v 0 R", v)
	case pdfName:
		w.writeString("/")
		for i := 0; i < len(v); i++ {
			b := v[i]
			if b < 33 || b > 126 || strings.ContainsRune("#%()/<>[]{}", rune(b)) {
				w.write("#%02X", b)
			} else {
				w.writeString(string(b))
			}
		}
	case pdfFilter:
		w.writeString("/" + string(v))
	case pdfArray:
		w.writeString("[")
		for j, val := range v {
			if j != 0 {
				w.writeString(" ")
			}
			w.writeVal(val)
		}
		w.writeString("]")
	case pdfDict:
		w.writeString("<<")
		if val, ok := v["Type"]; ok {
			w.writeString("/Type")
			if pdfValContinuesName(val) {
				w.writeString(" ")
			}
			w.writeVal(val)
		}
		if val, ok := v["Subtype"]; ok {
			w.writeString("/Subtype")
			if pdfValContinuesName(val) {
				w.writeString(" ")
			}
			w.writeVal(val)
		}
		keys := make([]string, 0, len(v))
		for key := range v {
			if key != "Type" && key != "Subtype" {
				keys = append(keys, string(key))
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			w.writeString("/" + key)
			if pdfValContinuesName(v[pdfName(key)]) {
				w.writeString(" ")
			}
			w.writeVal(v[pdfName(key)])
		}
		w.writeString(">>")
	case pdfStream:
		if v.dict == nil {
			v.dict = pdfDict{}
		}

		filters := []pdfFilter{}
		if filter, ok := v.dict["Filter"].(pdfFilter); ok {
			filters = append(filters, filter)
		} else if filterArray, ok := v.dict["Filter"].(pdfArray); ok {
			for _, f := range slices.Backward(filterArray) {
				if filter, ok := f.(pdfFilter); ok {
					filters = append(filters, filter)
				}
			}
		}
		// Rewrite StoredFlate to FlateDecode in the dict (the data is already zlib), but
		// keep StoredFlate in the encoder filter list so the switch below passes the data
		// through untouched. Turning it into Flate here would compress the passthrough
		// data a second time and the decoder would only recover the inner zlib stream,
		// leaving the image blank.
		if named, ok := v.dict["Filter"].(pdfFilter); ok && named == pdfFilterStoredFlate {
			v.dict["Filter"] = pdfFilterFlate
		} else if filterArray, ok := v.dict["Filter"].(pdfArray); ok {
			for i, f := range filterArray {
				if f == pdfFilterStoredFlate {
					filterArray[i] = pdfFilterFlate
				}
			}
		}

		// DCT 图像流本身已是压缩数据，flate 只能勉强再压 ~1.7%，用低级别
		// 即可拿到几乎相同的压缩率，同时省下大量 CPU。
		flateLevel := zlib.DefaultCompression
		if v.fastFlate || slices.Contains(filters, pdfFilterDCT) {
			flateLevel = zlib.BestSpeed
		}

		b := v.stream
		var compressed *bytebufferpool.ByteBuffer
		for _, filter := range filters {
			switch filter {
			case pdfFilterASCII85:
				var encoded bytes.Buffer
				w := ascii85.NewEncoder(&encoded)
				_, _ = w.Write(b)
				_ = w.Close()
				_, _ = fmt.Fprintf(&encoded, "~>")
				if compressed != nil {
					releaseFlateBuffer(compressed)
					compressed = nil
				}
				b = encoded.Bytes()
			case pdfFilterFlate:
				buffer := flateBuffers.Get()
				if w.flateWriter == nil || w.flateLevel != flateLevel {
					releaseFlateWriter(w.flateWriter, w.flateLevel)
					w.flateWriter = acquireFlateWriter(buffer, flateLevel)
					w.flateLevel = flateLevel
				} else {
					w.flateWriter.Reset(buffer)
				}
				_, _ = w.flateWriter.Write(b)
				_ = w.flateWriter.Close()
				// 下一层编码完成后，上一层的输入缓冲区才可归还。
				if compressed != nil {
					releaseFlateBuffer(compressed)
				}
				compressed = buffer
				b = buffer.B
			case pdfFilterStoredFlate:
				// 数据已按 zlib 格式压缩，此层保持字节不变，避免重复压缩。
			default:
				// assume already in the right format
			}
		}

		v.dict["Length"] = len(b)
		w.writeVal(v.dict)
		w.write("stream\n")
		w.writeBytes(b)
		w.write("\nendstream")
		if compressed != nil {
			releaseFlateBuffer(compressed)
		}
	default:
		panic(fmt.Sprintf("unknown PDF type %T", i))
	}
}

func (w *pdfWriter) writeObject(val interface{}) pdfRef {
	// 单页文档避免对象流和交叉引用流的固定开销。
	if dict, ok := val.(pdfDict); ok && w.compress && len(w.pages) > 0 && dict["Type"] == pdfName("Page") {
		return w.writeCompressedPage(dict)
	}
	// newlines before and after obj and endobj are required by PDF/A
	w.objOffsets = append(w.objOffsets, w.pos)
	w.write("%v 0 obj\n", len(w.objOffsets))
	w.writeVal(val)
	w.write("\nendobj\n")
	return pdfRef(len(w.objOffsets))
}

// 页面字典分批写入对象流，避免长文档持有全部页面正文。
func (w *pdfWriter) writeCompressedPage(dict pdfDict) pdfRef {
	w.objOffsets = append(w.objOffsets, 0)
	ref := pdfRef(len(w.objOffsets))
	if w.objectStreamRef == 0 {
		w.objOffsets = append(w.objOffsets, 0)
		w.objectStreamRef = pdfRef(len(w.objOffsets))
	}
	if w.compressedObjects == nil {
		w.compressedObjects = make(map[pdfRef]objectStreamLocation)
	}
	w.compressedObjects[ref] = objectStreamLocation{stream: w.objectStreamRef, index: len(w.objectStreamRefs)}
	w.objectStreamRefs = append(w.objectStreamRefs, ref)
	w.objectStreamOffsets = append(w.objectStreamOffsets, w.objectStreamData.Len())
	tmp := &pdfWriter{w: &w.objectStreamData}
	tmp.writeVal(dict)
	tmp.writeString("\n")
	if len(w.objectStreamRefs) >= 100 {
		w.flushObjectStream()
	}
	return ref
}

func (w *pdfWriter) flushObjectStream() {
	if w.objectStreamRef == 0 {
		return
	}
	var header bytes.Buffer
	for i, ref := range w.objectStreamRefs {
		fmt.Fprintf(&header, "%d %d ", ref, w.objectStreamOffsets[i])
	}
	first := header.Len()
	header.Write(w.objectStreamData.Bytes())
	ref := w.objectStreamRef
	w.objOffsets[ref-1] = w.pos
	w.write("%d 0 obj\n", ref)
	w.writeVal(pdfStream{
		dict:   pdfDict{"Type": pdfName("ObjStm"), "N": len(w.objectStreamRefs), "First": first, "Filter": pdfFilterFlate},
		stream: header.Bytes(),
	})
	w.write("\nendobj\n")
	w.objectStreamRef = 0
	w.objectStreamData.Reset()
	w.objectStreamRefs = w.objectStreamRefs[:0]
	w.objectStreamOffsets = w.objectStreamOffsets[:0]
}

func (w *pdfWriter) writeCrossReferenceStream() {
	w.objOffsets = append(w.objOffsets, w.pos)
	ref := pdfRef(len(w.objOffsets))
	xrefOffset := w.pos
	var entries bytes.Buffer
	entries.WriteByte(0)
	entries.Write(make([]byte, 8))
	entries.Write([]byte{0xff, 0xff})
	for i, offset := range w.objOffsets {
		var entry [11]byte
		if location, ok := w.compressedObjects[pdfRef(i+1)]; ok {
			entry[0] = 2
			binary.BigEndian.PutUint64(entry[1:9], uint64(location.stream))
			binary.BigEndian.PutUint16(entry[9:], uint16(location.index))
		} else {
			entry[0] = 1
			binary.BigEndian.PutUint64(entry[1:9], uint64(offset))
		}
		entries.Write(entry[:])
	}
	w.write("%d 0 obj\n", ref)
	w.writeVal(pdfStream{dict: pdfDict{
		"Type": pdfName("XRef"), "Size": len(w.objOffsets) + 1,
		"Root": pdfRef(1), "Info": pdfRef(2),
		"W": pdfArray{1, 8, 2}, "Filter": pdfFilterFlate,
	}, stream: entries.Bytes()})
	w.write("\nendobj\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
}

// pdfTextString encodes s as a PDF text string.
//
// PDF text strings are byte strings in PDFDocEncoding unless they start with a
// UTF-16BE byte order mark, so non-ASCII text has to be encoded explicitly.
// Writing the UTF-8 bytes directly renders as mojibake in any viewer.
func pdfTextString(s string) string {
	ascii := true
	for _, r := range s {
		if 0x80 <= r {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}

	rs := utf16.Encode([]rune(s))
	b := make([]byte, 2+2*len(rs))
	b[0] = 254
	b[1] = 255
	for i, r := range rs {
		b[2+2*i+0] = byte(r >> 8)
		b[2+2*i+1] = byte(r & 0x00FF)
	}
	return string(b)
}
