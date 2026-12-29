package models

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	txml "github.com/tdewolff/parse/v2/xml"

	"github.com/zc310/ofd/internal/fastxml"
	"github.com/zc310/ofd/pkg/spec"
)

// 页面内容文件的快速解析路径。页面图层内的对象、字符、路径数据是解析量最大的部分，
// 直接用 tdewolff/parse 的零分配 XML lexer 在原始字节上重建模型，避免 encoding/xml
// 对每个元素、属性做字符串拷贝与反射匹配。低频且复杂的子树（Area、Actions、颜色、
// 边框等）用 fastxml.SpanElement 捕获字节区间后回退到 encoding/xml，语义与改造前一致。
//
// 通用词法工具在 internal/fastxml；这里只保留页面内容的模型重建。
type pageLexer struct {
	*fastxml.Lexer
	// 同页表格常反复使用少量不同尺寸的边框。只缓存短路径，解析结束即释放。
	paths  map[string]shortPath
	deltas map[string]spec.StArray[float64]
}

func newPageLexer(data []byte) *pageLexer {
	return &pageLexer{Lexer: fastxml.NewLexer(data)}
}

// ParsePageContentXML 解析 OFD 页面内容 XML，入口语义与 xml.Unmarshal 一致：
// 第一个元素作为根元素跳过，子元素按名称匹配。
func ParsePageContentXML(data []byte) (*PageContent, error) {
	data, utf16 := fastxml.StripBOM(data)
	if utf16 {
		// UTF-16 编码的页面内容极罕见，回退到标准库。
		var pc PageContent
		if err := xml.Unmarshal(data, &pc); err != nil {
			return nil, err
		}
		return &pc, nil
	}
	pc := &PageContent{}
	r := newPageLexer(data)

	// 跳过 XML 声明等前导 token，直到根元素。
	for {
		tt, _, start := r.Next()
		switch tt {
		case txml.ErrorToken:
			if errors.Is(r.Err(), io.EOF) {
				return pc, nil
			}
			return nil, r.Err()
		case txml.StartTagToken:
			void, err := r.SkipAttrs()
			if err != nil {
				return nil, err
			}
			if void {
				return pc, nil
			}
			_ = start
			goto children
		}
	}

children:
	for {
		tt, buf, start := r.Next()
		switch tt {
		case txml.ErrorToken:
			if errors.Is(r.Err(), io.EOF) {
				return pc, nil
			}
			return nil, r.Err()
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			switch name {
			case "Template":
				var t spec.Template
				if err := r.parseTemplate(start, &t); err != nil {
					return nil, err
				}
				pc.Template = append(pc.Template, t)
			case "PageRes":
				loc, err := r.parsePageRes()
				if err != nil {
					return nil, err
				}
				pc.PageRes = append(pc.PageRes, loc)
			case "Area":
				area := new(spec.PageArea)
				if err := r.parsePageArea(area); err != nil {
					return nil, err
				}
				pc.Area = area
			case "Content":
				content := spec.Content{}
				if err := r.parseContent(&content); err != nil {
					return nil, err
				}
				pc.Content = &content
			case "Actions":
				var a spec.Actions
				if err := r.DecodeSpan(start, &a); err != nil {
					return nil, err
				}
				pc.Actions = &a
			default:
				// 未知顶层元素整棵跳过。
				if _, err := r.SpanElement(start); err != nil {
					return nil, err
				}
			}
		}
	}
}

func (p *pageLexer) parseTemplate(start int, template *spec.Template) error {
	void, err := p.ReadAttrs(func(name, value []byte) error {
		attr := xml.Attr{Name: xml.Name{Local: string(name)}, Value: fastxml.Unescape(value)}
		switch string(name) {
		case "TemplateID":
			return template.TemplateID.UnmarshalXMLAttr(attr)
		case "ZOrder":
			template.ZOrder = spec.ZOrder(attr.Value)
		}
		return nil
	})
	if err != nil || void {
		return err
	}
	_, err = p.SpanElement(start)
	return err
}

