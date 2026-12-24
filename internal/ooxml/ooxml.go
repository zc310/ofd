// Package ooxml 提供 ECMA-376 OPC 包的公共写入骨架。
//
// DOCX、PPTX 等格式包共用 ZIP 生命周期、[Content_Types].xml、关系表、
// 核心属性与常用命名空间，各自只保留领域 XML（w:、p:、a: 等）。
// 本包不引入格式语义，也不依赖文字提取或渲染层。
package ooxml

// OPC 命名空间。
const (
	// NamespaceContentTypes 是 [Content_Types].xml 的命名空间。
	NamespaceContentTypes = "http://schemas.openxmlformats.org/package/2006/content-types"
	// NamespacePackageRels 是包级关系表的命名空间。
	NamespacePackageRels = "http://schemas.openxmlformats.org/package/2006/relationships"
	// NamespaceRelationships 是文档内关系类型的基址。
	NamespaceRelationships = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	// NamespaceCoreProps 是 docProps/core.xml 的命名空间。
	NamespaceCoreProps = "http://schemas.openxmlformats.org/package/2006/metadata/core-properties"
	// NamespaceDC 是 Dublin Core 元素命名空间。
	NamespaceDC = "http://purl.org/dc/elements/1.1/"
	// NamespaceDCTerms 是 Dublin Core Terms 命名空间，承载创建时间等。
	NamespaceDCTerms = "http://purl.org/dc/terms/"
	// NamespaceXSI 是 XML Schema 实例命名空间。
	NamespaceXSI = "http://www.w3.org/2001/XMLSchema-instance"
)

// OPC 部件名。
const (
	// PartContentTypes 是内容类型部件，按惯例必须最先写入。
	PartContentTypes = "[Content_Types].xml"
	// PartRootRels 是包级关系部件。
	PartRootRels = "_rels/.rels"
	// PartCoreProps 是文档属性部件。
	PartCoreProps = "docProps/core.xml"
)

// 常用关系类型。
const (
	// RelOfficeDocument 指向包的主文档部件。
	RelOfficeDocument = NamespaceRelationships + "/officeDocument"
	// RelCoreProperties 指向文档属性部件。
	RelCoreProperties = NamespacePackageRels + "/metadata/core-properties"
	// RelImage 指向图片部件。
	RelImage = NamespaceRelationships + "/image"
	// RelStyles 指向样式部件。
	RelStyles = NamespaceRelationships + "/styles"
	// RelNumbering 指向编号定义部件。
	RelNumbering = NamespaceRelationships + "/numbering"
)

// 图片 MIME 类型。
const (
	MIMEImagePNG  = "image/png"
	MIMEImageJPEG = "image/jpeg"
	MIMEImageGIF  = "image/gif"
	MIMEImageBMP  = "image/bmp"
	MIMEImageTIFF = "image/tiff"
	MIMEImageEMF  = "image/x-emf"
	MIMEImageWMF  = "image/x-wmf"
)

// EMUPerMillimeter 是 EMU 与毫米的换算系数：1mm = 36000 EMU。
// DrawingML 的尺寸（cx/cy）一律用 EMU，而 OOXML 其余部分用 twip。
const EMUPerMillimeter = 36000.0

// EMU 把毫米换算成 EMU。
func EMU(mm float64) int64 { return int64(mm*EMUPerMillimeter + 0.5) }

// imageType 是图片扩展名与 MIME 类型的固定配对。
type imageType struct {
	extension   string
	contentType string
}

// imageTypes 返回常见图片格式的固定顺序表。用函数而不是包级变量，
// 避免全局可变状态，同时保证同一份输入产出字节相同的包。
func imageTypes() []imageType {
	return []imageType{
		{"png", MIMEImagePNG},
		{"jpeg", MIMEImageJPEG},
		{"jpg", MIMEImageJPEG},
		{"gif", MIMEImageGIF},
		{"bmp", MIMEImageBMP},
		{"tif", MIMEImageTIFF},
		{"tiff", MIMEImageTIFF},
		{"emf", MIMEImageEMF},
		{"wmf", MIMEImageWMF},
	}
}

// ImageContentType 返回扩展名对应的图片 MIME 类型。扩展名不含点。
func ImageContentType(extension string) (string, bool) {
	for _, image := range imageTypes() {
		if image.extension == extension {
			return image.contentType, true
		}
	}
	return "", false
}

// AddImageDefaults 把常见图片格式登记为内容类型 Default 项，顺序固定。
func (p *Package) AddImageDefaults() {
	for _, image := range imageTypes() {
		p.AddDefault(image.extension, image.contentType)
	}
}
