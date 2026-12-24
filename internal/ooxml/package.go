package ooxml

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/klauspost/compress/zip"
)

// 包级错误。
var (
	errContentTypesNotWritten    = errors.New("OOXML 包尚未写出 [Content_Types].xml")
	errPackageClosed             = errors.New("OOXML 包已关闭")
	errMainDocumentMissing       = errors.New("未设置 OOXML 主文档部件")
	errDuplicatePart             = errors.New("重复写入 OOXML 部件")
	errCorePropertiesNotDeclared = errors.New("docProps/core.xml 未声明内容类型")
)

const (
	corePropsPartName    = "/" + PartCoreProps
	corePropsContentType = "application/vnd.openxmlformats-package.core-properties+xml"
)

// CoreProperties 是 docProps/core.xml 的内容。全部字段为零时不输出该部件，
// 也不声明对应的内容类型与包级关系。
type CoreProperties struct {
	Title    string
	Creator  string
	Created  time.Time
	Modified time.Time
}

// isZero 报告是否所有字段都是零值。
func (c CoreProperties) isZero() bool {
	return c.Title == "" && c.Creator == "" && c.Created.IsZero() && c.Modified.IsZero()
}

// Relationship 是 OPC 关系项。
type Relationship struct {
	ID     string `xml:"Id,attr"`
	Type   string `xml:"Type,attr"`
	Target string `xml:"Target,attr"`
}

// Package 按 OPC 约定写一个 OOXML 包。
//
// 使用顺序：登记内容类型与文档属性 → WriteContentTypes → WriteRootRels →
// 写领域部件 → WriteCoreProperties → Close。[Content_Types].xml 必须是
// 第一个部件，Create/WriteXML/WriteRaw 在此之前调用会返回错误。
//
// 当前只写主文档（rId1）与核心属性（rId2）两个包级关系；需要
// docProps/app.xml 等扩展属性时再增加登记接口。
type Package struct {
	archive      *zip.Writer
	defaults     []contentDefault
	overrides    []contentOverride
	parts        map[string]struct{}
	mainPart     string
	core         *CoreProperties
	written      bool
	coreDeclared bool
	closed       bool
}

// NewPackage 开始写一个 OPC 包。rels 与 xml 的 Default 内容类型已登记。
// output 不能为 nil。
func NewPackage(output io.Writer) *Package {
	p := &Package{
		archive: zip.NewWriter(output),
		parts:   make(map[string]struct{}),
	}
	p.AddDefault("rels", "application/vnd.openxmlformats-package.relationships+xml")
	p.AddDefault("xml", "application/xml")
	return p
}

// AddDefault 登记按扩展名匹配的内容类型。重复登记同一扩展名时以后者为准。
func (p *Package) AddDefault(extension, contentType string) {
	for i := range p.defaults {
		if p.defaults[i].Extension == extension {
			p.defaults[i].ContentType = contentType
			return
		}
	}
	p.defaults = append(p.defaults, contentDefault{Extension: extension, ContentType: contentType})
}

// AddOverride 登记某个部件的专用内容类型。重复登记同一部件时以后者为准。
func (p *Package) AddOverride(partName, contentType string) {
	for i := range p.overrides {
		if p.overrides[i].PartName == partName {
			p.overrides[i].ContentType = contentType
			return
		}
	}
	p.overrides = append(p.overrides, contentOverride{PartName: partName, ContentType: contentType})
}

// SetMainDocument 指定包的主文档部件，对应 _rels/.rels 里的 rId1。
func (p *Package) SetMainDocument(partName string) {
	p.mainPart = partName
}

// SetCoreProperties 登记文档属性，必须在 WriteContentTypes 之前调用。
// 全部字段为零时忽略该调用；否则 WriteContentTypes 会声明 docProps/core.xml，
// WriteRootRels 会补上对应关系，WriteCoreProperties 会写出该部件。
func (p *Package) SetCoreProperties(props CoreProperties) {
	if props.isZero() {
		return
	}
	p.core = &props
	if !p.hasOverride(corePropsPartName) {
		p.overrides = append(p.overrides, contentOverride{
			PartName:    corePropsPartName,
			ContentType: corePropsContentType,
		})
	}
}

