package xmlcodec

import (
	"testing"
)

// 基准结果汇总到包级变量，避免编译器消除被测操作。
var (
	benchOFDDoc *Document //nolint:gochecknoglobals // 保留基准输出，防止编译器消除被测操作。
	benchNumber int       //nolint:gochecknoglobals // 保留基准输出，防止编译器消除被测操作。
)

func benchmarkDocument(b *testing.B) *Document {
	b.Helper()
	doc, err := Parse(benchmarkXML(1000))
	if err != nil {
		b.Fatal(err)
	}
	return doc
}

func walkOFD(e *Element, fn func(*Element)) {
	fn(e)
	for child := range e.ChildElementsSeq() {
		walkOFD(child, fn)
	}
}

// BenchmarkTreeCopy 测量整棵文档树的深拷贝。
func BenchmarkTreeCopy(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	for b.Loop() {
		benchOFDDoc = doc.Copy()
	}
}

// BenchmarkTreeText 测量遍历全部元素并读取文本。
func BenchmarkTreeText(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	for b.Loop() {
		total := 0
		walkOFD(doc.Root(), func(e *Element) { total += len(e.Text()) })
		benchNumber = total
	}
}

// BenchmarkTreeChildElements 测量遍历全部元素并枚举子元素。
func BenchmarkTreeChildElements(b *testing.B) {
	doc := benchmarkDocument(b)
	b.Run("Slice", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			count := 0
			walkOFD(doc.Root(), func(e *Element) { count += len(e.ChildElements()) })
			benchNumber = count
		}
	})
	b.Run("Seq", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			count := 0
			walkOFD(doc.Root(), func(e *Element) {
				for range e.ChildElementsSeq() {
					count++
				}
			})
			benchNumber = count
		}
	})
}

// BenchmarkTreeSelectAttrValue 测量遍历全部元素并读取属性。
func BenchmarkTreeSelectAttrValue(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	for b.Loop() {
		total := 0
		walkOFD(doc.Root(), func(e *Element) { total += len(e.SelectAttrValue("ID", "")) })
		benchNumber = total
	}
}

// BenchmarkTreeNamespaceURI 测量遍历全部元素并解析命名空间。
func BenchmarkTreeNamespaceURI(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	for b.Loop() {
		total := 0
		walkOFD(doc.Root(), func(e *Element) { total += len(e.NamespaceURI()) })
		benchNumber = total
	}
}

// BenchmarkTreeFindElements 测量后代路径查找。
func BenchmarkTreeFindElements(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	for b.Loop() {
		benchNumber = len(doc.Root().FindElements(".//TextObject"))
	}
}

// BenchmarkTreeInsertRemove 测量在大量子节点的父元素中插入并删除元素，
// 覆盖兄弟索引维护成本。
func BenchmarkTreeInsertRemove(b *testing.B) {
	doc := benchmarkDocument(b)
	b.ReportAllocs()
	root := doc.Root()
	for b.Loop() {
		probe := root.CreateElement("ofd:Probe")
		root.InsertChildAt(0, probe)
		root.RemoveChild(probe)
	}
}

// buildOp 是从同一份文档预先提取的建树操作。
type buildOp struct {
	kind uint8 // opElement、opAttr、opText 或 opEnd
	a, b string
}

const (
	opElement uint8 = iota
	opAttr
	opText
	opEnd
)

func collectBuildOps(e *Element, ops *[]buildOp) {
	*ops = append(*ops, buildOp{kind: opElement, a: e.FullTag()})
	for _, attr := range e.Attr {
		*ops = append(*ops, buildOp{kind: opAttr, a: attr.FullKey(), b: attr.Value})
	}
	for _, child := range e.Child {
		switch child.Kind {
		case ElementNode:
			collectBuildOps(child.Element, ops)
		case TextNode:
			*ops = append(*ops, buildOp{kind: opText, a: child.Data})
		case CommentNode, DirectiveNode, ProcInstNode:
			// 注释、指令和处理指令不参与建树基准。
		}
	}
	*ops = append(*ops, buildOp{kind: opEnd})
}

// BenchmarkTreeBuild 用元素、属性和文本操作序列构造树，
// 测量节点分配和挂接成本，不包含 XML 词法分析。
func BenchmarkTreeBuild(b *testing.B) {
	doc := benchmarkDocument(b)
	var ops []buildOp
	for _, child := range doc.Child {
		if child.Kind == ElementNode {
			collectBuildOps(child.Element, &ops)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		built := NewDocument()
		parent := &built.Element
		for _, op := range ops {
			switch op.kind {
			case opElement:
				parent = parent.CreateElement(op.a)
			case opAttr:
				parent.CreateAttr(op.a, op.b)
			case opText:
				parent.CreateText(op.a)
			case opEnd:
				parent = parent.Parent()
			}
		}
		benchOFDDoc = built
	}
}
