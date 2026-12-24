package docx

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/zc310/ofd/internal/ooxml"
)

// WordprocessingML 与文档内关系命名空间。
const (
	namespaceWordprocessing = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	namespaceRelationships  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
)

// ZIP 条目名。[Content_Types].xml 与 _rels/.rels 由 internal/ooxml 管理，
// 前者按 OPC 惯例排在最前，部分阅读器依赖这一点。
const (
	partDocRels   = "word/_rels/document.xml.rels"
	partDocument  = "word/document.xml"
	partStyles    = "word/styles.xml"
	partNumbering = "word/numbering.xml"
)

// 默认版式：A4 纵向、四边 25.4mm、页眉页脚 12.7mm。
const (
	defaultPageWidth  = 11906
	defaultPageHeight = 16838
	defaultMargin     = 1440
	defaultHFMargin   = 720
)

// twipsPerMillimeter 是 twip 与毫米的换算系数：1mm = 1440/25.4 twip。
const twipsPerMillimeter = 1440.0 / 25.4

// Twips 把毫米换算成 twip（1/20 磅），OOXML 里所有长度单位都是 twip。
func Twips(mm float64) int { return int(mm*twipsPerMillimeter + 0.5) }

// TwipsFromPoints 把磅换算成 twip。
func TwipsFromPoints(pt float64) int { return int(pt*20 + 0.5) }

// HalfPoints 把磅换算成 w:sz 使用的半磅单位。字号与长度不同，w:sz 取 2×pt，
// 直接传 twip 会让字号放大 10 倍（实测标题变成 160pt，一行放不下就竖排换行）。
func HalfPoints(pt float64) int { return int(pt*2 + 0.5) }

// maxNumberingLevels 是 numbering.xml 定义的层级数。Word 的 w:lvl 最多 9 级，
// 这里默认给 3 级，够覆盖「1.」/「1.1.」/「1.1.1.」这类多级编号。
const maxNumberingLevels = 3

// 包级错误。动态细节用 %w 包装，便于调用方用 errors.Is 匹配。
var (
	errNilOutput              = errors.New("未设置 DOCX 输出参数")
	errWriterNotOpen          = errors.New("DOCX 写入器未打开")
	errEmptyTable             = errors.New("表格为空")
	errTableGridMissing       = errors.New("表格缺少列宽定义")
	errTableCellCountMismatch = errors.New("表格列宽与单元格数不一致")
	errEmptyImage             = errors.New("图片内容为空")
	errImageTooLarge          = errors.New("图片超过大小上限")
	errUnsupportedImageFormat = errors.New("不支持的图片格式")
	errInvalidImageDimension  = errors.New("图片显示尺寸无效")
	errMediaTotalTooLarge     = errors.New("内嵌图片总量超过上限")
)

// Options 控制文档级设置。零值表示使用 A4 纵向与默认页边距。
type Options struct {
	// Title 与 Author 写入 docProps/core.xml。
	Title  string
	Author string

	PageWidth  int
	PageHeight int
	// Landscape 为 true 时交换页宽页高并写入 w:orient="landscape"。
	Landscape bool

	MarginTop    int
	MarginRight  int
	MarginBottom int
	MarginLeft   int

	// Columns 是分栏数，1 或 0 表示不分栏。
	Columns int
}

// section 返回 sectPr 的页面设置，负值字段回落到默认页边距。
func (o Options) section() *SectionProperties {
	width, height := o.PageWidth, o.PageHeight
	if width <= 0 {
		width = defaultPageWidth
	}
	if height <= 0 {
		height = defaultPageHeight
	}
	orient := ""
	if o.Landscape && width < height {
		width, height = height, width
		orient = "landscape"
	}
	// 零值回落默认：Options{} 表示「用默认版式」，而不是「页边距为 0」。
	// 确实需要零页边距时传负值以外的手段不在本结构支持范围内。
	margin := func(v, fallback int) int {
		if v <= 0 {
			return fallback
		}
		return v
	}
	sect := &SectionProperties{
		PageSize: &PageSize{Width: width, Height: height, Orient: orient},
		PageMargin: &PageMargin{
			Top:    margin(o.MarginTop, defaultMargin),
			Right:  margin(o.MarginRight, defaultMargin),
			Bottom: margin(o.MarginBottom, defaultMargin),
			Left:   margin(o.MarginLeft, defaultMargin),
			Header: defaultHFMargin,
			Footer: defaultHFMargin,
		},
	}
	if o.Columns > 1 {
		sect.Columns = &Columns{Num: o.Columns, Space: 425}
	}
	return sect
}