// hasOverride 报告部件是否已登记专用内容类型。
func (p *Package) hasOverride(partName string) bool {
	for _, override := range p.overrides {
		if override.PartName == partName {
			return true
		}
	}
	return false
}

// WriteContentTypes 写出 [Content_Types].xml。它必须是包里的第一个部件。
func (p *Package) WriteContentTypes() error {
	if p.closed {
		return errPackageClosed
	}
	if err := p.writeXML(PartContentTypes, contentTypes{
		XMLName:   xml.Name{Local: "Types"},
		Namespace: NamespaceContentTypes,
		Defaults:  p.defaults,
		Overrides: p.overrides,
	}); err != nil {
		return err
	}
	p.written = true
	p.coreDeclared = p.core != nil && p.hasOverride(corePropsPartName)
	return nil
}

// WriteRootRels 写出 _rels/.rels：rId1 指向主文档，登记了文档属性时
// rId2 指向 docProps/core.xml。
func (p *Package) WriteRootRels() error {
	if p.mainPart == "" {
		return errMainDocumentMissing
	}
	rels := []Relationship{{
		ID:     "rId1",
		Type:   RelOfficeDocument,
		Target: p.mainPart,
	}}
	if p.coreDeclared {
		rels = append(rels, Relationship{
			ID:     "rId2",
			Type:   RelCoreProperties,
			Target: PartCoreProps,
		})
	}
	return p.WriteRelationships(PartRootRels, rels)
}

// WriteRelationships 写出部件级关系表，name 形如
// "word/_rels/document.xml.rels"。
func (p *Package) WriteRelationships(name string, list []Relationship) error {
	return p.WriteXML(name, relationships{
		XMLName:   xml.Name{Local: "Relationships"},
		Namespace: NamespacePackageRels,
		List:      list,
	})
}

// WriteXML 写出带 XML 声明的部件，静态内容缩进两格。正文等混合内容
// 不要走这里：缩进会在文本节点里插入空白。
func (p *Package) WriteXML(name string, payload any) error {
	if err := p.checkWritable(); err != nil {
		return err
	}
	return p.writeXML(name, payload)
}

// WriteRaw 写出原始字节部件。
func (p *Package) WriteRaw(name string, data []byte) error {
	if err := p.checkWritable(); err != nil {
		return err
	}
	return p.writeRaw(name, data)
}

// Create 打开一个 ZIP 条目，供流式写入领域 XML 使用。
// Modified 取零值，保证同一输入产出字节相同的包。
func (p *Package) Create(name string) (io.Writer, error) {
	if err := p.checkWritable(); err != nil {
		return nil, err
	}
	return p.create(name)
}

// WriteCoreProperties 写出 docProps/core.xml；未登记文档属性时是空操作。
func (p *Package) WriteCoreProperties() error {
	if p.core == nil {
		return nil
	}
	if !p.coreDeclared {
		return errCorePropertiesNotDeclared
	}
	payload := coreProps{
		CP:      NamespaceCoreProps,
		DC:      NamespaceDC,
		Title:   dcTextPtr(p.core.Title),
		Creator: dcTextPtr(p.core.Creator),
	}
	if !p.core.Created.IsZero() || !p.core.Modified.IsZero() {
		payload.DCTerms = NamespaceDCTerms
		payload.XSI = NamespaceXSI
	}
	if !p.core.Created.IsZero() {
		payload.Created = &dcText{
			XSIType: "dcterms:W3CDTF",
			Value:   p.core.Created.UTC().Format(time.RFC3339),
		}
	}
	if !p.core.Modified.IsZero() {
		payload.Modified = &dcText{
			XSIType: "dcterms:W3CDTF",
			Value:   p.core.Modified.UTC().Format(time.RFC3339),
		}
	}
	return p.WriteXML(PartCoreProps, payload)
}