func (p *pageLexer) parsePageRes() (spec.StLoc, error) {
	data, err := p.parseElementText()
	if err != nil {
		return "", err
	}
	return spec.StLoc(fastxml.Unescape(data)), nil
}

func (p *pageLexer) parsePageArea(area *spec.PageArea) error {
	void, err := p.ReadAttrs(func(_, _ []byte) error { return nil })
	if err != nil || void {
		return err
	}
	for {
		tt, token, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.EndTagToken:
			return nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(token))
			if name != "PhysicalBox" && name != "ApplicationBox" && name != "ContentBox" && name != "BleedBox" {
				if _, err := p.SpanElement(start); err != nil {
					return err
				}
				continue
			}
			data, err := p.parseElementText()
			if err != nil {
				return err
			}
			box := new(spec.StBox)
			if err := box.UnmarshalXMLAttr(xml.Attr{Value: fastxml.Unescape(data)}); err != nil {
				return err
			}
			switch name {
			case "PhysicalBox":
				area.PhysicalBox = *box
			case "ApplicationBox":
				area.ApplicationBox = box
			case "ContentBox":
				area.ContentBox = box
			case "BleedBox":
				area.BleedBox = box
			}
		case txml.CommentToken, txml.DOCTYPEToken, txml.CDATAToken, txml.StartTagPIToken,
			txml.StartTagCloseToken, txml.StartTagCloseVoidToken, txml.StartTagClosePIToken,
			txml.AttributeToken, txml.TextToken:
			continue
		default:
			continue
		}
	}
}

func (p *pageLexer) parseContent(content *spec.Content) error {
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.EndTagToken:
			return nil
		case txml.StartTagToken:
			if string(fastxml.TargetName(buf)) != "Layer" {
				if _, err := p.SpanElement(start); err != nil {
					return err
				}
				continue
			}
			layer := &spec.Layer{}
			if err := p.parseLayer(layer); err != nil {
				return err
			}
			content.Layer = append(content.Layer, layer)
		}
	}
}

