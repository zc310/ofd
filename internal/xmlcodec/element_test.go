package xmlcodec

import (
	"strings"
	"testing"
)

func TestElementText(t *testing.T) {
	for _, test := range []struct {
		name string
		doc  func() *Element
		want string
	}{
		{"无文本", func() *Element { return NewElement("A") }, ""},
		{"单段文本", func() *Element {
			e := NewElement("A")
			e.CreateText("hello")
			return e
		}, "hello"},
		{"注释后的文本", func() *Element {
			e := NewElement("A")
			e.CreateText("hello ")
			e.CreateComment("忽略")
			e.CreateText("world")
			return e
		}, "hello world"},
		{"子元素截断", func() *Element {
			e := NewElement("A")
			e.CreateText("first")
			e.CreateElement("B")
			e.CreateText("second")
			return e
		}, "first"},
		{"CDATA 参与拼接", func() *Element {
			e := NewElement("A")
			e.CreateText("a")
			e.CreateCData("b")
			return e
		}, "ab"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.doc().Text(); got != test.want {
				t.Fatalf("Text() = %q，期望 %q", got, test.want)
			}
		})
	}
}

func TestElementSetText(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func() *Element
		text  string
		want  []string
	}{
		{"插入", func() *Element { return NewElement("A") }, "x", []string{"x"}},
		{"替换", func() *Element { e := NewElement("A"); e.CreateText("old"); return e }, "new", []string{"new"}},
		{"合并", func() *Element {
			e := NewElement("A")
			e.CreateText("a")
			e.CreateText("b")
			return e
		}, "c", []string{"c"}},
		{"删除", func() *Element { e := NewElement("A"); e.CreateText("old"); return e }, "", nil},
		{"保留子元素", func() *Element {
			e := NewElement("A")
			e.CreateText("old")
			e.CreateElement("B")
			return e
		}, "new", []string{"new", "B"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			element := test.setup()
			element.SetText(test.text)
			var got []string
			for _, child := range element.Child {
				switch child.Kind {
				case TextNode:
					got = append(got, child.Data)
				case ElementNode:
					got = append(got, child.Element.Tag)
				case CommentNode, DirectiveNode, ProcInstNode:
					// 其他节点类型不在本测试范围内。
				}
			}
			if strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Fatalf("子节点 = %v，期望 %v", got, test.want)
			}
		})
	}
}

func TestElementAttr(t *testing.T) {
	element := NewElement("A")
	element.CreateAttr("ID", "1")
	element.CreateAttr("ofd:ID", "2")
	element.CreateAttr("Value", "v")
	if got := element.SelectAttrValue("ID", ""); got != "1" {
		t.Fatalf("无前缀选择 = %q，期望第一个 ID", got)
	}
	if got := element.SelectAttrValue("ofd:ID", ""); got != "2" {
		t.Fatalf("带前缀选择 = %q，期望 2", got)
	}
	if got := element.SelectAttrValue("Missing", "dflt"); got != "dflt" {
		t.Fatalf("缺失属性 = %q，期望 dflt", got)
	}
	if !element.RemoveAttr("ofd:ID") {
		t.Fatal("RemoveAttr 未删除属性")
	}
	if element.SelectAttr("ofd:ID") != nil {
		t.Fatal("属性仍然存在")
	}
	if element.RemoveAttr("ofd:ID") {
		t.Fatal("重复删除应返回 false")
	}
}

func TestElementNamespaceURI(t *testing.T) {
	root := NewElement("ofd:Root")
	root.CreateAttr("xmlns:ofd", Namespace)
	child := root.CreateElement("ofd:Child")
	if got := child.NamespaceURI(); got != Namespace {
		t.Fatalf("继承前缀绑定 = %q，期望 %q", got, Namespace)
	}
	ext := child.CreateElement("ext:Value")
	ext.CreateAttr("xmlns:ext", "urn:ext")
	if got := ext.NamespaceURI(); got != "urn:ext" {
		t.Fatalf("局部前缀绑定 = %q", got)
	}
	plain := root.CreateElement("Plain")
	if got := plain.NamespaceURI(); got != "" {
		t.Fatalf("无默认命名空间 = %q", got)
	}
	root.CreateAttr("xmlns", "urn:default")
	if got := plain.NamespaceURI(); got != "urn:default" {
		t.Fatalf("默认命名空间 = %q", got)
	}
}

