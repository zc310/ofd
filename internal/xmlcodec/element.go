package xmlcodec

import (
	"iter"
	"strings"
)

// NodeKind 区分元素子节点的种类。
type NodeKind uint8

const (
	ElementNode   NodeKind = iota // 元素
	TextNode                      // 文本或 CDATA
	CommentNode                   // 注释
	DirectiveNode                 // 指令
	ProcInstNode                  // 处理指令
)

// Node 是元素的有序子节点。
// 元素通过指针引用；文本等叶节点把数据内联在切片里，不再单独分配，
// 避免接口装箱和指针追逐。
type Node struct {
	Kind    NodeKind
	CDATA   bool   // Kind == TextNode 且内容来自 CDATA 段
	Data    string // 文本、注释、指令内容；处理指令为 "target inst" 原文
	Element *Element
}

// Target 返回处理指令的目标。
func (n Node) Target() string {
	target, _, _ := strings.Cut(n.Data, " ")
	return target
}

// Inst 返回处理指令的正文，没有正文时为空字符串。
func (n Node) Inst() string {
	_, inst, _ := strings.Cut(n.Data, " ")
	return inst
}

// procInstData 拼接处理指令的目标和正文，作为节点保存的原文。
func procInstData(target, inst string) string {
	if inst == "" {
		return target
	}
	return target + " " + inst
}

// Attr 是元素上的一个属性。
type Attr struct {
	Space, Key, Value string // 命名空间前缀、本地名和值
}

// FullKey 返回包含命名空间前缀的属性名。
func (a Attr) FullKey() string {
	if a.Space == "" {
		return a.Key
	}
	return a.Space + ":" + a.Key
}

// Element 表示一个 XML 元素及其属性和有序子节点。
type Element struct {
	Space, Tag string // 命名空间前缀和本地名
	Attr       []Attr // 属性列表
	Child      []Node // 子节点列表
	parent     *Element
	index      int // 在父元素子节点列表中的位置，没有父元素时为 -1
}

// NewElement 创建没有父元素的元素，名称可包含命名空间前缀。
func NewElement(tag string) *Element {
	e := &Element{index: -1}
	e.Space, e.Tag = splitName(tag)
	return e
}

// Parent 返回元素的父元素，没有父元素时返回 nil。
func (e *Element) Parent() *Element { return e.parent }

// Index 返回元素在父元素子节点列表中的位置，没有父元素时返回 -1。
func (e *Element) Index() int { return e.index }

// Remove 从父元素中移除自身；没有父元素时返回 false。
func (e *Element) Remove() bool {
	if e.parent == nil {
		return false
	}
	return e.parent.RemoveChild(e) != nil
}

// FullTag 返回包含命名空间前缀的完整名称。
func (e *Element) FullTag() string {
	if e.Space == "" {
		return e.Tag
	}
	return e.Space + ":" + e.Tag
}

// NamespaceURI 返回元素前缀当前绑定的命名空间 URI。
// 无前缀元素返回默认命名空间；未找到绑定时返回空字符串。
func (e *Element) NamespaceURI() string {
	if e.Space == "" {
		for node := e; node != nil; node = node.parent {
			for i := range node.Attr {
				attr := &node.Attr[i]
				if attr.Space == "" && attr.Key == "xmlns" {
					return attr.Value
				}
			}
		}
		return ""
	}
	return e.namespaceForPrefix(e.Space)
}

// namespaceForPrefix 沿祖先链查找前缀绑定的命名空间 URI。
func (e *Element) namespaceForPrefix(prefix string) string {
	for node := e; node != nil; node = node.parent {
		for i := range node.Attr {
			attr := &node.Attr[i]
			if attr.Space == "xmlns" && attr.Key == prefix {
				return attr.Value
			}
		}
	}
	return ""
}

// Text 返回开始标签之后紧邻的字符数据，忽略其中的注释，
// 遇到第一个非字符数据节点即停止。与 etree 的 Text 语义一致。
func (e *Element) Text() string {
	var text []byte
	first, seen := "", false
	for _, child := range e.Child {
		switch child.Kind { //nolint:exhaustive // 非文本、非注释节点一律终止读取。
		case TextNode:
			if !seen {
				first, seen = child.Data, true
				continue
			}
			if text == nil {
				text = make([]byte, 0, len(first)+len(child.Data))
				text = append(text, first...)
			}
			text = append(text, child.Data...)
		case CommentNode:
			// 注释不打断文本，也不贡献内容。
		default:
			if text != nil {
				return string(text)
			}
			return first
		}
	}
	if text != nil {
		return string(text)
	}
	return first
}

