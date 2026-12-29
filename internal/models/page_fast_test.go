package models

import (
	"bytes"
	"encoding/xml"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/spec"
)

func TestRepeatedPageGeometryHasIndependentCommandsAndDeltas(t *testing.T) {
	const object = `<PathObject><AbbreviatedData>M 1 2 L 3 4 Q 5 6 7 8 B 9 10 11 12 13 14 C</AbbreviatedData></PathObject>` +
		`<TextObject><TextCode DeltaX="g 3 1.5" DeltaY="g 3 1.5">abcd</TextCode></TextObject>`
	input := []byte(`<Page><Content><Layer>` + strings.Repeat(object, 3) + `</Layer></Content></Page>`)
	page, err := ParsePageContentXML(input)
	if err != nil {
		t.Fatal(err)
	}
	clear(input)
	items := page.Content.Layer[0].Items
	for _, i := range []int{0, 2, 4} {
		path := items[i].Path.AbbreviatedData
		want, err := spec.ParsePathData("M 1 2 L 3 4 Q 5 6 7 8 B 9 10 11 12 13 14 C")
		if err != nil || !reflect.DeepEqual(path, want) {
			t.Fatalf("对象 %d 的路径不一致：%v", i, path)
		}
		path[0].Type = spec.Close
		path[2].Points[1].X = 0
		path[0].Points = append(path[0].Points, spec.StPos{})
		if path[1].Points[0].X != 3 {
			t.Fatal("追加坐标覆盖了后一条命令")
		}
		code := items[i+1].Text.TextCode[0]
		if len(code.DeltaX) != 3 || len(code.DeltaY) != 3 || code.DeltaX[0] != 1.5 {
			t.Fatal("定位数组错误或被先前对象修改")
		}
		code.DeltaX[0] = 9
		if code.DeltaY[0] != 1.5 {
			t.Fatal("横纵定位数组共享存储")
		}
		code.DeltaY[0] = 0
	}
}

