package pptx

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/zc310/ofd/internal/ooxml"
)

// 本文件描述 PPTX 的 PresentationML/DrawingML 子集。字段顺序遵循 ECMA-376
// 的 schema sequence；encoding/xml 按字段声明顺序输出，因此新增字段时必须
// 插到规范规定的位置。

// xmlPoint 是 a:off / a:chOff 的坐标。
type xmlPoint struct {
	X int64 `xml:"x,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Y int64 `xml:"y,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlSize 是 a:ext / a:chExt 的尺寸。
type xmlSize struct {
	Cx int64 `xml:"cx,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Cy int64 `xml:"cy,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlTransform 是 a:xfrm。Rotation 只在文本形状上出现；子偏移只在组形状上出现。
type xmlTransform struct {
	Rotation    *int64    `xml:"rot,attr,omitempty"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Offset      *xmlPoint `xml:"a:off"`
	Extent      *xmlSize  `xml:"a:ext"`
	ChildOffset *xmlPoint `xml:"a:chOff,omitempty"`
	ChildExtent *xmlSize  `xml:"a:chExt,omitempty"`
}

// xmlPresetGeometry 是 a:prstGeom。
type xmlPresetGeometry struct {
	Preset string         `xml:"prst,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Adjust *xmlAdjustList `xml:"a:avLst"`
}

// xmlAdjustList 是 a:avLst。矩形没有调节点，留空。
type xmlAdjustList struct{}

// xmlNoFill 是 a:noFill。
type xmlNoFill struct{}

// xmlLine 是 a:ln。
type xmlLine struct {
	NoFill *xmlNoFill `xml:"a:noFill"`
}

// xmlShapeProperties 是 p:spPr / pic:spPr。
type xmlShapeProperties struct {
	Transform *xmlTransform      `xml:"a:xfrm"`
	Geometry  *xmlPresetGeometry `xml:"a:prstGeom"`
	NoFill    *xmlNoFill         `xml:"a:noFill,omitempty"`
	Line      *xmlLine           `xml:"a:ln,omitempty"`
}

// xmlSolidFill 是 a:solidFill。
type xmlSolidFill struct {
	Color *xmlSRGBColor `xml:"a:srgbClr"`
}

// xmlSRGBColor 是 a:srgbClr。
type xmlSRGBColor struct {
	Value string    `xml:"val,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Alpha *xmlAlpha `xml:"a:alpha,omitempty"`
}

// xmlAlpha 是 a:alpha。
type xmlAlpha struct {
	Value string `xml:"val,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlNonVisualProperties 是 p:cNvPr。
type xmlNonVisualProperties struct {
	ID   int    `xml:"id,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Name string `xml:"name,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlEmpty 是空元素，例如 p:nvPr、p:cNvGrpSpPr。
type xmlEmpty struct{}

// xmlGroupNonVisual 是 p:nvGrpSpPr。
type xmlGroupNonVisual struct {
	Properties *xmlNonVisualProperties `xml:"p:cNvPr"`
	Group      *xmlEmpty               `xml:"p:cNvGrpSpPr"`
	NonVisual  *xmlEmpty               `xml:"p:nvPr"`
}

// xmlGroupProperties 是 p:grpSpPr。
type xmlGroupProperties struct {
	Transform *xmlTransform `xml:"a:xfrm"`
}

// xmlGroupShapeTree 是只含组属性的 p:spTree，用于母版和版式。
type xmlGroupShapeTree struct {
	NonVisual  *xmlGroupNonVisual  `xml:"p:nvGrpSpPr"`
	Properties *xmlGroupProperties `xml:"p:grpSpPr"`
}

// xmlPictureNonVisual 是 p:nvPicPr。
type xmlPictureNonVisual struct {
	Properties *xmlNonVisualProperties `xml:"p:cNvPr"`
	Picture    *xmlPictureProperties   `xml:"p:cNvPicPr"`
	NonVisual  *xmlEmpty               `xml:"p:nvPr"`
}

// xmlPictureProperties 是 p:cNvPicPr。
type xmlPictureProperties struct {
	Locks *xmlPictureLocks `xml:"a:picLocks"`
}

// xmlPictureLocks 是 a:picLocks。
type xmlPictureLocks struct {
	NoChangeAspect string `xml:"noChangeAspect,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlBlip 是 a:blip。
type xmlBlip struct {
	Embed string `xml:"r:embed,attr"`
}

// xmlFillRect 是 a:fillRect。
type xmlFillRect struct{}

// xmlStretch 是 a:stretch。
type xmlStretch struct {
	FillRect *xmlFillRect `xml:"a:fillRect"`
}

// xmlBlipFill 是 p:blipFill。
type xmlBlipFill struct {
	Blip    *xmlBlip    `xml:"a:blip"`
	Stretch *xmlStretch `xml:"a:stretch"`
}

// xmlPicture 是 p:pic。
type xmlPicture struct {
	NonVisual  *xmlPictureNonVisual `xml:"p:nvPicPr"`
	Fill       *xmlBlipFill         `xml:"p:blipFill"`
	Properties *xmlShapeProperties  `xml:"p:spPr"`
}

// xmlShapeNonVisualProps 是 p:cNvSpPr。
type xmlShapeNonVisualProps struct {
	TextBox string `xml:"txBox,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlShapeNonVisual 是 p:nvSpPr。
type xmlShapeNonVisual struct {
	Properties      *xmlNonVisualProperties `xml:"p:cNvPr"`
	ShapeProperties *xmlShapeNonVisualProps `xml:"p:cNvSpPr"`
	NonVisual       *xmlEmpty               `xml:"p:nvPr"`
}

// xmlBodyProperties 是 a:bodyPr。
type xmlBodyProperties struct {
	Wrap        string `xml:"wrap,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	LeftInset   string `xml:"lIns,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	TopInset    string `xml:"tIns,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	RightInset  string `xml:"rIns,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	BottomInset string `xml:"bIns,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Anchor      string `xml:"anchor,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlListStyle 是 a:lstStyle。
type xmlListStyle struct{}

// xmlRunProperties 是 a:rPr。
type xmlRunProperties struct {
	Lang   string        `xml:"lang,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Size   int           `xml:"sz,attr"`   //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Bold   string        `xml:"b,attr"`    //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Italic string        `xml:"i,attr"`    //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Fill   *xmlSolidFill `xml:"a:solidFill"`
}

// xmlRun 是 a:r。
type xmlRun struct {
	Properties *xmlRunProperties `xml:"a:rPr"`
	Text       string            `xml:"a:t"`
}

// xmlParagraph 是 a:p。
type xmlParagraph struct {
	Runs []xmlRun `xml:"a:r"`
}

// xmlTextBody 是 p:txBody。
type xmlTextBody struct {
	BodyProperties *xmlBodyProperties `xml:"a:bodyPr"`
	ListStyle      *xmlListStyle      `xml:"a:lstStyle"`
	Paragraphs     []xmlParagraph     `xml:"a:p"`
}

// xmlTextShape 是 p:sp。
type xmlTextShape struct {
	NonVisual  *xmlShapeNonVisual  `xml:"p:nvSpPr"`
	Properties *xmlShapeProperties `xml:"p:spPr"`
	TextBody   *xmlTextBody        `xml:"p:txBody"`
}

// xmlSlideShapeTree 是幻灯片上的 p:spTree：图片在前，透明文字层在后。
type xmlSlideShapeTree struct {
	NonVisual  *xmlGroupNonVisual  `xml:"p:nvGrpSpPr"`
	Properties *xmlGroupProperties `xml:"p:grpSpPr"`
	Picture    *xmlPicture         `xml:"p:pic"`
	Shapes     []*xmlTextShape     `xml:"p:sp"`
}

// xmlMasterColorMapping 是 a:masterClrMapping。
type xmlMasterColorMapping struct{}

// xmlColorMapOverride 是 p:clrMapOvr。
type xmlColorMapOverride struct {
	Master *xmlMasterColorMapping `xml:"a:masterClrMapping"`
}

// xmlCommonSlideData 是幻灯片上的 p:cSld。
type xmlCommonSlideData struct {
	ShapeTree *xmlSlideShapeTree `xml:"p:spTree"`
}

// xmlSlide 是 p:sld。
type xmlSlide struct {
	XMLName  xml.Name             `xml:"p:sld"`
	XMLnsP   string               `xml:"xmlns:p,attr"`
	XMLnsA   string               `xml:"xmlns:a,attr"`
	XMLnsR   string               `xml:"xmlns:r,attr"`
	Common   *xmlCommonSlideData  `xml:"p:cSld"`
	ColorMap *xmlColorMapOverride `xml:"p:clrMapOvr"`
}

// xmlEffectList 是 a:effectLst。
type xmlEffectList struct{}

// xmlBackgroundProperties 是 p:bgPr。
type xmlBackgroundProperties struct {
	Fill    *xmlSolidFill  `xml:"a:solidFill"`
	Effects *xmlEffectList `xml:"a:effectLst"`
}

// xmlBackground 是 p:bg。
type xmlBackground struct {
	Properties *xmlBackgroundProperties `xml:"p:bgPr"`
}

// xmlMasterCommonSlideData 是母版上的 p:cSld。
type xmlMasterCommonSlideData struct {
	Background *xmlBackground     `xml:"p:bg"`
	ShapeTree  *xmlGroupShapeTree `xml:"p:spTree"`
}

// xmlColorMap 是 p:clrMap。
type xmlColorMap struct {
	Bg1      string `xml:"bg1,attr"`      //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Tx1      string `xml:"tx1,attr"`      //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Bg2      string `xml:"bg2,attr"`      //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Tx2      string `xml:"tx2,attr"`      //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent1  string `xml:"accent1,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent2  string `xml:"accent2,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent3  string `xml:"accent3,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent4  string `xml:"accent4,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent5  string `xml:"accent5,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Accent6  string `xml:"accent6,attr"`  //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Hlink    string `xml:"hlink,attr"`    //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	FolHlink string `xml:"folHlink,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlSlideLayoutID 是 p:sldLayoutId。
type xmlSlideLayoutID struct {
	ID  int    `xml:"id,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	RID string `xml:"r:id,attr"`
}

// xmlSlideLayoutIDList 是 p:sldLayoutIdLst。
type xmlSlideLayoutIDList struct {
	Items []xmlSlideLayoutID `xml:"p:sldLayoutId"`
}

// xmlDefaultRunProperties 是 a:defRPr。
type xmlDefaultRunProperties struct {
	Size int `xml:"sz,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
}

// xmlLevel1ParagraphProperties 是 a:lvl1pPr。
type xmlLevel1ParagraphProperties struct {
	Alignment  string                   `xml:"algn,attr,omitempty"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	DefaultRun *xmlDefaultRunProperties `xml:"a:defRPr"`
}

// xmlTextStyle 是 p:titleStyle / p:bodyStyle / p:otherStyle。
type xmlTextStyle struct {
	Level1 *xmlLevel1ParagraphProperties `xml:"a:lvl1pPr"`
}

// xmlTextStyles 是 p:txStyles。
type xmlTextStyles struct {
	Title *xmlTextStyle `xml:"p:titleStyle"`
	Body  *xmlTextStyle `xml:"p:bodyStyle"`
	Other *xmlTextStyle `xml:"p:otherStyle"`
}

// xmlSlideMaster 是 p:sldMaster。
type xmlSlideMaster struct {
	XMLName    xml.Name                  `xml:"p:sldMaster"`
	XMLnsP     string                    `xml:"xmlns:p,attr"`
	XMLnsA     string                    `xml:"xmlns:a,attr"`
	XMLnsR     string                    `xml:"xmlns:r,attr"`
	Common     *xmlMasterCommonSlideData `xml:"p:cSld"`
	ColorMap   *xmlColorMap              `xml:"p:clrMap"`
	LayoutIDs  *xmlSlideLayoutIDList     `xml:"p:sldLayoutIdLst"`
	TextStyles *xmlTextStyles            `xml:"p:txStyles"`
}

// xmlLayoutCommonSlideData 是版式上的 p:cSld。
type xmlLayoutCommonSlideData struct {
	Name      string             `xml:"name,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	ShapeTree *xmlGroupShapeTree `xml:"p:spTree"`
}

// xmlSlideLayout 是 p:sldLayout。
type xmlSlideLayout struct {
	XMLName  xml.Name                  `xml:"p:sldLayout"`
	XMLnsP   string                    `xml:"xmlns:p,attr"`
	XMLnsA   string                    `xml:"xmlns:a,attr"`
	XMLnsR   string                    `xml:"xmlns:r,attr"`
	Type     string                    `xml:"type,attr"`     //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Preserve string                    `xml:"preserve,attr"` //nolint:tagliatelle // OOXML 属性名遵循 ECMA-376
	Common   *xmlLayoutCommonSlideData `xml:"p:cSld"`
	ColorMap *xmlColorMapOverride      `xml:"p:clrMapOvr"`
}

// newGroupShapeTree 返回只含组属性的 p:spTree。
func newGroupShapeTree() *xmlGroupShapeTree {
	return &xmlGroupShapeTree{
		NonVisual: &xmlGroupNonVisual{
			Properties: &xmlNonVisualProperties{ID: 1, Name: ""},
			Group:      &xmlEmpty{},
			NonVisual:  &xmlEmpty{},
		},
		Properties: &xmlGroupProperties{
			Transform: &xmlTransform{
				Offset:      &xmlPoint{},
				Extent:      &xmlSize{},
				ChildOffset: &xmlPoint{},
				ChildExtent: &xmlSize{},
			},
		},
	}
}

// newPicture 返回幻灯片上的页面图片。
func newPicture(index int, slide Slide) *xmlPicture {
	return &xmlPicture{
		NonVisual: &xmlPictureNonVisual{
			Properties: &xmlNonVisualProperties{ID: 2, Name: fmt.Sprintf("Picture %d", index)},
			Picture:    &xmlPictureProperties{Locks: &xmlPictureLocks{NoChangeAspect: "1"}},
			NonVisual:  &xmlEmpty{},
		},
		Fill: &xmlBlipFill{
			Blip:    &xmlBlip{Embed: "rId2"},
			Stretch: &xmlStretch{FillRect: &xmlFillRect{}},
		},
		Properties: &xmlShapeProperties{
			Transform: &xmlTransform{
				Offset: &xmlPoint{X: ooxml.EMU(slide.OffsetXMM), Y: ooxml.EMU(slide.OffsetYMM)},
				Extent: &xmlSize{Cx: ooxml.EMU(slide.WidthMM), Cy: ooxml.EMU(slide.HeightMM)},
			},
			Geometry: &xmlPresetGeometry{Preset: "rect", Adjust: &xmlAdjustList{}},
		},
	}
}

// newTextShape 返回一个透明文字层形状。
func newTextShape(id int, run TextRun, baseXMM, baseYMM float64) *xmlTextShape {
	x := ooxml.EMU(baseXMM + run.XMM)
	y := ooxml.EMU(baseYMM + run.YMM)
	cx := ooxml.EMU(maxFloat(run.WidthMM, 0.1))
	cy := ooxml.EMU(maxFloat(run.HeightMM, 0.1))
	// DrawingML 字号单位是 1/100 pt；mm -> pt = mm / 25.4 * 72。
	size := int(maxFloat(run.FontMM, 0.1) / 25.4 * 72 * 100)
	size = max(size, 100)
	rotation := int64(run.Angle * 60000) // 1/60000 degree
	bold, italic := "0", "0"
	if run.Bold {
		bold = "1"
	}
	if run.Italic {
		italic = "1"
	}
	return &xmlTextShape{
		NonVisual: &xmlShapeNonVisual{
			Properties:      &xmlNonVisualProperties{ID: id, Name: fmt.Sprintf("Text %d", id)},
			ShapeProperties: &xmlShapeNonVisualProps{TextBox: "1"},
			NonVisual:       &xmlEmpty{},
		},
		Properties: &xmlShapeProperties{
			Transform: &xmlTransform{
				Rotation: &rotation,
				Offset:   &xmlPoint{X: x, Y: y},
				Extent:   &xmlSize{Cx: cx, Cy: cy},
			},
			Geometry: &xmlPresetGeometry{Preset: "rect", Adjust: &xmlAdjustList{}},
			NoFill:   &xmlNoFill{},
			Line:     &xmlLine{NoFill: &xmlNoFill{}},
		},
		TextBody: &xmlTextBody{
			BodyProperties: &xmlBodyProperties{
				Wrap:        "none",
				LeftInset:   "0",
				TopInset:    "0",
				RightInset:  "0",
				BottomInset: "0",
				Anchor:      "t",
			},
			ListStyle: &xmlListStyle{},
			Paragraphs: []xmlParagraph{{
				Runs: []xmlRun{{
					Properties: &xmlRunProperties{
						Lang:   "zh-CN",
						Size:   size,
						Bold:   bold,
						Italic: italic,
						Fill: &xmlSolidFill{Color: &xmlSRGBColor{
							Value: "000000",
							Alpha: &xmlAlpha{Value: "0"},
						}},
					},
					Text: run.Text,
				}},
			}},
		},
	}
}

// newSlide 组装一页幻灯片：页面图片加透明文字层。
func newSlide(index int, slide Slide) *xmlSlide {
	group := newGroupShapeTree()
	tree := &xmlSlideShapeTree{
		NonVisual:  group.NonVisual,
		Properties: group.Properties,
		Picture:    newPicture(index, slide),
	}
	shapeID := 3
	for _, run := range slide.Texts {
		if strings.TrimSpace(run.Text) == "" {
			continue
		}
		tree.Shapes = append(tree.Shapes, newTextShape(shapeID, run, slide.OffsetXMM, slide.OffsetYMM))
		shapeID++
	}
	return &xmlSlide{
		XMLnsP:   nsP,
		XMLnsA:   nsA,
		XMLnsR:   nsR,
		Common:   &xmlCommonSlideData{ShapeTree: tree},
		ColorMap: &xmlColorMapOverride{Master: &xmlMasterColorMapping{}},
	}
}

// newSlideMaster 组装固定的空白母版。
func newSlideMaster() *xmlSlideMaster {
	return &xmlSlideMaster{
		XMLnsP: nsPML,
		XMLnsA: nsA,
		XMLnsR: nsRels,
		Common: &xmlMasterCommonSlideData{
			Background: &xmlBackground{Properties: &xmlBackgroundProperties{
				Fill:    &xmlSolidFill{Color: &xmlSRGBColor{Value: "FFFFFF"}},
				Effects: &xmlEffectList{},
			}},
			ShapeTree: newGroupShapeTree(),
		},
		ColorMap: &xmlColorMap{
			Bg1: "lt1", Tx1: "dk1", Bg2: "lt2", Tx2: "dk2",
			Accent1: "accent1", Accent2: "accent2", Accent3: "accent3",
			Accent4: "accent4", Accent5: "accent5", Accent6: "accent6",
			Hlink: "hlink", FolHlink: "folHlink",
		},
		LayoutIDs: &xmlSlideLayoutIDList{Items: []xmlSlideLayoutID{{ID: 2147483649, RID: "rId1"}}},
		TextStyles: &xmlTextStyles{
			Title: &xmlTextStyle{Level1: &xmlLevel1ParagraphProperties{
				Alignment:  "ctr",
				DefaultRun: &xmlDefaultRunProperties{Size: 4400},
			}},
			Body: &xmlTextStyle{Level1: &xmlLevel1ParagraphProperties{
				DefaultRun: &xmlDefaultRunProperties{Size: 3200},
			}},
			Other: &xmlTextStyle{Level1: &xmlLevel1ParagraphProperties{
				DefaultRun: &xmlDefaultRunProperties{Size: 2000},
			}},
		},
	}
}

// newSlideLayout 组装固定的空白版式。
func newSlideLayout() *xmlSlideLayout {
	return &xmlSlideLayout{
		XMLnsP:   nsP,
		XMLnsA:   nsA,
		XMLnsR:   nsR,
		Type:     "blank",
		Preserve: "1",
		Common: &xmlLayoutCommonSlideData{
			Name:      "Blank",
			ShapeTree: newGroupShapeTree(),
		},
		ColorMap: &xmlColorMapOverride{Master: &xmlMasterColorMapping{}},
	}
}