// SetText 用 text 替换开始标签之后紧邻的全部字符数据。
// text 为空时只删除这些字符数据节点。
func (e *Element) SetText(text string) {
	end := 0
	for end < len(e.Child) && e.Child[end].Kind == TextNode {
		end++
	}
	switch {
	case end == 0:
		if text != "" {
			e.insertNodeAt(0, Node{Kind: TextNode, Data: text})
		}
	case text == "":
		e.removeChildren(0, end)
	default:
		e.Child[0].Data = text
		if end > 1 {
			e.removeChildren(1, end)
		}
	}
}

// CreateElement 创建带有指定名称的子元素并追加到末尾，名称可包含前缀。
func (e *Element) CreateElement(tag string) *Element {
	space, local := splitName(tag)
	return e.CreateElementNS(space, local)
}

// CreateElementNS 用已分开的前缀和本地名创建子元素，
// 供解析器直接使用 lexer 结果，避免重复切分和拼接名称。
func (e *Element) CreateElementNS(space, tag string) *Element {
	return e.createElement(nil, space, tag)
}

// createElement 追加子元素；提供 arena 时从块中批量分配。
func (e *Element) createElement(arena *elementArena, space, tag string) *Element {
	var child *Element
	if arena != nil {
		child = arena.new(space, tag)
	} else {
		child = &Element{Space: space, Tag: tag, index: -1}
	}
	child.parent = e
	child.index = len(e.Child)
	e.Child = append(e.Child, Node{Kind: ElementNode, Element: child})
	return child
}

// CreateAttr 追加属性并返回其指针，名称可包含前缀。
// 已存在相同前缀和本地名的属性时只更新值，与 etree 语义一致。
func (e *Element) CreateAttr(key, value string) *Attr {
	space, local := splitName(key)
	return e.CreateAttrNS(space, local, value)
}

// CreateAttrNS 用已分开的前缀和本地名追加属性；
// 相同前缀和本地名已存在时更新值。
func (e *Element) CreateAttrNS(space, key, value string) *Attr {
	for i := range e.Attr {
		if e.Attr[i].Space == space && e.Attr[i].Key == key {
			e.Attr[i].Value = value
			return &e.Attr[i]
		}
	}
	e.Attr = append(e.Attr, Attr{Space: space, Key: key, Value: value})
	return &e.Attr[len(e.Attr)-1]
}

// CreateText 追加普通文本节点，返回其子节点索引。
func (e *Element) CreateText(text string) int {
	e.Child = append(e.Child, Node{Kind: TextNode, Data: text})
	return len(e.Child) - 1
}

// CreateCData 追加标记为 CDATA 的文本节点；写回时仍按普通文本转义。
func (e *Element) CreateCData(text string) int {
	e.Child = append(e.Child, Node{Kind: TextNode, Data: text, CDATA: true})
	return len(e.Child) - 1
}

// CreateComment 追加注释节点，返回其子节点索引。
func (e *Element) CreateComment(text string) int {
	e.Child = append(e.Child, Node{Kind: CommentNode, Data: text})
	return len(e.Child) - 1
}

// CreateProcInst 追加处理指令节点，返回其子节点索引。
func (e *Element) CreateProcInst(target, inst string) int {
	e.Child = append(e.Child, Node{Kind: ProcInstNode, Data: procInstData(target, inst)})
	return len(e.Child) - 1
}

// CreateDirective 追加指令节点，返回其子节点索引。
func (e *Element) CreateDirective(data string) int {
	e.Child = append(e.Child, Node{Kind: DirectiveNode, Data: data})
	return len(e.Child) - 1
}

// NewText 创建普通文本节点。
func NewText(text string) Node { return Node{Kind: TextNode, Data: text} }

// NewCData 创建 CDATA 文本节点。
func NewCData(text string) Node { return Node{Kind: TextNode, Data: text, CDATA: true} }

// SelectElement 返回第一个匹配 tag 的子元素，tag 可包含命名空间前缀；
// 无前缀时匹配任意前缀的同名元素，与 etree 语义一致。
func (e *Element) SelectElement(tag string) *Element {
	space, local := splitName(tag)
	for _, child := range e.Child {
		if child.Kind != ElementNode || child.Element.Tag != local || space != "" && child.Element.Space != space {
			continue
		}
		return child.Element
	}
	return nil
}

