package flow

// 内容块类型，供 Block.Kind 及相关调用使用；空 Kind 等同于 KindParagraph。
const (
	// KindParagraph 表示正文段落。
	KindParagraph = "paragraph"
	// KindHeading 表示一至六级标题，级别由 Block.Level 指定。
	KindHeading = "heading"
	// KindRecipient 表示公文主送机关。
	KindRecipient = "recipient"
	// KindListItem 表示单个列表项，标记由 Block.Marker 指定。
	KindListItem = "list_item"
	// KindCallout 表示提示框，内容由 Block.Callout 指定。
	KindCallout = "callout"
	// KindQuote 表示带左侧竖线的引用段落。
	KindQuote = "quote"
	// KindCode 表示代码块，源码由 Block.Text 指定。
	KindCode = "code"
	// KindThematicBreak 表示水平分隔线。
	KindThematicBreak = "thematic_break"
	// KindImage 表示块级图片，内容由 Block.Image 指定。
	KindImage = "image"
	// KindTable 表示表格，内容由 Block.Table 指定。
	KindTable = "table"
	// KindFixed 表示固定图元区域，内容由 Block.Fixed 指定。
	KindFixed = "fixed"
	// KindTOC 表示自动目录，配置由 Block.TOC 指定。
	KindTOC = "toc"
	// KindSection 表示分节，配置由 Block.Section 指定。
	KindSection = "section"
	// KindPageBreak 表示显式换物理页。
	KindPageBreak = "page_break"
	// KindColumnBreak 表示显式换栏，最后一栏后换页。
	KindColumnBreak = "column_break"
)