// Writer 逐块写出 word/document.xml。
//
// 正文流式写入 ZIP，中央目录在结束时统一写出。Write 管理 ZIP 生命周期，
// 调用方通过 build 回调追加内容。
type Writer struct {
	options Options
	pkg     *ooxml.Package
	encoder *xml.Encoder
	blocks  int
	closed  bool
	// images 记录已内嵌的图片。ZIP 是顺序流格式，同一时刻只能有一个条目处于
	// 打开状态，而 word/document.xml 从 build 开始就一直是打开的，所以图片
	// 字节必须先攒在内存里，等文档条目关闭后再统一写入。
	images     []mediaPart
	mediaBytes int
	// pictureID 是 wp:docPr/@id 的递增计数器，要求全文唯一。
	pictureID int
}

// mediaPart 是一个待写入 ZIP 的图片部件及其 OPC 关系 ID。
type mediaPart struct {
	name       string
	relationID string
	data       []byte
}

// Write 把 build 生成的文档写进 output。
//
// build 返回的错误会连同已写完的 ZIP 一并返回，但部分写入的结果仍可能留给调用方，
// 所以调用方应把 build 的错误视为最终结果，忽略其输出。
func Write(output io.Writer, options Options, build func(*Writer) error) error {
	if output == nil {
		return errNilOutput
	}
	pkg := ooxml.NewPackage(output)
	w := &Writer{options: options, pkg: pkg}
	pkg.SetMainDocument(partDocument)
	pkg.AddOverride("/"+partDocument, "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml")
	pkg.AddOverride("/"+partStyles, "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml")
	pkg.SetCoreProperties(ooxml.CoreProperties{Title: options.Title, Creator: options.Author})
	pkg.AddOverride("/"+partNumbering, "application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml")
	// 图片扩展名按固定顺序声明，保证同一份输入产出字节相同的包。
	pkg.AddImageDefaults()

	fail := func(err error) error {
		_ = pkg.Close()
		return err
	}
	// [Content_Types].xml 必须最先写：它声明后续所有 part 的 MIME 类型。
	// 因此 numbering.xml 恒定输出（见 writeNumbering），不能在 build 结束后
	// 才决定要不要写它。
	if err := pkg.WriteContentTypes(); err != nil {
		return fail(err)
	}
	if err := pkg.WriteRootRels(); err != nil {
		return fail(err)
	}
	if err := w.openDocument(); err != nil {
		return fail(err)
	}

	buildErr := build(w)

	if err := w.closeDocument(); err != nil {
		return fail(err)
	}
	// 图片条目必须在 word/document.xml 关闭之后才能写，ZIP 不允许条目交错。
	for _, media := range w.images {
		if err := pkg.WriteRaw(media.name, media.data); err != nil {
			return fail(err)
		}
	}
	if err := w.writeDocRels(); err != nil {
		return fail(err)
	}
	if err := w.writeStyles(); err != nil {
		return fail(err)
	}
	if err := w.writeNumbering(); err != nil {
		return fail(err)
	}
	if err := pkg.WriteCoreProperties(); err != nil {
		return fail(err)
	}
	if err := pkg.Close(); err != nil {
		return err
	}
	return buildErr
}

