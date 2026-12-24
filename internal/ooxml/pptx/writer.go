// Package pptx 生成固定版式的 PPTX 演示文稿：每页 OFD 渲染为一张幻灯片图片，
// 可选叠加透明文字层。包结构复用 internal/ooxml。
package pptx

import (
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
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
	data := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<p:sldMaster xmlns:p="%s" xmlns:a="%s" xmlns:r="%s">
  <p:cSld>
    <p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>
    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>
    </p:spTree>
  </p:cSld>
  <p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>
  <p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst>
  <p:txStyles>
    <p:titleStyle><a:lvl1pPr algn="ctr"><a:defRPr sz="4400"/></a:lvl1pPr></p:titleStyle>
    <p:bodyStyle><a:lvl1pPr><a:defRPr sz="3200"/></a:lvl1pPr></p:bodyStyle>
    <p:otherStyle><a:lvl1pPr><a:defRPr sz="2000"/></a:lvl1pPr></p:otherStyle>
  </p:txStyles>
</p:sldMaster>`, nsP, nsA, nsR)
	return w.pkg.WriteRaw("ppt/slideMasters/slideMaster1.xml", []byte(data))
}

func (w *writer) writeSlideMasterRels() error {
	return w.pkg.WriteRelationships("ppt/slideMasters/_rels/slideMaster1.xml.rels", []ooxml.Relationship{
		{ID: "rId1", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideLayout", Target: "../slideLayouts/slideLayout1.xml"},
		{ID: "rId2", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/theme", Target: "../theme/theme1.xml"},
	})
}

func (w *writer) writeSlideLayout() error {
	data := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<p:sldLayout xmlns:p="%s" xmlns:a="%s" xmlns:r="%s" type="blank" preserve="1">
  <p:cSld name="Blank">
    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>
    </p:spTree>
  </p:cSld>
  <p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>
</p:sldLayout>`, nsP, nsA, nsR)
	return w.pkg.WriteRaw("ppt/slideLayouts/slideLayout1.xml", []byte(data))
}

func (w *writer) writeSlideLayoutRels() error {
	return w.pkg.WriteRelationships("ppt/slideLayouts/_rels/slideLayout1.xml.rels", []ooxml.Relationship{
		{ID: "rId1", Type: "http://schemas.openxmlformats.org/officeDocument/2006/relationships/slideMaster", Target: "../slideMasters/slideMaster1.xml"},
	})
}

func (w *writer) writeTheme() error {
	// 最小主题，能覆盖大多数阅读器。
	data := `<?xml version="1.0" encoding="UTF-8"?>
<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Office Theme">
  <a:themeElements>
    <a:clrScheme name="Office">
      <a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1>
      <a:lt1><a:sysClr val="window" lastClr="FFFFFF"/></a:lt1>
      <a:dk2><a:srgbClr val="1F497D"/></a:dk2>
      <a:lt2><a:srgbClr val="EEECE1"/></a:lt2>
      <a:accent1><a:srgbClr val="4F81BD"/></a:accent1>
      <a:accent2><a:srgbClr val="C0504D"/></a:accent2>
      <a:accent3><a:srgbClr val="9BBB59"/></a:accent3>
      <a:accent4><a:srgbClr val="8064A2"/></a:accent4>
      <a:accent5><a:srgbClr val="4BACC6"/></a:accent5>
      <a:accent6><a:srgbClr val="F79646"/></a:accent6>
      <a:hlink><a:srgbClr val="0000FF"/></a:hlink>
      <a:folHlink><a:srgbClr val="800080"/></a:folHlink>
    </a:clrScheme>
    <a:fontScheme name="Office">
      <a:majorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>
      <a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont>
    </a:fontScheme>
    <a:fmtScheme name="Office">
      <a:fillStyleLst>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
      </a:fillStyleLst>
      <a:lnStyleLst>
        <a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>
        <a:ln w="25400"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>
        <a:ln w="38100"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>
      </a:lnStyleLst>
      <a:effectStyleLst>
        <a:effectStyle><a:effectLst/></a:effectStyle>
        <a:effectStyle><a:effectLst/></a:effectStyle>
        <a:effectStyle><a:effectLst/></a:effectStyle>
      </a:effectStyleLst>
      <a:bgFillStyleLst>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
        <a:solidFill><a:schemeClr val="phClr"/></a:solidFill>
      </a:bgFillStyleLst>
    </a:fmtScheme>
  </a:themeElements>
  <a:objectDefaults/>
  <a:extraClrSchemeLst/>
</a:theme>`
	return w.pkg.WriteRaw("ppt/theme/theme1.xml", []byte(data))
}