func TestPageGeometryCachesAreBoundedAndPreserveErrors(t *testing.T) {
	p := newPageLexer(nil)
	var path spec.PathData
	var delta spec.StArray[float64]
	if err := p.parseDelta(&delta, []byte("g 65 1")); err != nil || len(p.deltas) != 0 {
		t.Fatalf("不应缓存长定位数组：%v", err)
	}
	if err := p.unmarshalPathXMLText(&path, []byte("M 0 0 A 1 2 0 0 1 3 4")); err != nil || len(p.paths) != 0 {
		t.Fatalf("不应缓存弧线指针：%v", err)
	}
	for i := range 40 {
		if err := p.unmarshalPathXMLText(&path, []byte("M 0 "+strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
		if err := p.parseDelta(&delta, []byte(strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.paths) != 16 || len(p.deltas) != 16 {
		t.Fatalf("路径与定位缓存大小异常：%d、%d", len(p.paths), len(p.deltas))
	}
	if p.unmarshalPathXMLText(&path, []byte("M 0")) == nil || p.parseDelta(&delta, []byte("g -1 2")) == nil {
		t.Fatal("缓存已满时未拒绝非法输入")
	}
}

func TestPageElementTextPreservesFragmentsWithoutModifyingInput(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"单段", "M 1 2 L 3 4 C", "M 1 2 L 3 4 C"},
		{"多段", "M 1<!--注释--><![CDATA[ 2 L]]> 3 4 C", "M 1 2 L 3 4 C"},
		{"忽略子元素", "M 1<Unknown>忽略</Unknown> 2", "M 1 2"},
		{"空片段", "<![CDATA[]]>M 1 2<![CDATA[]]>", "M 1 2"},
		{"空文本", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "<AbbreviatedData>" + tc.body + "</AbbreviatedData>"
			input := make([]byte, len(source), len(source)+1)
			copy(input, source)
			before := bytes.Clone(input)
			p := newPageLexer(input)
			p.Next()
			got, err := p.parseElementText()
			if err != nil || string(got) != tc.want {
				t.Fatalf("元素文本 = %q, %v；期望 %q", got, err, tc.want)
			}
			if !bytes.Equal(input, before) {
				t.Fatal("拼接文本修改了输入 XML")
			}
		})
	}
}

func TestPagePathAndResourceRemainValidAfterInputChanges(t *testing.T) {
	for _, body := range []string{
		"M 1 2 L 3 4 C",
		"M 1<!--分段--><![CDATA[ 2 L]]> 3 4 C",
	} {
		source := `<Page><PageRes>Res/Page&amp;One.xml</PageRes><Content><Layer>` +
			`<PathObject><AbbreviatedData>` + body + `</AbbreviatedData></PathObject>` +
			`</Layer></Content></Page>`
		input := make([]byte, len(source), len(source)+1)
		copy(input, source)
		page, err := ParsePageContentXML(input)
		if err != nil {
			t.Fatal(err)
		}
		clear(input)
		if len(page.PageRes) != 1 || string(page.PageRes[0]) != "Res/Page&One.xml" {
			t.Fatalf("输入修改影响了页面资源：%v", page.PageRes)
		}
		path := page.Content.Layer[0].Items[0].Path.AbbreviatedData
		want, err := spec.ParsePathData("M 1 2 L 3 4 C")
		if err != nil || !reflect.DeepEqual(path, want) {
			t.Fatalf("输入修改影响了路径：%v / %v", path, err)
		}
	}
}

func TestParseTextCodePreservesMixedTextAndCDATA(t *testing.T) {
	for _, tc := range []struct {
		name  string
		body  string
		value string
	}{
		{"plain", "中文正文", "中文正文"},
		{"entities", "甲&amp;&#x1F600;乙", "甲&😀乙"},
		{"mixed", "甲&amp;<![CDATA[&lt;]]><!--split-->&#x1F600;", "甲&&lt;😀"},
		{"comments", "a<!--split-->b&amp;c", "ab&c"},
		{"empty", "", ""},
		{"empty CDATA before text", "<![CDATA[]]>甲&amp;", "甲&"},
		{"empty CDATA after text", "甲&amp;<![CDATA[]]>", "甲&"},
		{"CDATA first", "<![CDATA[&amp;]]>甲&amp;", "&amp;甲&"},
		{"split entity stays literal", "&am<!--split-->p;", "&amp;"},
		{"split surrogate pair", `\D83D<!--split--><![CDATA[\DE00]]>`, "😀"},
		{"single after comment", "<!--split-->甲&amp;", "甲&"},
		{"single before ignored child", "甲&amp;<Unknown>ignored</Unknown>", "甲&"},
		{"XML formatting newline", "\r\n\tHeaffixedhisfinesign.\n", "Heaffixedhisfinesign."},
		{"formatting split over CDATA", "\n<![CDATA[Heaffixed]]>hisfinesign.\n", "Heaffixedhisfinesign."},
		{"escaped whitespace preserved", `\000A\0009A\0020\000D`, "\n\tA \r"},
		{"literal spaces preserved", " A B ", " A B "},
		{"internal newline preserved", "A\nB", "A\nB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPageLexer([]byte("<TextCode>" + tc.body + "</TextCode>"))
			p.Next()
			var text spec.TextCode
			if err := p.parseTextCode(&text); err != nil {
				t.Fatal(err)
			}
			if text.Value != tc.value {
				t.Fatalf("TextCode 值 = %q, want %q", text.Value, tc.value)
			}
		})
	}
}

func TestParseTextCodeDoesNotRetainInputBytes(t *testing.T) {
	for _, body := range []string{"plain text", "甲&amp;乙", "<![CDATA[甲&amp;乙]]>", "甲<!--split-->乙"} {
		input := "<TextCode>" + body + "</TextCode>"
		// 预留终止符空间，让底层 lexer 复用输入而不是先复制整个 XML。
		data := make([]byte, len(input), len(input)+1)
		copy(data, input)
		p := newPageLexer(data)
		p.Next()
		var text spec.TextCode
		if err := p.parseTextCode(&text); err != nil {
			t.Fatal(err)
		}
		want := strings.Clone(text.Value)
		clear(data)
		if text.Value != want {
			t.Fatalf("输入修改影响了 TextCode: got %q, want %q", text.Value, want)
		}
	}
}