// parseLayer 解析 <Layer> 属性与图层内的页面对象。
func (p *pageLexer) parseLayer(layer *spec.Layer) error {
	void, err := p.ReadAttrs(func(name, val []byte) error {
		switch string(name) {
		case "ID":
			_ = layer.ID.UnmarshalText(val)
		case "Type":
			layer.Type = string(val)
		case "DrawParam":
			var id spec.StID
			_ = id.UnmarshalText(val)
			layer.DrawParam = spec.StRefID(id)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if void {
		return nil
	}
	items, err := p.parsePageItems("Layer", 0)
	if err != nil {
		return err
	}
	layer.CTPageBlock.Items = items
	return nil
}

// parsePageItems 解析页面对象序列，直到遇到 endName 的结束标记。
func (p *pageLexer) parsePageItems(endName string, depth int) ([]spec.PageItem, error) {
	var items []spec.PageItem
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.EndTagToken:
			if string(fastxml.EndTagName(buf)) == endName {
				return items, nil
			}
			return nil, fmt.Errorf("解析页面对象失败: 多余的结束标记 %s", buf)
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			var item spec.PageItem
			switch name {
			case "TextObject":
				o, err := p.parseTextObject()
				if err != nil {
					return nil, err
				}
				item.Kind = spec.PageItemText
				item.Text = o
			case "PathObject":
				o, err := p.parsePathObject()
				if err != nil {
					return nil, err
				}
				item.Kind = spec.PageItemPath
				item.Path = o
			case "ImageObject":
				o, err := p.parseImageObject()
				if err != nil {
					return nil, err
				}
				item.Kind = spec.PageItemImage
				item.Image = o
			case "CompositeObject":
				o, err := p.parseCompositeObject()
				if err != nil {
					return nil, err
				}
				item.Kind = spec.PageItemComposite
				item.Composite = o
			case "PageBlock":
				o, err := p.parsePageBlock(depth + 1)
				if err != nil {
					return nil, err
				}
				item.Kind = spec.PageItemBlock
				item.Block = o
			default:
				if _, err := p.SpanElement(start); err != nil {
					return nil, err
				}
				continue
			}
			items = append(items, item)
		}
	}
}

func (p *pageLexer) parsePageBlock(depth int) (*spec.PageBlock, error) {
	if depth > maxPageBlockDepth {
		return nil, errPageBlockDepth
	}
	o := &spec.PageBlock{}
	void, err := p.ReadAttrs(func(name, val []byte) error {
		if string(name) == "ID" {
			_ = o.ID.UnmarshalText(val)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if void {
		return o, nil
	}
	items, err := p.parsePageItems("PageBlock", depth)
	if err != nil {
		return nil, err
	}
	o.CTPageBlock.Items = items
	return o, nil
}

// applyGraphicAttr 应用图元通用属性，与 CTGraphicUnit 的 xml 标签一致。
func applyGraphicAttr(g *spec.CTGraphicUnit, name, val []byte) error {
	switch string(name) {
	case "Boundary":
		return g.Boundary.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
	case "Name":
		g.Name = string(val)
	case "Visible":
		return g.Visible.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
	case "CTM":
		if g.CTM == nil {
			g.CTM = new(spec.CTM)
		}
		return g.CTM.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
	case "DrawParam":
		return g.DrawParam.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
	case "LineWidth":
		v, err := decodeFloatAttr(string(val), "LineWidth")
		if err != nil {
			return err
		}
		g.LineWidth = v
	case "Cap":
		g.Cap = string(val)
	case "Join":
		g.Join = string(val)
	case "MiterLimit":
		v, err := decodeFloatAttr(string(val), "MiterLimit")
		if err != nil {
			return err
		}
		g.MiterLimit = v
	case "DashOffset":
		v, err := decodeFloatAttr(string(val), "DashOffset")
		if err != nil {
			return err
		}
		g.DashOffset = v
	case "DashPattern":
		if g.DashPattern == nil {
			g.DashPattern = new(spec.StArray[float64])
		}
		return g.DashPattern.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
	case "Alpha":
		v, err := decodeAlphaAttr(string(val))
		if err != nil {
			return err
		}
		g.Alpha = v
	}
	return nil
}

// parseGraphicAttrs 解析图元通用属性与对象自身属性（单次属性扫描），返回是否自闭合。
func (p *pageLexer) parseObjectAttrs(g *spec.CTGraphicUnit, extra func(name, val []byte) error) (bool, error) {
	return p.ReadAttrs(func(name, val []byte) error {
		if err := applyGraphicAttr(g, name, val); err != nil {
			return err
		}
		if extra != nil {
			return extra(name, val)
		}
		return nil
	})
}

func (p *pageLexer) parseTextObject() (*spec.TextObject, error) {
	o := &spec.TextObject{}
	void, err := p.parseObjectAttrs(&o.CTGraphicUnit, func(name, val []byte) error {
		switch string(name) {
		case "ID":
			_ = o.ID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "Font":
			_ = o.Font.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "BlendMode":
			o.BlendMode = fastxml.Unescape(val)
		case "Size":
			v, err := decodeFloatAttr(string(val), "Size")
			if err != nil {
				return err
			}
			o.Size = v
		case "Stroke":
			v, err := decodeBoolAttr(string(val), "Stroke")
			if err != nil {
				return err
			}
			o.Stroke = v
		case "Fill":
			return o.Fill.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "HScale":
			v, err := decodeFloatAttr(string(val), "HScale")
			if err != nil {
				return err
			}
			o.HScale = v
		case "ReadDirection":
			v, err := decodeIntAttr(string(val), "ReadDirection")
			if err != nil {
				return err
			}
			o.ReadDirection = v
		case "CharDirection":
			v, err := decodeIntAttr(string(val), "CharDirection")
			if err != nil {
				return err
			}
			o.CharDirection = v
		case "Weight":
			v, err := decodeIntAttr(string(val), "Weight")
			if err != nil {
				return err
			}
			o.Weight = v
		case "Italic":
			v, err := decodeBoolAttr(string(val), "Italic")
			if err != nil {
				return err
			}
			o.Italic = v
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if void {
		o.NormalizeDrawParams()
		return o, nil
	}

	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.EndTagToken:
			o.NormalizeDrawParams()
			return o, nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			switch name {
			case "FillColor":
				var c spec.CTColor
				if err := p.parseCTColor(&c); err != nil {
					return nil, err
				}
				o.FillColor = &c
			case "StrokeColor":
				var c spec.CTColor
				if err := p.parseCTColor(&c); err != nil {
					return nil, err
				}
				o.StrokeColor = &c
			case "TextCode":
				var tc spec.TextCode
				if err := p.parseTextCode(&tc); err != nil {
					return nil, err
				}
				o.TextCode = append(o.TextCode, tc)
			case "CGTransform":
				var g spec.CTCGTransform
				if err := p.parseCGTransform(&g); err != nil {
					return nil, err
				}
				o.CGTransform = append(o.CGTransform, g)
			case "Actions":
				var a spec.Actions
				if err := p.DecodeSpan(start, &a); err != nil {
					return nil, err
				}
				o.Actions = &a
			case "Clips":
				var c spec.Clips
				if err := p.DecodeSpan(start, &c); err != nil {
					return nil, err
				}
				o.Clips = &c
			case "DrawParam", "LineWidth", "Cap", "Join", "MiterLimit", "DashOffset", "DashPattern":
				if err := p.parseGraphicChildElement(&o.CTGraphicUnit, name); err != nil {
					return nil, err
				}
			default:
				if _, err := p.SpanElement(start); err != nil {
					return nil, err
				}
			}
		}
	}
}

// parseCTColor 直接解析常见颜色属性；渐变和图案等复杂颜色子树仍由模型解码。
func (p *pageLexer) parseCTColor(color *spec.CTColor) error {
	void, err := p.ReadAttrs(func(name, value []byte) error {
		attr := xml.Attr{
			Name:  xml.Name{Local: string(name)},
			Value: fastxml.Unescape(value),
		}
		switch string(name) {
		case "Value":
			parsed := new(spec.ColorValue)
			if err := parsed.UnmarshalXMLAttr(attr); err != nil {
				return err
			}
			color.Value = parsed
		case "Index":
			value, err := decodeIntAttr(attr.Value, "Index")
			if err != nil {
				return err
			}
			color.Index = value
		case "ColorSpace":
			return color.ColorSpace.UnmarshalXMLAttr(attr)
		case "Alpha":
			value, err := decodeAlphaAttr(attr.Value)
			if err != nil {
				return err
			}
			color.Alpha = value
		}
		return nil
	})
	if err != nil || void {
		return err
	}
	for {
		tt, token, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.EndTagToken:
			return nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(token))
			switch name {
			case "Pattern":
				value := new(spec.CtPattern)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.Pattern = value
			case "AxialShd":
				value := new(spec.CTAxialShd)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.AxialShd = value
			case "RadialShd":
				value := new(spec.CTRadialShd)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.RadialShd = value
			case "GouraudShd":
				value := new(spec.CTGouraudShd)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.GouraudShd = value
			case "LaGourandShd":
				value := new(spec.CTLaGouraudShd)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.LaGourandShd = value
			case "LaGouraudShd":
				value := new(spec.CTLaGouraudShd)
				if err := p.DecodeSpan(start, value); err != nil {
					return err
				}
				color.LaGouraudShd = value
			default:
				if _, err := p.SpanElement(start); err != nil {
					return err
				}
			}
		case txml.CommentToken, txml.DOCTYPEToken, txml.CDATAToken, txml.StartTagPIToken,
			txml.StartTagCloseToken, txml.StartTagCloseVoidToken, txml.StartTagClosePIToken,
			txml.AttributeToken, txml.TextToken:
			continue
		default:
			continue
		}
	}
}

// parseGraphicChildElement 解析以子元素形式编码的图元通用属性。
func (p *pageLexer) parseGraphicChildElement(g *spec.CTGraphicUnit, name string) error {
	var raw []byte
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.TextToken:
			raw = append(raw, buf...)
		case txml.CDATAToken:
			raw = append(raw, p.CData()...)
		case txml.StartTagToken:
			if _, err := p.SpanElement(start); err != nil {
				return err
			}
		case txml.EndTagToken:
			text := fastxml.AppendUnescape(nil, raw)
			switch name {
			case "DrawParam":
				var id spec.StID
				_ = id.UnmarshalText(text)
				g.DrawParamElement = &id
			case "LineWidth":
				v, err := decodeFloatAttr(string(text), "LineWidth")
				if err != nil {
					return err
				}
				g.LineWidthElement = &v
			case "Cap":
				s := string(text)
				g.CapElement = &s
			case "Join":
				s := string(text)
				g.JoinElement = &s
			case "MiterLimit":
				v, err := decodeFloatAttr(string(text), "MiterLimit")
				if err != nil {
					return err
				}
				g.MiterLimitElement = &v
			case "DashOffset":
				v, err := decodeFloatAttr(string(text), "DashOffset")
				if err != nil {
					return err
				}
				g.DashOffsetElement = &v
			case "DashPattern":
				var a spec.StArray[float64]
				if err := a.UnmarshalXMLAttr(xml.Attr{Value: string(text)}); err != nil {
					return err
				}
				g.DashPatternElement = &a
			}
			return nil
		case txml.ErrorToken:
			return p.Err()
		}
	}
}

// 相同字宽的编号和路径常复用定位数组。限制原文和展开长度，避免保留大型 g 序列。
func (p *pageLexer) parseDelta(dst *spec.StArray[float64], data []byte) error {
	const maxBytes = 512
	if len(data) <= maxBytes {
		if cached, ok := p.deltas[string(data)]; ok {
			*dst = slices.Clone(cached)
			return nil
		}
	}
	value := string(data)
	if err := dst.UnmarshalXMLAttr(xml.Attr{Value: value}); err != nil {
		return err
	}
	if len(data) <= maxBytes && len(p.deltas) < 16 && len(*dst) > 0 && len(*dst) <= 64 {
		if p.deltas == nil {
			p.deltas = make(map[string]spec.StArray[float64])
		}
		p.deltas[value] = *dst
	}
	return nil
}

// parseTextCode 解析 <TextCode> 元素。
func (p *pageLexer) parseTextCode(tc *spec.TextCode) error {
	void, err := p.ReadAttrs(func(name, val []byte) error {
		switch string(name) {
		case "X":
			v, err := decodeFloatAttr(string(val), "X")
			if err != nil {
				return err
			}
			tc.X = v
		case "Y":
			v, err := decodeFloatAttr(string(val), "Y")
			if err != nil {
				return err
			}
			tc.Y = v
		case "DeltaX":
			return p.parseDelta(&tc.DeltaX, val)
		case "DeltaY":
			return p.parseDelta(&tc.DeltaY, val)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if void {
		return nil
	}
	var first, text []byte
	firstLiteral := false
	parts := 0
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.TextToken, txml.CDATAToken:
			literal := tt == txml.CDATAToken
			if literal {
				buf = p.CData()
			}
			// 单段正文直接在收尾时生成字符串；确有第二段时再分配累积缓冲区。
			if parts == 0 {
				first, firstLiteral = buf, literal
			} else {
				if parts == 1 {
					if firstLiteral {
						text = append(text, first...)
					} else {
						text = fastxml.AppendUnescape(text, first)
					}
				}
				if literal {
					text = append(text, buf...)
				} else {
					text = fastxml.AppendUnescape(text, buf)
				}
			}
			parts++
		case txml.StartTagToken:
			if _, err := p.SpanElement(start); err != nil {
				return err
			}
		case txml.EndTagToken:
			if parts == 1 {
				if firstLiteral {
					tc.Value = spec.DecodeTextCodeValue(string(first))
				} else {
					tc.Value = spec.DecodeTextCodeValue(fastxml.Unescape(first))
				}
			} else {
				tc.Value = spec.DecodeTextCodeValue(string(text))
			}
			return nil
		}
	}
}

func (p *pageLexer) parseCGTransform(g *spec.CTCGTransform) error {
	void, err := p.ReadAttrs(func(name, val []byte) error {
		switch string(name) {
		case "CodePosition":
			v, err := decodeIntAttr(string(val), "CodePosition")
			if err != nil {
				return err
			}
			g.CodePosition = v
		case "CodeCount":
			v, err := decodeIntAttr(string(val), "CodeCount")
			if err != nil {
				return err
			}
			g.CodeCount = v
		case "GlyphCount":
			v, err := decodeIntAttr(string(val), "GlyphCount")
			if err != nil {
				return err
			}
			g.GlyphCount = v
		}
		return nil
	})
	if err != nil {
		return err
	}
	if void {
		return nil
	}
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.EndTagToken:
			return nil
		case txml.StartTagToken:
			if string(fastxml.TargetName(buf)) != "Glyphs" {
				if _, err := p.SpanElement(start); err != nil {
					return err
				}
				continue
			}
			data, err := p.parseElementText()
			if err != nil {
				return err
			}
			if err := g.Glyphs.UnmarshalXMLAttr(xml.Attr{Value: fastxml.Unescape(data)}); err != nil {
				return err
			}
		}
	}
}

