package xmlcodec

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestMarshalDocumentPreservesNamespaceScopesAndOriginalTree(t *testing.T) {
	input := "\ufeff" + `<?xml version="1.0" encoding="UTF-8"?><?producer keep?><q:Res xmlns:q="http://www.ofdspec.org/2016" xmlns:ext="urn:extension"><q:Fonts><q:Font ID="1" FontName="a &amp; b"/></q:Fonts><ext:Data xmlns="">before<![CDATA[a<&b]]><!--keep--><Value>no namespace</Value>after</ext:Data></q:Res>`
	doc, err := Parse([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	data, err := MarshalDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Root().Space != "q" {
		t.Fatal("写出不应修改输入树的命名空间前缀")
	}
	for _, fragment := range []string{"<ofd:Res", "<ofd:Fonts>", `<ofd:Font ID="1" FontName="a &amp; b"/>`, "<?producer keep?>", "a&lt;&amp;b", "<!--keep-->", "<Value>no namespace</Value>"} {
		if !strings.Contains(string(data), fragment) {
			t.Errorf("输出未保留 %q: %s", fragment, data)
		}
	}
	if strings.Contains(string(data), "\ufeff") {
		t.Fatal("输出声明之后不应带 BOM")
	}
	parsed, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	extension := parsed.Root().FindElement("./Data")
	if extension == nil || extension.NamespaceURI() != "urn:extension" || extension.FindElement("./Value").NamespaceURI() != "" {
		t.Fatalf("扩展命名空间作用域发生变化: %s", data)
	}
}

func TestMarshalDocumentDeclaresOFDInNestedScopes(t *testing.T) {
	for _, input := range []string{
		`<ext:Root xmlns:ext="urn:extension" xmlns="http://www.ofdspec.org/2016"><Page ID="1"/></ext:Root>`,
		`<ext:Root xmlns:ext="urn:extension"><Wrapper xmlns="http://www.ofdspec.org/2016"><Page/></Wrapper><Page xmlns="http://www.ofdspec.org/2016"/></ext:Root>`,
		`<ext:Root xmlns:ext="urn:extension" xmlns:q="http://www.ofdspec.org/2016"><q:Page><q:Content/></q:Page></ext:Root>`,
	} {
		t.Run(input, func(t *testing.T) {
			doc, err := Parse([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			data, err := MarshalDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			assertExpandedXMLNames(t, []byte(input), data)
			if !bytes.Contains(data, []byte(`<ofd:Page`)) {
				t.Fatalf("OFD 元素未归一化: %s", data)
			}
		})
	}
}

func TestMarshalDocumentPreservesForeignOFDBindings(t *testing.T) {
	for _, input := range []string{
		`<Root xmlns:ofd="urn:foreign" xmlns:q="http://www.ofdspec.org/2016"><q:Child/><ofd:Foreign/></Root>`,
		`<q:Root xmlns:q="http://www.ofdspec.org/2016" xmlns:ofd="urn:foreign" ofd:flag="root"><q:Child ofd:flag="child"/><ofd:Foreign/></q:Root>`,
		`<Root xmlns="http://www.ofdspec.org/2016" xmlns:ofd="urn:foreign" ofd:flag="keep"><Child/><ofd:Foreign/></Root>`,
		`<ofd:Root xmlns:ofd="http://www.ofdspec.org/2016"><ext:Wrapper xmlns:ext="urn:extension" xmlns:ofd="urn:foreign" xmlns:q="http://www.ofdspec.org/2016"><q:Child ofd:flag="keep"/><ofd:Foreign/></ext:Wrapper><ofd:Later/></ofd:Root>`,
		`<q:Root xmlns:q="http://www.ofdspec.org/2016" xmlns:ofd="urn:foreign"><q:Child xmlns:ofd="http://www.ofdspec.org/2016"><q:Leaf/></q:Child><q:Other ofd:flag="keep"/></q:Root>`,
	} {
		t.Run(input, func(t *testing.T) {
			doc, err := Parse([]byte(input))
			if err != nil {
				t.Fatal(err)
			}
			before, err := Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			for _, marshal := range []func(*Document) ([]byte, error){MarshalDocument, Marshal} {
				data, err := marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				assertExpandedXMLNames(t, []byte(input), data)
			}
			after, err := Marshal(doc)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("序列化修改了原始树: err=%v", err)
			}
		})
	}
}

func TestWriteElementDeclaresNormalizedPrefixUnderExtensionRoot(t *testing.T) {
	doc, err := Parse([]byte(`<q:Page xmlns:q="http://www.ofdspec.org/2016"><q:Content/></q:Page>`))
	if err != nil {
		t.Fatal(err)
	}
	w := New()
	defer Put(w)
	w.StartQualified("ext:Root")
	w.Attr("xmlns:ext", "urn:extension")
	if err := WriteElement(w, doc.Root()); err != nil {
		t.Fatal(err)
	}
	w.End()
	want := []byte(`<ext:Root xmlns:ext="urn:extension"><q:Page xmlns:q="http://www.ofdspec.org/2016"><q:Content/></q:Page></ext:Root>`)
	assertExpandedXMLNames(t, want, w.Bytes())
}

func TestMarshalDocumentPreservesForeignPrefixInQNameValue(t *testing.T) {
	doc, err := Parse([]byte(`<q:Root xmlns:q="http://www.ofdspec.org/2016" xmlns:ofd="urn:foreign" Type="ofd:Extension"/>`))
	if err != nil {
		t.Fatal(err)
	}
	data, err := MarshalDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Root().SelectAttrValue("xmlns:ofd", "") != "urn:foreign" || parsed.Root().SelectAttrValue("Type", "") != "ofd:Extension" {
		t.Fatalf("QName 值的前缀含义改变: %s", data)
	}
}

// expandedName 是用于独立校验输出命名空间的展开名。
type expandedName struct {
	URI, Local, Value string
}

func assertExpandedXMLNames(t *testing.T, want, got []byte) {
	t.Helper()
	names := func(data []byte) []expandedName {
		// etree 会合并同名属性；独立检查原始输出，避免重复声明被掩盖。
		decoder := xml.NewDecoder(bytes.NewReader(data))
		for {
			token, err := decoder.RawToken()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("无效的 XML: %v\n%s", err, data)
			}
			if element, ok := token.(xml.StartElement); ok {
				seen := map[xml.Name]bool{}
				for _, attr := range element.Attr {
					if seen[attr.Name] {
						t.Fatalf("属性或命名空间声明重复: %+v\n%s", attr.Name, data)
					}
					seen[attr.Name] = true
				}
			}
		}
		return resolveXMLNames(t, data)
	}
	if !reflect.DeepEqual(names(want), names(got)) {
		t.Fatalf("元素或属性的命名空间发生变化:\nwant %s\ngot %s", want, got)
	}
}

// resolveXMLNames 用 encoding/xml 的原始记号独立解析命名空间作用域，
// 返回元素和属性的展开名；未声明的前缀视为错误。
func resolveXMLNames(t *testing.T, data []byte) []expandedName {
	t.Helper()
	type binding struct{ prefix, uri string }
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var result []expandedName
	var scopes [][]binding
	lookup := func(prefix string) (string, bool) {
		for i := range slices.Backward(scopes) {
			for j := range slices.Backward(scopes[i]) {
				if scopes[i][j].prefix == prefix {
					return scopes[i][j].uri, true
				}
			}
		}
		return "", false
	}
	for {
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("无效的 XML: %v\n%s", err, data)
		}
		switch token := token.(type) {
		case xml.StartElement:
			scopes = append(scopes, nil)
			for _, attr := range token.Attr {
				switch {
				case attr.Name.Space == "xmlns":
					scopes[len(scopes)-1] = append(scopes[len(scopes)-1], binding{attr.Name.Local, attr.Value})
				case attr.Name.Space == "" && attr.Name.Local == "xmlns":
					scopes[len(scopes)-1] = append(scopes[len(scopes)-1], binding{"", attr.Value})
				}
			}
			uri := ""
			if token.Name.Space != "" {
				var ok bool
				uri, ok = lookup(token.Name.Space)
				if !ok {
					t.Fatalf("元素 %s 的前缀未声明: %s", token.Name, data)
				}
			} else if resolved, ok := lookup(""); ok {
				uri = resolved
			}
			result = append(result, expandedName{URI: uri, Local: token.Name.Local})
			for _, attr := range token.Attr {
				if attr.Name.Space == "xmlns" || attr.Name.Space == "" && attr.Name.Local == "xmlns" {
					continue
				}
				uri := ""
				if attr.Name.Space != "" {
					var ok bool
					uri, ok = lookup(attr.Name.Space)
					if !ok {
						t.Fatalf("属性 %s 的前缀未声明: %s", attr.Name, data)
					}
				}
				result = append(result, expandedName{URI: uri, Local: attr.Name.Local, Value: attr.Value})
			}
		case xml.EndElement:
			scopes = scopes[:len(scopes)-1]
		}
	}
	return result
}