func TestPageParsingMatchesEncodingXML(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{"numeric and text", `<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016"><ofd:Content><ofd:Layer ID="1">
<ofd:TextObject ID="2" Boundary="1 2 -30 40" CTM="1 0 0 1 2 3" Font="3" Size="4">
<ofd:FillColor Value="1 2 3 4 5" ColorSpace="7" Index="3" Alpha="128"/>
<ofd:TextCode X="0" Y="3" DeltaX="1 g 3 2">甲&amp;<![CDATA[&lt;]]><!--split-->\D83D<![CDATA[\DE00]]></ofd:TextCode>
<ofd:TextCode DeltaY="1 2 3">正文</ofd:TextCode><ofd:TextCode><![CDATA[&amp;]]></ofd:TextCode>
<ofd:CGTransform CodePosition="0" CodeCount="1" GlyphCount="2"><ofd:Glyphs>42 &#x35;7</ofd:Glyphs></ofd:CGTransform>
<ofd:CGTransform CodePosition="1" CodeCount="1" GlyphCount="0"><ofd:Glyphs/></ofd:CGTransform>
<ofd:TextCode X="0" Y="4">
Heaffixedhisfinesign.
</ofd:TextCode>
</ofd:TextObject>
<ofd:PathObject ID="4" Boundary="1 2 30 40" CTM="1 0 0 1 2 3" DashPattern="g 3 2"><ofd:FillColor Value="#F 0 0"/><ofd:StrokeColor Value="0 15 0" Alpha="200"/><ofd:AbbreviatedData>M 0 0 L 10 20 C</ofd:AbbreviatedData></ofd:PathObject>
<ofd:ImageObject ID="5" Boundary="0 0 10 10" ResourceID="9"><ofd:Border LineWidth="0" HorizonalCornerRadius="1.25" VerticalCornerRadius="2.5" DashOffset="1" DashPattern="1.5 2"><ofd:BorderColor Value="#F 0 0" ColorSpace="7" Alpha="240"/></ofd:Border></ofd:ImageObject>
</ofd:Layer></ofd:Content></ofd:Page>`},
		{"page header", `<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016">
<ofd:Template TemplateID="7" ZOrder="Background"/>
<ofd:PageRes>Res/Page&amp;One.xml</ofd:PageRes>
<ofd:Area>
  <ofd:PhysicalBox>0 0 210 297</ofd:PhysicalBox>
  <ofd:ApplicationBox>5 6 200 280</ofd:ApplicationBox>
  <ofd:ContentBox>7 8 190 270</ofd:ContentBox>
  <ofd:BleedBox>-1 -2 212 301</ofd:BleedBox>
</ofd:Area>
</ofd:Page>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(tc.data)
			var want PageContent
			if err := xml.Unmarshal(data, &want); err != nil {
				t.Fatal(err)
			}
			got, err := ParsePageContentXML(data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(*got, want) {
				t.Fatalf("页面解析结果不一致\n got=%#v\nwant=%#v", got, want)
			}
		})
	}
}

var benchTextCodeOutput spec.TextCode //nolint:gochecknoglobals // 保留基准输出，防止编译器消除解析结果。

func BenchmarkParseTextCode(b *testing.B) {
	for _, input := range []struct {
		name  string
		value string
	}{
		{"ASCII14", "benchmark text"},
		{"CJK", "中文正文与标点，这是用于基准测试的文本内容。"},
		{"Plain1KiB", strings.Repeat("a", 1024)},
		{"Entities", "a&amp;b&lt;c&gt;d&#x1F600;"},
		{"Plain16KiB", strings.Repeat("a", 16<<10)},
		{"Mixed", "甲&amp;<![CDATA[&lt;]]><!--split-->&#x1F600;"},
		{"CDATA", "<![CDATA[甲&lt;乙]]>"},
		{"Escapes", `甲\0020乙\D83D\DE00`},
	} {
		b.Run(input.name, func(b *testing.B) {
			data := []byte("<TextCode>" + input.value + "</TextCode>")
			b.ReportAllocs()
			for b.Loop() {
				p := newPageLexer(data)
				p.Next()
				var text spec.TextCode
				if err := p.parseTextCode(&text); err != nil {
					b.Fatal(err)
				}
				benchTextCodeOutput = text
			}
		})
	}
}

var benchPageContentOutput *PageContent

func BenchmarkParsePageContentXML(b *testing.B) {
	for _, input := range []struct{ name, object string }{
		{"Text", `<ofd:TextObject ID="2" Boundary="1 2 30 40" CTM="1 0 0 1 12.5 20.5" Font="3" Size="4"><ofd:TextCode X="0" Y="3">benchmark text 中文</ofd:TextCode></ofd:TextObject>`},
		{"PositionedText", `<ofd:TextObject ID="2" Boundary="1 2 30 40" CTM="1 0 0 1 12.5 20.5" Font="3" Size="4"><ofd:TextCode X="0" Y="3" DeltaX="1.5 0 0 0 1.5 0 0 0">正文甲乙丙丁戊己</ofd:TextCode></ofd:TextObject>`},
		{"MixedText", `<ofd:TextObject ID="2" Boundary="1 2 30 40" Font="3" Size="4"><ofd:TextCode X="0" Y="3">甲&amp;<![CDATA[&lt;]]><!--split-->&#x1F600;</ofd:TextCode></ofd:TextObject>`},
		{"Paths", `<ofd:PathObject ID="2" Boundary="1 2 30 40" CTM="1 0 0 1 12.5 20.5"><ofd:AbbreviatedData>M 0 0 L 10 20 L 30 40 C</ofd:AbbreviatedData></ofd:PathObject>`},
	} {
		b.Run(input.name, func(b *testing.B) {
			data := []byte(`<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016"><ofd:Content><ofd:Layer ID="1">` + strings.Repeat(input.object, 256) + `</ofd:Layer></ofd:Content></ofd:Page>`)
			b.SetBytes(int64(len(data)))
			b.ReportAllocs()
			for b.Loop() {
				var err error
				benchPageContentOutput, err = ParsePageContentXML(data)
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestParsePageContentXMLStripsCDATA 回归：TextCode 的 CDATA 正文必须取 lexer
// 的语义文本，不能把含 "<![CDATA[" / "]]>" 包装的原始词素写进值里，否则渲染
// 会把包装当正文显示。
func TestParsePageContentXMLStripsCDATA(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016">
  <ofd:Content><ofd:Layer ID="1">
    <ofd:TextObject ID="2" Boundary="0 0 10 10" Font="1" Size="3">
      <ofd:TextCode X="0" Y="3"><![CDATA[<b>甲&乙</b>]]></ofd:TextCode>
    </ofd:TextObject>
  </ofd:Layer></ofd:Content>
</ofd:Page>`)

	pc, err := ParsePageContentXML(data)
	if err != nil {
		t.Fatal(err)
	}
	if pc.Content == nil || len(pc.Content.Layer) == 0 || len(pc.Content.Layer[0].Items) == 0 {
		t.Fatal("未解析到页面对象")
	}
	item := pc.Content.Layer[0].Items[0]
	if item.Kind != spec.PageItemText || item.Text == nil || len(item.Text.TextCode) == 0 {
		t.Fatalf("首个对象不是文字对象: %+v", item)
	}
	if got, want := item.Text.TextCode[0].Value, "<b>甲&乙</b>"; got != want {
		t.Fatalf("TextCode 值 = %q, want %q", got, want)
	}
}

// TestParsePageContentXMLKeepsSelfClosedPageBlock 回归：AreaHolder 占位用的
// <PageBlock ID="10"/> 是自闭合元素，词法器必须返回一个非空 PageBlock，
// 否则按 Kind 遍历内容的渲染路径会解引用空指针。
func TestParsePageContentXMLKeepsSelfClosedPageBlock(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016">
  <ofd:Content><ofd:Layer ID="2">
    <ofd:PageBlock ID="10"/>
    <ofd:PageBlock ID="21"><ofd:TextObject ID="22" Boundary="0 0 10 10" Font="1" Size="3"/></ofd:PageBlock>
  </ofd:Layer></ofd:Content>
</ofd:Page>`)

	pc, err := ParsePageContentXML(data)
	if err != nil {
		t.Fatal(err)
	}
	if pc.Content == nil || len(pc.Content.Layer) != 1 {
		t.Fatalf("未解析到图层: %+v", pc.Content)
	}
	items := pc.Content.Layer[0].Items
	if len(items) != 2 {
		t.Fatalf("页面对象数量 = %d, want 2", len(items))
	}
	for i, want := range []spec.StID{10, 21} {
		if items[i].Kind != spec.PageItemBlock {
			t.Fatalf("第 %d 个对象 Kind = %v, want PageItemBlock", i, items[i].Kind)
		}
		if items[i].Block == nil {
			t.Fatalf("第 %d 个 PageBlock 为空指针", i)
		}
		if items[i].Block.ID != want {
			t.Fatalf("第 %d 个 PageBlock ID = %d, want %d", i, items[i].Block.ID, want)
		}
	}
	if len(items[0].Block.Items) != 0 {
		t.Fatalf("自闭合 PageBlock 子对象 = %d, want 0", len(items[0].Block.Items))
	}
	if len(items[1].Block.Items) != 1 || items[1].Block.Items[0].Text == nil {
		t.Fatalf("非空 PageBlock 子对象未解析: %+v", items[1].Block.Items)
	}
}

// TestParsePageContentXMLNonNumericIDsMatchAcrossItemKinds 回归：快速解析器里
// PageBlock 走 UnmarshalText、Text/Path/Image 走 UnmarshalXMLAttr，非数字 ID 曾
// 分别得到 CRC64 哈希和 0。同一字符串 ID 在不同图元类型上必须一致。
func TestParsePageContentXMLNonNumericIDsMatchAcrossItemKinds(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<ofd:Page xmlns:ofd="http://www.ofdspec.org/2016">
  <ofd:Content><ofd:Layer ID="2">
    <ofd:PageBlock ID="item_1"><ofd:TextObject ID="item_1" Boundary="0 0 10 10" Font="1" Size="3"/></ofd:PageBlock>
  </ofd:Layer></ofd:Content>
</ofd:Page>`)

	pc, err := ParsePageContentXML(data)
	if err != nil {
		t.Fatal(err)
	}
	items := pc.Content.Layer[0].Items
	if len(items) != 1 || items[0].Block == nil || len(items[0].Block.Items) != 1 {
		t.Fatalf("未解析到 PageBlock/TextObject: %+v", items)
	}
	blockID := items[0].Block.ID
	textID := items[0].Block.Items[0].Text.ID
	if blockID == 0 {
		t.Fatal("非数字 ID 不应落到 0")
	}
	if blockID != textID {
		t.Fatalf("PageBlock ID = %d 与 TextObject ID = %d 不一致", blockID, textID)
	}
}

// TestStBoxAllowsNegativeWidth 回归：右对齐文字会把 Boundary 写成负宽度并让
// TextCode 的 X 偏移到负值，解析不应因此报错。
func TestStBoxAllowsNegativeWidth(t *testing.T) {
	var box spec.StBox
	if err := box.UnmarshalXMLAttr(xml.Attr{Value: "90 58 -3 5"}); err != nil {
		t.Fatalf("负宽度 Boundary 解析失败: %v", err)
	}
	if box.X != 90 || box.Y != 58 || box.Width != -3 || box.Height != 5 {
		t.Fatalf("解析结果 = %+v", box)
	}
}