func TestElementChildElements(t *testing.T) {
	root := NewElement("Root")
	a := root.CreateElement("A")
	root.CreateText("text")
	b := root.CreateElement("B")
	root.CreateComment("comment")
	elements := root.ChildElements()
	if len(elements) != 2 || elements[0] != a || elements[1] != b {
		t.Fatalf("ChildElements = %v", elements)
	}
	var seq []*Element
	for element := range root.ChildElementsSeq() {
		seq = append(seq, element)
	}
	if len(seq) != 2 || seq[0] != a || seq[1] != b {
		t.Fatalf("ChildElementsSeq = %v", seq)
	}
}

func TestElementInsertRemove(t *testing.T) {
	root := NewElement("Root")
	a := root.CreateElement("A")
	b := root.CreateElement("B")
	root.CreateText("t")
	if a.Index() != 0 || b.Index() != 1 {
		t.Fatalf("初始索引 A=%d B=%d", a.Index(), b.Index())
	}
	// 同一父元素内移动：B 移到最前。
	root.InsertChildAt(0, b)
	if b.Index() != 0 || a.Index() != 1 {
		t.Fatalf("移动后索引 B=%d A=%d", b.Index(), a.Index())
	}
	if root.Child[0].Element != b || root.Child[1].Element != a {
		t.Fatal("移动后顺序错误")
	}
	// 删除元素后，后续节点索引前移。
	root.RemoveChild(b)
	if a.Index() != 0 || root.Child[1].Kind != TextNode {
		t.Fatalf("删除后索引 A=%d", a.Index())
	}
	// 叶节点按位置删除。
	if node := root.RemoveChildAt(1); node.Kind != TextNode {
		t.Fatalf("未删除叶节点: %+v", node)
	}
	if len(root.Child) != 1 {
		t.Fatalf("剩余子节点 = %d", len(root.Child))
	}
	// 未挂接的元素删除返回 nil。
	if root.RemoveChild(NewElement("X")) != nil {
		t.Fatal("删除非子节点应返回 nil")
	}
	if !a.Remove() {
		t.Fatal("Remove 失败")
	}
	if a.Parent() != nil || a.Index() != -1 {
		t.Fatal("移除后父元素或索引未清空")
	}
}

func TestElementAddChildMoves(t *testing.T) {
	root := NewElement("Root")
	a := root.CreateElement("A")
	other := NewElement("Other")
	other.AddChild(a)
	if a.Parent() != other || len(root.Child) != 0 {
		t.Fatal("AddChild 未从原父元素移除")
	}
}

func TestElementCopy(t *testing.T) {
	root := NewElement("Root")
	root.CreateAttr("ID", "1")
	child := root.CreateElement("Child")
	child.CreateText("text")
	clone := root.Copy()
	if clone.Parent() != nil {
		t.Fatal("副本不应有父元素")
	}
	if clone.SelectAttrValue("ID", "") != "1" {
		t.Fatal("属性未复制")
	}
	clonedChild := clone.ChildElements()[0]
	if clonedChild.Parent() != clone {
		t.Fatal("副本子元素父指针错误")
	}
	if clonedChild.Text() != "text" {
		t.Fatal("文本未复制")
	}
	// 修改副本不影响原树。
	clonedChild.SetText("changed")
	if child.Text() != "text" {
		t.Fatal("副本与原树共享了文本")
	}
}

