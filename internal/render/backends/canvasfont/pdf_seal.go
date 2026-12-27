package canvasfont

import (
	"encoding/binary"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/zc310/ofd/internal/render/drawing"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/font"
	"github.com/zc310/ofd/pkg/spec"
)

// PDFSealFont 为单字体的小型矢量印章收集横排汉字，返回仅本次绘制可用的查询。
// 轮廓视图不进入普通字体表，不能供其他页面或嵌入字体复用。
func (p *Fonts) PDFSealFont(content *spec.Content) func(spec.TextObject) drawing.FontFamily {
	if !systemFontLookupUsable() || runtime.GOOS == "android" || p.Document == nil || len(content.Layer) > 16 {
		return nil
	}
	var id spec.StRefID
	var text strings.Builder
	for _, layer := range content.Layer {
		if layer == nil || len(layer.Items) > 256 {
			return nil
		}
		for _, item := range layer.Items {
			o := item.Text
			if o == nil {
				continue
			}
			if id != 0 && id != o.Font || !sealRun(*o) {
				return nil
			}
			id = o.Font
			value := o.TextCode[0].Value
			if len(value) > 768-text.Len() {
				return nil
			}
			for _, r := range value {
				if r < 0x4e00 || r > 0x9fff {
					return nil
				}
			}
			text.WriteString(value)
		}
	}
	if text.Len() == 0 {
		return nil
	}
	var family *canvas.FontFamily
	var tried bool
	return func(o spec.TextObject) drawing.FontFamily {
		if o.Font != id || !sealRun(o) || !strings.Contains(text.String(), o.TextCode[0].Value) {
			return nil
		}
		if !tried {
			tried = true
			family = p.loadSealFont(id, text.String())
		}
		if family == nil {
			return nil
		}
		return family
	}
}

func sealRun(o spec.TextObject) bool {
	return o.Font != 0 && len(o.TextCode) == 1 && len(o.CGTransform) == 0 &&
		!o.Italic && (o.Weight == 0 || o.Weight == 400) && o.CharDirection == 0 && o.ReadDirection == 0
}

func (p *Fonts) loadSealFont(id spec.StRefID, text string) *canvas.FontFamily {
	p.mu.Lock()
	skip := p.isClosed() || p.Fonts[id] != nil || len(p.fallbackFaces) != 0 || len(p.glyphMappings[id]) != 0
	p.mu.Unlock()
	if skip {
		return nil
	}
	ft := p.GetFont(spec.StID(id))
	if ft == nil || ft.FontFile != "" || ft.Bold || ft.Italic || ft.FixedWidth || ft.FontName == "" {
		return nil
	}
	return p.loadPDFSystemFont(ft, text)
}

func (p *Fonts) loadPDFSystemFont(ft *spec.Font, text string) *canvas.FontFamily {
	meta, ok := canvas.FindSystemFontFace(ft.FontName, canvas.FontRegular)
	if !ok || meta.Italic() || meta.Weight() != font.Regular {
		return nil
	}
	key, ok := systemFontKeyForFile(meta.Filename, drawing.FontRegular)
	if !ok || key.size < 2<<20 || key.size > 1<<30 {
		return nil
	}
	key.face, key.sealText, key.metricsOnly = meta.Index, text, text == ""
	family, ok := loadCachedFont(p, key, ft.FontName, func(f *canvas.FontFamily) error {
		file, err := os.Open(key.path)
		if err != nil {
			return err
		}
		defer file.Close()
		if err := loadPDFTables(f, file, key.size, key.face, text); err != nil {
			return err
		}
		if info, err := file.Stat(); err != nil || info.Size() != key.size || info.ModTime().UnixNano() != key.mtime {
			return errDiskFontChanged
		}
		return nil
	})
	if !ok {
		return nil
	}
	return family
}

// 仅允许不含替换或只有竖排特性的字体，避免横排整形引用未读入的 GID。
func sealShapingSupported(tables map[string][]byte) bool {
	if tables["morx"] != nil || tables["mort"] != nil {
		return false
	}
	gsub := tables["GSUB"]
	if gsub == nil {
		return true
	}
	be := binary.BigEndian
	if len(gsub) < 10 || be.Uint32(gsub) != 0x10000 {
		return false
	}
	start := int(be.Uint16(gsub[6:]))
	if start < 10 || start+2 > len(gsub) {
		return false
	}
	count := int(be.Uint16(gsub[start:]))
	for i := range count {
		pos := start + 2 + i*6
		if pos+6 > len(gsub) {
			return false
		}
		switch string(gsub[pos : pos+4]) {
		case "vert", "vrt2":
		default:
			return false
		}
	}
	return true
}

// 按 OpenType glyf / loca 保留原编号，未选字形的相邻偏移相同。
func collectSealOutlines(f *font.SFNT, text string, src *io.SectionReader, offset func(int) int64) error {
	count := int(f.Maxp.NumGlyphs)
	selected := make([]bool, count)
	for _, r := range text {
		id := int(f.GlyphIndex(r))
		if id == 0 || id >= count {
			return errPDFMetrics
		}
		selected[id] = true
	}
	loca := f.Tables["loca"]
	var data []byte
	for i := 0; i <= count; i++ {
		if f.Head.IndexToLocFormat == 0 {
			if len(data)%2 != 0 || len(data)/2 > 65535 {
				return errPDFMetrics
			}
			binary.BigEndian.PutUint16(loca[2*i:], uint16(len(data)/2))
		} else {
			binary.BigEndian.PutUint32(loca[4*i:], uint32(len(data)))
		}
		if i == count || !selected[i] {
			continue
		}
		start, end := offset(i), offset(i+1)
		if end-start < 10 || end > src.Size() || end-start > 1<<20-int64(len(data)) {
			return errPDFMetrics
		}
		glyph := make([]byte, end-start)
		if _, err := src.ReadAt(glyph, start); err != nil || glyph[0]&0x80 != 0 {
			return errPDFMetrics
		}
		data = append(data, glyph...)
	}
	f.Tables["glyf"] = data
	return nil
}