// openDocument 打开 word/document.xml 并写出根元素。
//
// 根元素手动写而不是靠 struct tag：Go 无法在 struct 上同时给出 w: 前缀和
// xmlns 声明，而子元素的 w: 前缀依赖根上的 xmlns:w 才能解析。
func (w *Writer) openDocument() error {
	documentName := xml.Name{Local: "w:document"}
	bodyName := xml.Name{Local: "w:body"}
	entry, err := w.pkg.Create(partDocument)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(entry, xml.Header); err != nil {
		return err
	}
	encoder := xml.NewEncoder(entry)
	// wp/a/pic 是内嵌图片用的 DrawingML 前缀。这里无条件声明：条件声明要求
	// 在流出正文之后再判断有没有图片，那时根元素早已写出，命名空间也就无法
	// 补上；缺声明的 XML 不是命名空间良构的，LibreOffice 直接拒绝加载
	// （实测报 "source file could not be loaded"）。
	root := xml.StartElement{
		Name: documentName,
		Attr: []xml.Attr{
			{Name: xml.Name{Local: "xmlns:w"}, Value: namespaceWordprocessing},
			{Name: xml.Name{Local: "xmlns:r"}, Value: namespaceRelationships},
			{Name: xml.Name{Local: "xmlns:wp"}, Value: namespaceWordprocessingDrawing},
			{Name: xml.Name{Local: "xmlns:a"}, Value: namespaceDrawingML},
			{Name: xml.Name{Local: "xmlns:pic"}, Value: namespaceDrawingMLPicture},
		},
	}
	for _, token := range []xml.Token{root, xml.StartElement{Name: bodyName}} {
		if err := encoder.EncodeToken(token); err != nil {
			return err
		}
	}
	w.encoder = encoder
	return nil
}

// closeDocument 补上 sectPr 并闭合 w:body 与 w:document。
func (w *Writer) closeDocument() error {
	if w.closed {
		return nil
	}
	w.closed = true
	if w.encoder == nil {
		return nil
	}
	documentName := xml.Name{Local: "w:document"}
	bodyName := xml.Name{Local: "w:body"}
	if err := encodeBlock(w.encoder, "w:sectPr", w.options.section()); err != nil {
		return err
	}
	for _, token := range []xml.Token{
		xml.EndElement{Name: bodyName},
		xml.EndElement{Name: documentName},
	} {
		if err := w.encoder.EncodeToken(token); err != nil {
			return err
		}
	}
	return w.encoder.Flush()
}

// AddParagraph 追加一个段落。
//
// 不含任何 w:r 的段落会被跳过：整行只有空白时 trim 后不剩内容，产出的是没有
// 文字的空段落，对版面没有贡献却会在 Word 里占一行。分页符段落自带 w:r，
// 不受影响。
func (w *Writer) AddParagraph(p *Paragraph) error {
	if w.encoder == nil {
		return errWriterNotOpen
	}
	if p == nil || len(p.Runs) == 0 {
		return nil
	}
	w.blocks++
	return encodeBlock(w.encoder, "w:p", p)
}

// AddTable 追加一个表格。列宽数量必须与每行的单元格数一致。
func (w *Writer) AddTable(t *Table) error {
	if w.encoder == nil {
		return errWriterNotOpen
	}
	if t == nil {
		return errEmptyTable
	}
	if t.Grid == nil || len(t.Grid.Columns) == 0 {
		return errTableGridMissing
	}
	for i, row := range t.Rows {
		if len(row.Cells) != len(t.Grid.Columns) {
			return fmt.Errorf("表格第%d行有%d个单元格: %w", i+1, len(row.Cells), errTableCellCountMismatch)
		}
	}
	w.blocks++
	return encodeBlock(w.encoder, "w:tbl", t)
}