func TestDocumentCopy(t *testing.T) {
	doc := NewDocument()
	root := doc.CreateElement("Root")
	root.CreateElement("Child")
	clone := doc.Copy()
	clonedRoot := clone.Root()
	if clonedRoot == nil {
		t.Fatal("副本缺少根元素")
	}
	if clonedRoot.Parent() != &clone.Element {
		t.Fatal("副本根元素的父元素不是副本文档")
	}
	if clonedRoot.ChildElements()[0].Parent() != clonedRoot {
		t.Fatal("副本子元素父指针错误")
	}
	root.CreateElement("Later")
	if len(clonedRoot.ChildElements()) != 1 {
		t.Fatal("副本与原文档共享了子节点")
	}
}

func TestFindElements(t *testing.T) {
	const data = `<?xml version="1.0"?>
<ofd:Root xmlns:ofd="http://www.ofdspec.org/2016" xmlns:ext="urn:ext">
  <ofd:Content>
    <ofd:Layer>
      <ofd:TextObject ID="1"><ofd:TextCode>甲</ofd:TextCode></ofd:TextObject>
      <ofd:TextObject ID="2"><ofd:TextCode>乙</ofd:TextCode><ofd:TextCode>丙</ofd:TextCode></ofd:TextObject>
      <ext:TextObject ID="3"><ext:TextCode>丁</ext:TextCode></ext:TextObject>
    </ofd:Layer>
  </ofd:Content>
  <ofd:Data>
    <ofd:Value>v</ofd:Value>
  </ofd:Data>
</ofd:Root>`
	doc, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	format := func(elements []*Element) []string {
		result := make([]string, 0, len(elements))
		for _, element := range elements {
			result = append(result, element.FullTag()+"|"+strings.TrimSpace(element.Text()))
		}
		return result
	}
	for _, test := range []struct {
		path string
		want []string
	}{
		{"Content", []string{"ofd:Content|"}},
		{"./Content/Layer", []string{"ofd:Layer|"}},
		{"Content/Layer/TextObject", []string{"ofd:TextObject|", "ofd:TextObject|", "ext:TextObject|"}},
		{".//TextObject", []string{"ofd:TextObject|", "ofd:TextObject|", "ext:TextObject|"}},
		{".//TextCode", []string{"ofd:TextCode|甲", "ofd:TextCode|乙", "ofd:TextCode|丙", "ext:TextCode|丁"}},
		{"./Data/Value", []string{"ofd:Value|v"}},
		{".//Value", []string{"ofd:Value|v"}},
		{"TextObject", nil},
		{"./Content/Layer/TextObject/TextCode", []string{"ofd:TextCode|甲", "ofd:TextCode|乙", "ofd:TextCode|丙", "ext:TextCode|丁"}},
	} {
		t.Run(test.path, func(t *testing.T) {
			got := format(doc.Root().FindElements(test.path))
			if strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Fatalf("FindElements(%q) = %v，期望 %v", test.path, got, test.want)
			}
			first := doc.Root().FindElement(test.path)
			if (first == nil) != (len(test.want) == 0) {
				t.Fatalf("FindElement(%q) = %v，期望有无结果与 FindElements 一致", test.path, first)
			}
		})
	}
	// ".//*" 按 etree 的广度优先顺序枚举全部后代。
	all := doc.Root().FindElements(".//*")
	if len(all) != 11 {
		t.Fatalf(".//* 命中 %d 个元素，期望 11", len(all))
	}
	if all[0].FullTag() != "ofd:Content" || all[1].FullTag() != "ofd:Data" || all[2].FullTag() != "ofd:Layer" {
		t.Fatalf(".//* 顺序不是广度优先: %s, %s, %s", all[0].FullTag(), all[1].FullTag(), all[2].FullTag())
	}
}

func TestCompilePathRejectsUnsupported(t *testing.T) {
	for _, path := range []string{".//A[@id]", "./A[1]", ".//A[text()='x']"} {
		if _, err := CompilePath(path); err == nil {
			t.Fatalf("路径 %q 应返回错误", path)
		}
	}
	if _, err := CompilePath(".//A/B*"); err != nil {
		t.Fatalf("合法路径返回错误: %v", err)
	}
}