// ChildElements 返回全部子元素。
func (e *Element) ChildElements() []*Element {
	var elements []*Element
	for _, child := range e.Child {
		if child.Kind == ElementNode {
			elements = append(elements, child.Element)
		}
	}
	return elements
}

// ChildElementsSeq 按顺序迭代全部子元素，不分配切片。
func (e *Element) ChildElementsSeq() iter.Seq[*Element] {
	return func(yield func(*Element) bool) {
		for _, child := range e.Child {
			if child.Kind == ElementNode && !yield(child.Element) {
				return
			}
		}
	}
}

// SelectAttr 查找属性，key 可包含前缀。无前缀时匹配任意前缀的同名属性，
// 与 etree 的选择语义一致。
func (e *Element) SelectAttr(key string) *Attr {
	space, local := splitName(key)
	for i := range e.Attr {
		attr := &e.Attr[i]
		if attr.Key == local && (space == "" || attr.Space == space) {
			return attr
		}
	}
	return nil
}

// SelectAttrValue 返回属性值，未找到时返回 dflt。
func (e *Element) SelectAttrValue(key, dflt string) string {
	if attr := e.SelectAttr(key); attr != nil {
		return attr.Value
	}
	return dflt
}

// RemoveAttr 删除第一个匹配的属性，返回是否删除。
func (e *Element) RemoveAttr(key string) bool {
	space, local := splitName(key)
	for i := range e.Attr {
		attr := &e.Attr[i]
		if attr.Key == local && (space == "" || attr.Space == space) {
			e.Attr = append(e.Attr[:i], e.Attr[i+1:]...)
			return true
		}
	}
	return false
}

// AddChild 将元素追加为最后一个子节点；元素若已在其他父元素中会先被移除。
func (e *Element) AddChild(element *Element) {
	e.AddNode(Node{Kind: ElementNode, Element: element})
}

// AddNode 将任意节点追加为最后一个子节点；元素会先从原父元素移除。
func (e *Element) AddNode(node Node) {
	if node.Kind == ElementNode && node.Element.parent != nil {
		node.Element.parent.removeChildAt(node.Element.index)
	}
	e.addNode(node)
}

// InsertChildAt 在 index 处插入元素，越界时追加到末尾。
// 元素会先从原父元素移除；index 按移除后的位置计算。
func (e *Element) InsertChildAt(index int, element *Element) {
	e.insertNodeAt(index, Node{Kind: ElementNode, Element: element})
}

// InsertNodeAt 在 index 处插入任意节点，越界时追加到末尾。
func (e *Element) InsertNodeAt(index int, node Node) {
	e.insertNodeAt(index, node)
}

// insertNodeAt 在 index 处插入节点，越界时追加到末尾。
func (e *Element) insertNodeAt(index int, node Node) {
	if index < 0 {
		index = 0
	}
	if index >= len(e.Child) {
		e.addNode(node)
		return
	}
	if node.Kind == ElementNode && node.Element.parent != nil {
		if node.Element.parent == e && node.Element.index < index {
			index--
		}
		node.Element.parent.removeChildAt(node.Element.index)
	}
	e.Child = append(e.Child, Node{})
	copy(e.Child[index+1:], e.Child[index:])
	e.Child[index] = node
	if node.Kind == ElementNode {
		node.Element.parent = e
	}
	for i := index; i < len(e.Child); i++ {
		if e.Child[i].Kind == ElementNode {
			e.Child[i].Element.index = i
		}
	}
}

// RemoveChild 移除指定元素并返回它；元素不属于当前元素时返回 nil。
func (e *Element) RemoveChild(element *Element) *Element {
	if element.parent != e {
		return nil
	}
	e.removeChildAt(element.index)
	return element
}

// RemoveChildAt 移除指定位置的子节点并返回它，越界时返回零值节点。
func (e *Element) RemoveChildAt(index int) Node {
	return e.removeChildAt(index)
}