// AddPageBreak 追加一个只含分页符的段落。
func (w *Writer) AddPageBreak() error {
	if w.encoder == nil {
		return errWriterNotOpen
	}
	w.blocks++
	// w:br 是 w:r 的子元素，而 Run.Text 必填，无法用 struct 表达，只能手写。
	br := xml.StartElement{
		Name: xml.Name{Local: "w:br"},
		Attr: []xml.Attr{{Name: xml.Name{Local: "w:type"}, Value: "page"}},
	}
	for _, token := range []xml.Token{
		xml.StartElement{Name: xml.Name{Local: "w:p"}},
		xml.StartElement{Name: xml.Name{Local: "w:r"}},
		br,
		xml.EndElement{Name: br.Name},
		xml.EndElement{Name: xml.Name{Local: "w:r"}},
		xml.EndElement{Name: xml.Name{Local: "w:p"}},
	} {
		if err := w.encoder.EncodeToken(token); err != nil {
			return err
		}
	}
	return nil
}

// 图片缓冲的额度上限。DOCX 会被 Word 整份载入内存，而 .docx 转换目前是同步
// 写出、不经过项目通用的限额层，所以这里自带一道闸。
const (
	maxMediaBytes      = 32 << 20 // 单张图片
	maxMediaTotalBytes = 256 << 20
)

// AddImage 内嵌一张图片并追加一个只含该图片的段落。
//
// data 是图片的原始编码字节（PNG/JPEG 等），extension 是不含点的扩展名，
// 决定 MIME 类型与 word/media 里的文件名；widthMM 与 heightMM 是显示尺寸
// （毫米），由调用方按图片在页面上的 Boundary 给出。
//
// 图片字节暂存至 build 结束后写入 ZIP；调用方在 Write 返回前应保持 data 不变。
// 条目名与关系 ID 在调用时按顺序确定，文档关系表在 build 结束后统一写出。
func (w *Writer) AddImage(data []byte, extension string, widthMM, heightMM float64) error {
	if w.encoder == nil {
		return errWriterNotOpen
	}
	if len(data) == 0 {
		return errEmptyImage
	}
	if len(data) > maxMediaBytes {
		return fmt.Errorf("%w: %d 字节", errImageTooLarge, maxMediaBytes)
	}
	if _, ok := ooxml.ImageContentType(extension); !ok {
		return fmt.Errorf("%w: %q", errUnsupportedImageFormat, extension)
	}
	if !validImageDimension(widthMM) || !validImageDimension(heightMM) {
		return fmt.Errorf("%w：%g × %g mm", errInvalidImageDimension, widthMM, heightMM)
	}

	if w.mediaBytes+len(data) > maxMediaTotalBytes {
		return fmt.Errorf("%w：%d 字节", errMediaTotalTooLarge, maxMediaTotalBytes)
	}

	w.pictureID++
	index := len(w.images) + 1
	name := fmt.Sprintf("word/media/image%d.%s", index, extension)
	// 关系 ID 从 docxFixedRelations 之后开始：rId1 是 styles、rId2 是
	// numbering，第一张图片必须拿 rId3。
	relationID := fmt.Sprintf("rId%d", docxFixedRelations+1+len(w.images))
	w.images = append(w.images, mediaPart{name: name, relationID: relationID, data: data})
	w.mediaBytes += len(data)

	drawing := NewInlineImage(relationID, widthMM, heightMM, w.pictureID, drawingName(index))
	return w.AddParagraph(&Paragraph{Runs: []Run{{Drawing: drawing}}})
}

// docxFixedRelations 是固定占用前几个的关系 ID 数量（styles 与 numbering），
// 图片关系从其后开始分配，避免冲突。
const docxFixedRelations = 2

// docxNumberingLevels 生成多级十进制编号定义。第 n 级的 lvlText 是 "%1.%2." 这种
// 形式，包含到本级为止的全部上级序号；缩进按层级递增 420 twip。
func docxNumberingLevels() []*Level {
	levels := make([]*Level, 0, maxNumberingLevels)
	for i := range maxNumberingLevels {
		var text strings.Builder
		text.WriteString("%1.")
		for n := 2; n <= i+1; n++ {
			text.WriteByte('%')
			text.WriteString(strconv.Itoa(n))
			text.WriteByte('.')
		}
		levels = append(levels, &Level{
			Index:  i,
			Start:  IntVal(1),
			Format: StringVal("decimal"),
			Text:   StringVal(text.String()),
			Properties: &ParagraphProperties{
				Indent: &Indent{Left: new(420 * (i + 1)), Hanging: new(420)},
			},
		})
	}
	return levels
}

