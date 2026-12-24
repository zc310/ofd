// Package pptx 生成固定版式的 PPTX 演示文稿：每页 OFD 渲染为一张幻灯片图片，
// 可选叠加透明文字层。包结构复用 internal/ooxml。
package pptx

import (
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"time"

	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/ooxml"
)

const (
	nsPML  = "http://schemas.openxmlformats.org/presentationml/2006/main"
	nsRels = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsA    = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsP    = "http://schemas.openxmlformats.org/presentationml/2006/main"
	nsR    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

// 包级错误。动态细节用 %w 包装，便于调用方用 errors.Is 匹配。
var (
	errNilOutput            = errors.New("未设置 PPTX 输出参数")
	errNoSlides             = errors.New("没有可写入 PPTX 的页面")
	errInvalidSlideSize     = errors.New("PPTX 幻灯片尺寸无效")
	errInvalidPageSlideSize = errors.New("幻灯片尺寸无效")
	errMissingSlideImage    = errors.New("幻灯片缺少图像")
)

// Options 控制 PPTX 文档级设置。
type Options struct {
	Title string
	// Created 与 Modified 写入 docProps/core.xml；为零值时省略时间戳，
	// 使同一输入产出字节相同的包。
	Created  time.Time
	Modified time.Time
}

// TextRun 是幻灯片上的一个透明可选中文本片段。
type TextRun struct {
	Text     string
	XMM      float64
	YMM      float64
	WidthMM  float64
	HeightMM float64
	FontMM   float64
	Bold     bool
	Italic   bool
	Angle    float64
}

// Slide 描述一页幻灯片。
type Slide struct {
	// WidthMM 与 HeightMM 是页面图像在幻灯片上的显示尺寸（毫米）。
	WidthMM  float64
	HeightMM float64
	// OffsetXMM/OffsetYMM 是图像左上角在幻灯片上的偏移（毫米）。
	OffsetXMM float64
	OffsetYMM float64
	// Image 是页面渲染后的图像，按 PNG 编码写入包中。
	Image image.Image
	// ImagePNG 是已编码的 PNG 字节；非空时优先使用，避免重复编码。
	ImagePNG []byte
	// Name 是图片名称，仅用于关系和部件命名。
	Name string
	// Texts 是叠加在页面图像上的透明文字层，用于复制/检索。
	Texts []TextRun
}

// Write 将幻灯片序列写为 PPTX。
func Write(output io.Writer, options Options, slideWidthMM, slideHeightMM float64, slides []Slide) error {
	if output == nil {
		return errNilOutput
	}
	if len(slides) == 0 {
		return errNoSlides
	}
	if !(slideWidthMM > 0) || !(slideHeightMM > 0) {
		return errInvalidSlideSize
	}
	for i, slide := range slides {
		if !(slide.WidthMM > 0) || !(slide.HeightMM > 0) {
			return fmt.Errorf("第%d页%w", i+1, errInvalidPageSlideSize)
		}
		if slide.Image == nil && len(slide.ImagePNG) == 0 {
			return fmt.Errorf("第%d页%w", i+1, errMissingSlideImage)
		}
	}

	pkg := ooxml.NewPackage(output)
	pkg.SetMainDocument("ppt/presentation.xml")
	pkg.AddDefault("png", ooxml.MIMEImagePNG)
	pkg.AddOverride("/ppt/presentation.xml", "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml")
	pkg.AddOverride("/ppt/slideMasters/slideMaster1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml")
	pkg.AddOverride("/ppt/slideLayouts/slideLayout1.xml", "application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml")
	pkg.AddOverride("/ppt/theme/theme1.xml", "application/vnd.openxmlformats-officedocument.theme+xml")
	for i := range slides {
		pkg.AddOverride(fmt.Sprintf("/ppt/slides/slide%d.xml", i+1), "application/vnd.openxmlformats-officedocument.presentationml.slide+xml")
	}
	if options.Title != "" || !options.Created.IsZero() || !options.Modified.IsZero() {
		pkg.SetCoreProperties(ooxml.CoreProperties{
			Title:    options.Title,
			Created:  options.Created,
			Modified: options.Modified,
		})
	}

	w := &writer{pkg: pkg, slides: slides, slideWidthMM: slideWidthMM, slideHeightMM: slideHeightMM}
	if err := w.write(); err != nil {
		_ = pkg.Close()
		return err
	}
	return pkg.Close()
}

type writer struct {
	pkg           *ooxml.Package
	slides        []Slide
	slideWidthMM  float64
	slideHeightMM float64
}

func (w *writer) write() error {
	if err := w.pkg.WriteContentTypes(); err != nil {
		return err
	}
	if err := w.pkg.WriteRootRels(); err != nil {
		return err
	}
	if err := w.writePresentation(); err != nil {
		return err
	}
	if err := w.writePresentationRels(); err != nil {
		return err
	}
	if err := w.writeSlideMaster(); err != nil {
		return err
	}
	if err := w.writeSlideMasterRels(); err != nil {
		return err
	}
	if err := w.writeSlideLayout(); err != nil {
		return err
	}
	if err := w.writeSlideLayoutRels(); err != nil {
		return err
	}
	if err := w.writeTheme(); err != nil {
		return err
	}
	for i, slide := range w.slides {
		if err := w.writeSlide(i+1, slide); err != nil {
			return err
		}
		if err := w.writeSlideRels(i + 1); err != nil {
			return err
		}
		if err := w.writeSlideImage(i+1, slide); err != nil {
			return err
		}
	}
	if err := w.pkg.WriteCoreProperties(); err != nil {
		return err
	}
	return nil
}

func (w *writer) writePresentation() error {
	type sldSz struct {
		Cx   int64  `xml:"cx,attr"`             //nolint:tagliatelle // OOXML 标签遵循 ECMA-376
		Cy   int64  `xml:"cy,attr"`             //nolint:tagliatelle // OOXML 标签遵循 ECMA-376
		Type string `xml:"type,attr,omitempty"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376
	}
	type sldID struct {
		ID  int    `xml:"id,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376
		RID string `xml:"r:id,attr"`
	}
	type sldIDLst struct {
		Items []sldID `xml:"p:sldId"`
	}
	type sldMasterID struct {
		ID  int    `xml:"id,attr"` //nolint:tagliatelle // OOXML 标签遵循 ECMA-376
		RID string `xml:"r:id,attr"`
	}
	type sldMasterIDLst struct {
		Items []sldMasterID `xml:"p:sldMasterId"`
	}
	type presentation struct {
		XMLName   xml.Name       `xml:"p:presentation"`
		XmlnsP    string         `xml:"xmlns:p,attr"`
		XmlnsA    string         `xml:"xmlns:a,attr"`
		XmlnsR    string         `xml:"xmlns:r,attr"`
		MasterIDs sldMasterIDLst `xml:"p:sldMasterIdLst"`
		SlideIDs  sldIDLst       `xml:"p:sldIdLst"`
		SlideSize sldSz          `xml:"p:sldSz"`
		NotesSize sldSz          `xml:"p:notesSz"`
	}
	cx := ooxml.EMU(w.slideWidthMM)
	cy := ooxml.EMU(w.slideHeightMM)
	p := presentation{
		XmlnsP:    nsPML,
		XmlnsA:    nsA,
		XmlnsR:    nsRels,
		MasterIDs: sldMasterIDLst{Items: []sldMasterID{{ID: 2147483648, RID: "rId1"}}},
		SlideSize: sldSz{Cx: cx, Cy: cy},
		NotesSize: sldSz{Cx: cy, Cy: cx},
	}
	for i := range w.slides {
		p.SlideIDs.Items = append(p.SlideIDs.Items, sldID{ID: 256 + i, RID: fmt.Sprintf("rId%d", i+2)})
	}
	return w.pkg.WriteXML("ppt/presentation.xml", p)
}

func (w *writer) writePresentationRels() error {
	rels := make([]ooxml.Relationship, 0, 1+len(w.slides))
	rels = append(rels, ooxml.Relationship{
		ID:     "rId1",
		Type:   "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster",
		Target: "slideMasters/slideMaster1.xml",
	})
	for i := range w.slides {
		rels = append(rels, ooxml.Relationship{
			ID:     fmt.Sprintf("rId%d", i+2),
			Type:   "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide",
			Target: fmt.Sprintf("slides/slide%d.xml", i+1),
		})
	}
	return w.pkg.WriteRelationships("ppt/_rels/presentation.xml.rels", rels)
}

func (w *writer) writeSlideMaster() error {
	return w.pkg.WriteXML("ppt/slideMasters/slideMaster1.xml", newSlideMaster())
}

func (w *writer) writeSlideMasterRels() error {
	return w.pkg.WriteRelationships("ppt/slideMasters/_rels/slideMaster1.xml.rels", []ooxml.Relationship{
		{ID: "rId1", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout", Target: "../slideLayouts/slideLayout1.xml"},
		{ID: "rId2", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme", Target: "../theme/theme1.xml"},
	})
}

func (w *writer) writeSlideLayout() error {
	return w.pkg.WriteXML("ppt/slideLayouts/slideLayout1.xml", newSlideLayout())
}

func (w *writer) writeSlideLayoutRels() error {
	return w.pkg.WriteRelationships("ppt/slideLayouts/_rels/slideLayout1.xml.rels", []ooxml.Relationship{
		{ID: "rId1", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster", Target: "../slideMasters/slideMaster1.xml"},
	})
}

func (w *writer) writeTheme() error {
	return w.pkg.WriteRaw("ppt/theme/theme1.xml", []byte(themeXML))
}

func (w *writer) writeSlide(index int, slide Slide) error {
	return w.pkg.WriteXML(fmt.Sprintf("ppt/slides/slide%d.xml", index), newSlide(index, slide))
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func (w *writer) writeSlideRels(index int) error {
	return w.pkg.WriteRelationships(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", index), []ooxml.Relationship{
		{ID: "rId1", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout", Target: "../slideLayouts/slideLayout1.xml"},
		{ID: "rId2", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image", Target: fmt.Sprintf("../media/image%d.png", index)},
	})
}

func (w *writer) writeSlideImage(index int, slide Slide) error {
	if len(slide.ImagePNG) > 0 {
		return w.pkg.WriteRaw(fmt.Sprintf("ppt/media/image%d.png", index), slide.ImagePNG)
	}
	buf := &byteBuffer{}
	if err := media.EncodePNG(buf, slide.Image); err != nil {
		return fmt.Errorf("编码第%d页 PNG 失败: %w", index, err)
	}
	return w.pkg.WriteRaw(fmt.Sprintf("ppt/media/image%d.png", index), buf.Bytes())
}

type byteBuffer struct{ b []byte }

func (b *byteBuffer) Write(p []byte) (int, error) { b.b = append(b.b, p...); return len(p), nil }
func (b *byteBuffer) Bytes() []byte               { return b.b }