func (e *Element) removeChildAt(index int) Node {
	if index < 0 || index >= len(e.Child) {
		return Node{}
	}
	node := e.Child[index]
	copy(e.Child[index:], e.Child[index+1:])
	e.Child[len(e.Child)-1] = Node{}
	e.Child = e.Child[:len(e.Child)-1]
	if node.Kind == ElementNode {
		node.Element.parent = nil
		node.Element.index = -1
	}
	for i := index; i < len(e.Child); i++ {
		if e.Child[i].Kind == ElementNode {
			e.Child[i].Element.index = i
		}
	}
	return node
}

func (e *Element) removeChildren(start, end int) {
	removed := end - start
	copy(e.Child[start:], e.Child[end:])
	clear(e.Child[len(e.Child)-removed:])
	e.Child = e.Child[:len(e.Child)-removed]
	for i := start; i < len(e.Child); i++ {
		if e.Child[i].Kind == ElementNode {
			e.Child[i].Element.index = i
		}
	}
}

// Copy 返回元素及全部后代和属性的深拷贝，副本没有父元素。
func (e *Element) Copy() *Element {
	var arena elementArena
	return e.clone(&arena)
}

// clone 深拷贝元素；元素由 arena 批量分配。
func (e *Element) clone(arena *elementArena) *Element {
	clone := arena.new(e.Space, e.Tag)
	clone.Attr = append([]Attr(nil), e.Attr...)
	for _, child := range e.Child {
		if child.Kind == ElementNode {
			clone.addNode(Node{Kind: ElementNode, Element: child.Element.clone(arena)})
			continue
		}
		clone.addNode(child)
	}
	return clone
}

func (e *Element) addNode(node Node) {
	e.Child = append(e.Child, node)
	if node.Kind == ElementNode {
		node.Element.parent = e
		node.Element.index = len(e.Child) - 1
	}
}

// Document 是包含根元素、注释和处理指令的 XML 文档。
// 内嵌元素不参与序列化，只承载文档级子节点。
type Document struct {
	Element
}

// NewDocument 创建没有根元素的文档。
func NewDocument() *Document {
	return &Document{Element{index: -1}}
}

// Root 返回第一个根元素，没有时返回 nil。
func (d *Document) Root() *Element {
	for _, child := range d.Child {
		if child.Kind == ElementNode {
			return child.Element
		}
	}
	return nil
}

// SetRoot 用 e 替换文档的根元素；已有根元素时原位替换，否则追加到末尾。
// e 若属于其他父元素会先被移除。
func (d *Document) SetRoot(e *Element) {
	if e.parent != nil {
		e.parent.RemoveChild(e)
	}
	for i, child := range d.Child {
		if child.Kind != ElementNode {
			continue
		}
		old := child.Element
		old.parent = nil
		old.index = -1
		d.Child[i] = Node{Kind: ElementNode, Element: e}
		e.parent = &d.Element
		e.index = i
		return
	}
	d.addNode(Node{Kind: ElementNode, Element: e})
}

// Copy 返回文档的深拷贝。
func (d *Document) Copy() *Document {
	var arena elementArena
	clone := NewDocument()
	clone.Attr = append([]Attr(nil), d.Attr...)
	for _, child := range d.Child {
		if child.Kind == ElementNode {
			clone.addNode(Node{Kind: ElementNode, Element: child.Element.clone(&arena)})
			continue
		}
		clone.addNode(child)
	}
	return clone
}

// elementArena 按块分配元素，减少大量小对象的分配次数和 GC 标记开销。
// 元素指针指向固定大小的块；只要其中一个元素存活，整块就会保留，
// 因此适合解析、复制这类整体生命周期一致的树。
type elementArena struct {
	block []Element
	used  int
	size  int
}

// 块上限保持较小，避免只保留少量元素时长期占用过多内存。
const (
	elementArenaMin = 8
	elementArenaMax = 64
)

// new 从当前块分配元素，块用完后按倍增大小分配新块。
func (a *elementArena) new(space, tag string) *Element {
	if a.used == len(a.block) {
		size := a.size
		switch {
		case size == 0:
			size = elementArenaMin
		case size < elementArenaMax:
			size *= 2
		}
		a.block = make([]Element, size)
		a.size, a.used = size, 0
	}
	e := &a.block[a.used]
	a.used++
	e.Space, e.Tag, e.index = space, tag, -1
	return e
}

// splitName 在前缀和本地名之间切分，最多使用第一个冒号。
func splitName(name string) (string, string) {
	if space, local, ok := strings.Cut(name, ":"); ok {
		return space, local
	}
	return "", name
}
