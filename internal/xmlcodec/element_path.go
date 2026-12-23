package xmlcodec

import (
	"iter"
	"strings"
)

// Path 是编译后的简化 XPath，只覆盖仓库实际使用的子集：
// 子元素名（可带前缀）、"*" 通配、"//" 后代、"." 当前元素、".." 父元素和开头的 "/"。
// 方括号过滤、属性选择等完整 XPath 语法不支持，编译时返回错误。
type Path struct {
	segments []pathSegment
	// dedup 在后代段可能重复命中同一元素时需要去重。
	dedup bool
}

type pathKind uint8

const (
	pathSelf pathKind = iota
	pathParent
	pathChildren
	pathDescendants
	pathChildTag
	pathRoot
)

type pathSegment struct {
	kind       pathKind
	space, tag string
}

// PathError 表示不支持或无效的 XML 路径。
type PathError string

func (e PathError) Error() string { return "XML 路径 " + string(e) + " 包含不支持的语法" }

// CompilePath 解析简化 XPath。空段（"//"）表示自身及全部后代。
func CompilePath(path string) (Path, error) {
	// 与 etree 一致：以 "//" 结尾时补上通配符。
	if strings.HasSuffix(path, "//") {
		path += "*"
	}
	var segments []pathSegment
	descendants, parents, roots := 0, 0, 0
	for piece := range strings.SplitSeq(path, "/") {
		segment := pathSegment{kind: pathDescendants}
		switch {
		case piece == ".":
			segment.kind = pathSelf
		case piece == "..":
			segment.kind = pathParent
			parents++
		case piece == "*":
			segment.kind = pathChildren
		case piece == "" && len(segments) == 0:
			// 开头的 "/" 从最顶层元素开始。
			segment.kind = pathRoot
			roots++
		case piece == "":
			descendants++
		case strings.ContainsAny(piece, "[]()@'=\" "):
			return Path{}, PathError(path)
		default:
			segment.kind = pathChildTag
			segment.space, segment.tag = splitName(piece)
		}
		segments = append(segments, segment)
	}
	// 只有一个后代段且没有父/根段时，每个元素最多命中一次；其余路径去重。
	dedup := descendants > 1 || parents > 0 || roots > 0
	return Path{segments: segments, dedup: dedup}, nil
}

// MustCompilePath 与 CompilePath 相同，路径无效时 panic。
func MustCompilePath(path string) Path {
	p, err := CompilePath(path)
	if err != nil {
		panic(err)
	}
	return p
}

// FindElement 返回路径匹配的第一个元素，没有时返回 nil；路径无效时 panic。
func (e *Element) FindElement(path string) *Element {
	for element := range e.FindElementsSeq(path) {
		return element
	}
	return nil
}

// FindElements 返回路径匹配的全部元素；路径无效时 panic。
func (e *Element) FindElements(path string) []*Element {
	var elements []*Element
	for element := range e.FindElementsSeq(path) {
		elements = append(elements, element)
	}
	return elements
}

// FindElementsSeq 迭代路径匹配的元素，不分配结果切片；路径无效时 panic。
func (e *Element) FindElementsSeq(path string) iter.Seq[*Element] {
	return e.FindElementsPathSeq(MustCompilePath(path))
}

// FindElementsPath 返回已编译路径匹配的全部元素。
// 未要求去重时直接返回遍历缓冲区，不再复制结果。
func (e *Element) FindElementsPath(path Path) []*Element {
	elements := path.walk(e)
	if !path.dedup {
		return elements
	}
	seen := make(map[*Element]bool, len(elements))
	result := elements[:0]
	for _, element := range elements {
		if !seen[element] {
			seen[element] = true
			result = append(result, element)
		}
	}
	return result
}

// FindElementsPathSeq 迭代已编译路径匹配的元素。
func (e *Element) FindElementsPathSeq(path Path) iter.Seq[*Element] {
	return func(yield func(*Element) bool) {
		for _, element := range e.FindElementsPath(path) {
			if !yield(element) {
				return
			}
		}
	}
}

// walk 在 start 上依次应用路径段。每段对当前候选集按顺序展开，
// 与 etree 的队列式遍历一致：后代段按广度优先枚举自身和全部后代，
// 因此多段路径的命中顺序也相同。两段候选缓冲交替复用，
// 后代段紧跟子元素选择时直接融合，避免生成中间后代切片。
func (p Path) walk(start *Element) []*Element {
	current := []*Element{start}
	var next, scratch []*Element
	for index := 0; index < len(p.segments); index++ {
		segment := p.segments[index]
		next = next[:0]
		if segment.kind == pathDescendants && index+1 < len(p.segments) && p.segments[index+1].childSelector() {
			selector := p.segments[index+1]
			for _, element := range current {
				queue := scratch[:0]
				queue = append(queue, element)
				for head := 0; head < len(queue); head++ {
					node := queue[head]
					for _, child := range node.Child {
						if child.Kind != ElementNode {
							continue
						}
						if selector.matches(child.Element) {
							next = append(next, child.Element)
						}
						queue = append(queue, child.Element)
					}
				}
				scratch = queue
			}
			index++ // 融合的后代段与选择段都已处理。
		} else {
			for _, element := range current {
				switch segment.kind {
				case pathSelf:
					next = append(next, element)
				case pathParent:
					if element.parent != nil {
						next = append(next, element.parent)
					}
				case pathRoot:
					root := element
					for root.parent != nil {
						root = root.parent
					}
					next = append(next, root)
				case pathDescendants:
					// 后代段包含自身，与 etree 的 selectDescendants 一致。
					queue := scratch[:0]
					queue = append(queue, element)
					for head := 0; head < len(queue); head++ {
						node := queue[head]
						next = append(next, node)
						for _, child := range node.Child {
							if child.Kind == ElementNode {
								queue = append(queue, child.Element)
							}
						}
					}
					scratch = queue
				case pathChildren:
					for _, child := range element.Child {
						if child.Kind == ElementNode {
							next = append(next, child.Element)
						}
					}
				case pathChildTag:
					for _, child := range element.Child {
						if child.Kind == ElementNode && segment.matches(child.Element) {
							next = append(next, child.Element)
						}
					}
				}
			}
		}
		current, next = next, current
		if len(current) == 0 {
			return nil
		}
	}
	return current
}

// childSelector 报告该段是否只按子元素选择，可与前一个后代段融合。
func (s pathSegment) childSelector() bool {
	return s.kind == pathChildren || s.kind == pathChildTag
}

// matches 报告元素是否满足该段的选择条件。
func (s pathSegment) matches(element *Element) bool {
	if s.kind == pathChildren {
		return true
	}
	return element.Tag == s.tag && (s.space == "" || element.Space == s.space)
}