func (w *writer) writeSlide(index int, slide Slide) error {
	cx := ooxml.EMU(slide.WidthMM)
	cy := ooxml.EMU(slide.HeightMM)
	offX := ooxml.EMU(slide.OffsetXMM)
	offY := ooxml.EMU(slide.OffsetYMM)
	name := "Picture " + strconv.Itoa(index)
	var textShapes strings.Builder
	shapeID := 3
	for i, run := range slide.Texts {
		if strings.TrimSpace(run.Text) == "" {
			continue
		}
		textShapes.WriteString(slideTextShape(shapeID+i, run, slide.OffsetXMM, slide.OffsetYMM))
	}
	data := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="%s" xmlns:a="%s" xmlns:r="%s">
  <p:cSld>
    <p:spTree>
      <p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>
      <p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>
      <p:pic>
        <p:nvPicPr>
          <p:cNvPr id="2" name="%s"/>
          <p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr>
          <p:nvPr/>
        </p:nvPicPr>
        <p:blipFill>
          <a:blip r:embed="rId2"/>
          <a:stretch><a:fillRect/></a:stretch>
        </p:blipFill>
        <p:spPr>
          <a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
        </p:spPr>
      </p:pic>%s
    </p:spTree>
  </p:cSld>
  <p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr>
</p:sld>`, nsP, nsA, nsR, xmlEscape(name), offX, offY, cx, cy, textShapes.String())
	return w.pkg.WriteRaw(fmt.Sprintf("ppt/slides/slide%d.xml", index), []byte(data))
}

func slideTextShape(id int, run TextRun, baseXMM, baseYMM float64) string {
	x := ooxml.EMU(baseXMM + run.XMM)
	y := ooxml.EMU(baseYMM + run.YMM)
	cx := ooxml.EMU(maxFloat(run.WidthMM, 0.1))
	cy := ooxml.EMU(maxFloat(run.HeightMM, 0.1))
	// DrawingML 字号单位是 1/100 pt；mm -> pt = mm / 25.4 * 72。
	sz := int(maxFloat(run.FontMM, 0.1) / 25.4 * 72 * 100)
	sz = max(sz, 100)
	rot := int64(run.Angle * 60000) // 1/60000 degree
	b := "0"
	if run.Bold {
		b = "1"
	}
	iattr := "0"
	if run.Italic {
		iattr = "1"
	}
	name := fmt.Sprintf("Text %d", id)
	return fmt.Sprintf(`
      <p:sp>
        <p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>
        <p:spPr>
          <a:xfrm rot="%d"><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>
          <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
          <a:noFill/>
          <a:ln><a:noFill/></a:ln>
        </p:spPr>
        <p:txBody>
          <a:bodyPr wrap="none" lIns="0" tIns="0" rIns="0" bIns="0" anchor="t"/>
          <a:lstStyle/>
          <a:p>
            <a:r>
              <a:rPr lang="zh-CN" sz="%d" b="%s" i="%s">
                <a:solidFill><a:srgbClr val="000000"><a:alpha val="0"/></a:srgbClr></a:solidFill>
              </a:rPr>
              <a:t>%s</a:t>
            </a:r>
          </a:p>
        </p:txBody>
      </p:sp>`, id, xmlEscape(name), rot, x, y, cx, cy, sz, b, iattr, xmlEscape(run.Text))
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

func xmlEscape(s string) string {
	out := make([]byte, 0, len(s)+8)
	for _, r := range s {
		switch r {
		case '&':
			out = append(out, []byte("&amp;")...)
		case '<':
			out = append(out, []byte("&lt;")...)
		case '>':
			out = append(out, []byte("&gt;")...)
		case '"':
			out = append(out, []byte("&quot;")...)
		case '\'':
			out = append(out, []byte("&apos;")...)
		default:
			out = append(out, string(r)...)
		}
	}
	return string(out)
}