// writeDocRels 声明 document.xml 指向 styles.xml 与 numbering.xml 的关系。
func (w *Writer) writeDocRels() error {
	list := make([]ooxml.Relationship, 0, 2+len(w.images))
	list = append(list,
		ooxml.Relationship{ID: "rId1", Type: ooxml.RelStyles, Target: "styles.xml"},
		ooxml.Relationship{ID: "rId2", Type: ooxml.RelNumbering, Target: "numbering.xml"},
	)
	// 图片关系的目标是相对 word/document.xml 的路径，去掉 "word/" 前缀。
	for _, media := range w.images {
		list = append(list, ooxml.Relationship{
			ID:     media.relationID,
			Type:   ooxml.RelImage,
			Target: strings.TrimPrefix(media.name, "word/"),
		})
	}
	return w.pkg.WriteRelationships(partDocRels, list)
}

// writeStyles 输出 docDefaults 与 Normal、Heading1..6。固定集合便于输出可复现。
func (w *Writer) writeStyles() error {
	// Heading1..6 的字号梯度（磅）。必须用定长切片而非 map，
	// map 迭代顺序随机会让同一份输入产出字节不同的 styles.xml。
	headingSizes := []int{16, 14, 13, 12, 11, 10}
	payload := &Styles{
		XMLName:   xml.Name{Local: "w:styles"},
		Namespace: namespaceWordprocessing,
		Defaults: &DocDefaults{Runs: &RunProperties{
			Fonts: &RunFonts{ASCII: "Calibri", EastAsia: "宋体"},
			Size:  IntVal(21), // 半磅，即 10.5pt
		}},
	}
	payload.List = append(payload.List, Style{
		Type: "paragraph", StyleID: "Normal", Name: StringVal("Normal"), Default: true,
		Properties: &ParagraphProperties{Spacing: &Spacing{Before: new(0), After: new(0)}},
	})
	for i, size := range headingSizes {
		level := i + 1
		payload.List = append(payload.List, Style{
			Type: "paragraph", StyleID: fmt.Sprintf("Heading%d", level),
			Name:    StringVal(fmt.Sprintf("heading %d", level)),
			BasedOn: StringVal("Normal"), Next: StringVal("Normal"),
			Properties: &ParagraphProperties{
				Justification: StringVal("left"),
				OutlineLevel:  IntVal(level - 1),
				Spacing:       &Spacing{Before: new(120), After: new(120)},
			},
			Runs: &RunProperties{Bold: BoolVal(true), Size: IntVal(HalfPoints(float64(size)))},
		})
	}
	return w.pkg.WriteXML(partStyles, payload)
}

// writeNumbering 输出一个十进制单层编号定义，供 w:numId=1 引用。
//
// 恒定输出，不按需生成：[Content_Types].xml 要在 build 之前写出并声明全部
// part，而编号部件是否存在只有 build 跑完才知道。一个未被引用的编号定义对
// Word 无副作用，代价只有几百字节，换来的是包结构完全确定、可复现。
func (w *Writer) writeNumbering() error {
	payload := &NumberingRoot{
		XMLName:   xml.Name{Local: "w:numbering"},
		Namespace: namespaceWordprocessing,
		Abstract:  []*AbstractNumbering{{AbstractID: 0, Levels: docxNumberingLevels()}},
		Numbers:   []*NumberInstance{{NumID: 1, AbstractID: 0}},
	}
	return w.pkg.WriteXML(partNumbering, payload)
}

// encodeBlock 序列化一个块级元素。Go 的 EncodeElement 要求显式给出起始元素，
// 这里集中一处，保证正文里每个块都带 w: 前缀。
func encodeBlock(encoder *xml.Encoder, name string, value any) error {
	return encoder.EncodeElement(value, xml.StartElement{Name: xml.Name{Local: name}})
}