// Close 关闭 ZIP。重复调用是空操作。
func (p *Package) Close() error {
	if p.closed {
		return nil
	}
	p.closed = true
	return p.archive.Close()
}

// checkWritable 要求内容类型已写出且包尚未关闭。
func (p *Package) checkWritable() error {
	switch {
	case !p.written:
		return errContentTypesNotWritten
	case p.closed:
		return errPackageClosed
	}
	return nil
}

// create 打开一个新的 ZIP 条目。重复的部件名会被拒绝：OPC 包中同一部件
// 只能出现一次，ZIP 允许重名会让阅读器取到不确定的内容。
func (p *Package) create(name string) (io.Writer, error) {
	if _, ok := p.parts[name]; ok {
		return nil, fmt.Errorf("%w: %s", errDuplicatePart, name)
	}
	header := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Time{}}
	entry, err := p.archive.CreateHeader(header)
	if err != nil {
		return nil, fmt.Errorf("创建 OOXML 部件 %s 失败: %w", name, err)
	}
	p.parts[name] = struct{}{}
	return entry, nil
}

// writeXML 写出带 XML 声明的部件，不检查内容类型是否已写出。
// WriteContentTypes 自身也用它，否则无法写出第一个部件。
func (p *Package) writeXML(name string, payload any) error {
	entry, err := p.create(name)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(entry, xml.Header); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", name, err)
	}
	encoder := xml.NewEncoder(entry)
	encoder.Indent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		return fmt.Errorf("序列化 %s 失败: %w", name, err)
	}
	return encoder.Flush()
}

// writeRaw 写出原始字节部件，不检查内容类型是否已写出。
func (p *Package) writeRaw(name string, data []byte) error {
	entry, err := p.create(name)
	if err != nil {
		return err
	}
	if _, err := entry.Write(data); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", name, err)
	}
	return nil
}

// contentTypes 是 [Content_Types].xml 的根。
type contentTypes struct {
	XMLName   xml.Name          `xml:"Types"`
	Namespace string            `xml:"xmlns,attr"` //nolint:tagliatelle // xmlns 是 XML 命名空间声明，不是字段名
	Defaults  []contentDefault  `xml:"Default"`
	Overrides []contentOverride `xml:"Override"`
}

type contentDefault struct {
	Extension   string `xml:"Extension,attr"`
	ContentType string `xml:"ContentType,attr"`
}

type contentOverride struct {
	PartName    string `xml:"PartName,attr"`
	ContentType string `xml:"ContentType,attr"`
}

type relationships struct {
	XMLName   xml.Name       `xml:"Relationships"`
	Namespace string         `xml:"xmlns,attr"` //nolint:tagliatelle // xmlns 是 XML 命名空间声明，不是字段名
	List      []Relationship `xml:"Relationship"`
}

// coreProps 是 docProps/core.xml 的根。dcterms 与 xsi 命名空间只在
// 有时间戳时声明，避免无时间戳的文档多出无用声明。
type coreProps struct {
	XMLName  xml.Name `xml:"cp:coreProperties"`
	CP       string   `xml:"xmlns:cp,attr"`
	DC       string   `xml:"xmlns:dc,attr"`
	DCTerms  string   `xml:"xmlns:dcterms,attr,omitempty"`
	XSI      string   `xml:"xmlns:xsi,attr,omitempty"`
	Title    *dcText  `xml:"dc:title,omitempty"`
	Creator  *dcText  `xml:"dc:creator,omitempty"`
	Created  *dcText  `xml:"dcterms:created,omitempty"`
	Modified *dcText  `xml:"dcterms:modified,omitempty"`
}

type dcText struct {
	XSIType string `xml:"xsi:type,attr,omitempty"`
	Value   string `xml:",chardata"`
}

// dcTextPtr 返回承载文本的元素，空串返回 nil 以省略该元素。
func dcTextPtr(value string) *dcText {
	if value == "" {
		return nil
	}
	return &dcText{Value: value}
}