func (p *pageLexer) parsePathObject() (*spec.PathObject, error) {
	o := &spec.PathObject{}
	void, err := p.parseObjectAttrs(&o.CTGraphicUnit, func(name, val []byte) error {
		switch string(name) {
		case "ID":
			_ = o.ID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "Stroke":
			return o.Stroke.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "Fill":
			v, err := decodeBoolAttr(string(val), "Fill")
			if err != nil {
				return err
			}
			o.Fill = v
		case "Rule":
			o.Rule = string(val)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if void {
		o.NormalizeDrawParams()
		return o, nil
	}

	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.EndTagToken:
			o.NormalizeDrawParams()
			return o, nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			switch name {
			case "StrokeColor":
				var c spec.CTColor
				if err := p.parseCTColor(&c); err != nil {
					return nil, err
				}
				o.StrokeColor = &c
			case "FillColor":
				var c spec.CTColor
				if err := p.parseCTColor(&c); err != nil {
					return nil, err
				}
				o.FillColor = &c
			case "AbbreviatedData":
				data, err := p.parseElementText()
				if err != nil {
					return nil, err
				}
				if err := p.unmarshalPathXMLText(&o.AbbreviatedData, data); err != nil {
					return nil, err
				}
			case "Actions":
				var a spec.Actions
				if err := p.DecodeSpan(start, &a); err != nil {
					return nil, err
				}
				o.Actions = &a
			case "Clips":
				var c spec.Clips
				if err := p.DecodeSpan(start, &c); err != nil {
					return nil, err
				}
				o.Clips = &c
			case "DrawParam", "LineWidth", "Cap", "Join", "MiterLimit", "DashOffset", "DashPattern":
				if err := p.parseGraphicChildElement(&o.CTGraphicUnit, name); err != nil {
					return nil, err
				}
			default:
				if _, err := p.SpanElement(start); err != nil {
					return nil, err
				}
			}
		}
	}
}

func (p *pageLexer) parseImageObject() (*spec.ImageObject, error) {
	o := &spec.ImageObject{}
	void, err := p.parseObjectAttrs(&o.CTGraphicUnit, func(name, val []byte) error {
		switch string(name) {
		case "ID":
			_ = o.ID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "ResourceID":
			_ = o.ResourceID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "Substitution":
			_ = o.Substitution.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "ImageMask":
			_ = o.ImageMask.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "BlendMode":
			o.BlendMode = fastxml.Unescape(val)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if void {
		o.NormalizeDrawParams()
		return o, nil
	}

	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.EndTagToken:
			o.NormalizeDrawParams()
			return o, nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			switch name {
			case "Border":
				var b spec.Border
				if err := p.parseImageBorder(&b); err != nil {
					return nil, err
				}
				o.Border = &b
			case "Actions":
				var a spec.Actions
				if err := p.DecodeSpan(start, &a); err != nil {
					return nil, err
				}
				o.Actions = &a
			case "Clips":
				var c spec.Clips
				if err := p.DecodeSpan(start, &c); err != nil {
					return nil, err
				}
				o.Clips = &c
			case "DrawParam", "LineWidth", "Cap", "Join", "MiterLimit", "DashOffset", "DashPattern":
				if err := p.parseGraphicChildElement(&o.CTGraphicUnit, name); err != nil {
					return nil, err
				}
			default:
				if _, err := p.SpanElement(start); err != nil {
					return nil, err
				}
			}
		}
	}
}

func (p *pageLexer) parseImageBorder(border *spec.Border) error {
	void, err := p.ReadAttrs(func(name, value []byte) error {
		text := fastxml.Unescape(value)
		switch string(name) {
		case "LineWidth":
			parsed, err := decodeFloatAttr(text, "LineWidth")
			if err != nil {
				return err
			}
			border.LineWidth = &parsed
		case "HorizonalCornerRadius":
			parsed, err := decodeFloatAttr(text, "HorizonalCornerRadius")
			if err != nil {
				return err
			}
			border.HorizonalCornerRadius = parsed
		case "VerticalCornerRadius":
			parsed, err := decodeFloatAttr(text, "VerticalCornerRadius")
			if err != nil {
				return err
			}
			border.VerticalCornerRadius = parsed
		case "DashOffset":
			parsed, err := decodeFloatAttr(text, "DashOffset")
			if err != nil {
				return err
			}
			border.DashOffset = parsed
		case "DashPattern":
			var parsed spec.StArray[float64]
			if err := parsed.UnmarshalXMLAttr(xml.Attr{Value: text}); err != nil {
				return err
			}
			border.DashPattern = parsed
		}
		return nil
	})
	if err != nil || void {
		return err
	}
	for {
		tt, token, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return p.Err()
		case txml.EndTagToken:
			return nil
		case txml.StartTagToken:
			if string(fastxml.TargetName(token)) == "BorderColor" {
				color := new(spec.CTColor)
				if err := p.parseCTColor(color); err != nil {
					return err
				}
				border.BorderColor = color
				continue
			}
			if _, err := p.SpanElement(start); err != nil {
				return err
			}
		case txml.CommentToken, txml.DOCTYPEToken, txml.CDATAToken, txml.StartTagPIToken,
			txml.StartTagCloseToken, txml.StartTagCloseVoidToken, txml.StartTagClosePIToken,
			txml.AttributeToken, txml.TextToken:
			continue
		default:
			continue
		}
	}
}

func (p *pageLexer) parseCompositeObject() (*spec.CompositeObject, error) {
	o := &spec.CompositeObject{}
	void, err := p.parseObjectAttrs(&o.CTGraphicUnit, func(name, val []byte) error {
		switch string(name) {
		case "ID":
			_ = o.ID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		case "ResourceID":
			_ = o.ResourceID.UnmarshalXMLAttr(xml.Attr{Value: string(val)})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if void {
		o.NormalizeDrawParams()
		return o, nil
	}

	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.EndTagToken:
			o.NormalizeDrawParams()
			return o, nil
		case txml.StartTagToken:
			name := string(fastxml.TargetName(buf))
			switch name {
			case "Actions":
				var a spec.Actions
				if err := p.DecodeSpan(start, &a); err != nil {
					return nil, err
				}
				o.Actions = &a
			case "Clips":
				var c spec.Clips
				if err := p.DecodeSpan(start, &c); err != nil {
					return nil, err
				}
				o.Clips = &c
			case "DrawParam", "LineWidth", "Cap", "Join", "MiterLimit", "DashOffset", "DashPattern":
				if err := p.parseGraphicChildElement(&o.CTGraphicUnit, name); err != nil {
					return nil, err
				}
			default:
				if _, err := p.SpanElement(start); err != nil {
					return nil, err
				}
			}
		}
	}
}

// parseElementText 读取元素文本并消费到结束标记。单段文本可能引用输入，
// 调用方须立即解析，不能修改或直接保存返回的字节。
func (p *pageLexer) parseElementText() ([]byte, error) {
	void, err := p.ReadAttrs(func(_, _ []byte) error { return nil })
	if err != nil || void {
		return nil, err
	}
	var first, text []byte
	parts := 0
	for {
		tt, buf, start := p.Next()
		switch tt {
		case txml.ErrorToken:
			return nil, p.Err()
		case txml.TextToken, txml.CDATAToken:
			if tt == txml.CDATAToken {
				buf = p.CData()
			}
			if parts == 0 {
				first = buf
			} else {
				if parts == 1 {
					text = make([]byte, 0, len(first)+len(buf))
					text = append(text, first...)
				}
				text = append(text, buf...)
			}
			parts++
		case txml.StartTagToken:
			if _, err := p.SpanElement(start); err != nil {
				return nil, err
			}
		case txml.EndTagToken:
			if parts == 1 {
				return first, nil
			}
			return text, nil
		}
	}
}

// unmarshalPathXMLText 在内部快速入口反转义 XML，公开路径模型只接收路径文本。
func (p *pageLexer) unmarshalPathXMLText(dst *spec.PathData, data []byte) error {
	const maxBytes, maxEntries = 128, 16
	if len(data) <= maxBytes {
		if cached, ok := p.paths[string(data)]; ok {
			*dst = cached.clone()
			return nil
		}
	}
	text := fastxml.Unescape(data)
	text = strings.TrimSpace(text)
	if text == "" {
		*dst = spec.PathData{}
		return nil
	}
	commands, err := spec.ParsePathData(text)
	if err != nil {
		return fmt.Errorf("路径数据解析失败: %w", err)
	}
	*dst = commands
	if len(data) <= maxBytes && len(p.paths) < maxEntries && len(commands) > 0 && len(commands) <= 8 {
		entry := shortPath{commands: commands}
		for i := range commands {
			if commands[i].Arc != nil {
				return nil
			}
			entry.points += len(commands[i].Points)
		}
		if p.paths == nil {
			p.paths = make(map[string]shortPath)
		}
		p.paths[string(data)] = entry
	}
	return nil
}

type shortPath struct {
	commands spec.PathData
	points   int
}

// 缓存不收录带 Arc 指针的命令。每个对象独立持有命令和坐标，各命令的
// 坐标切片限制在自身范围内，追加坐标不会改写后续命令。
func (s shortPath) clone() spec.PathData {
	dst := make(spec.PathData, len(s.commands))
	points := make([]spec.StPos, s.points)
	for i, cmd := range s.commands {
		dst[i].Type = cmd.Type
		if n := len(cmd.Points); n > 0 {
			copy(points, cmd.Points)
			dst[i].Points = points[:n:n]
			points = points[n:]
		}
	}
	return dst
}
