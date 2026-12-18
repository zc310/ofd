package pdf2ofd

import (
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// xobjectVisible 按 PDF 1.7 §4.10 的默认配置判断可选内容。
// 转换结果是静态页面，不保留可交互的图层状态。
func (p *pdfInterpreter) xobjectVisible(object types.Object) bool {
	if p.ctx == nil || p.ctx.XRefTable == nil {
		return true
	}
	catalog, err := p.ctx.Catalog()
	if err != nil {
		return true
	}
	properties, ok := dereferencedSubDict(p.ctx, catalog, "OCProperties")
	if !ok {
		return true
	}
	config, _ := dereferencedSubDict(p.ctx, properties, "D")
	visible, known := p.optionalContentVisible(object, config, 0)
	if !known {
		p.report("optional_content.unsupported", "可选内容的可见性无法确定，按可见处理")
		return true
	}
	return visible
}

// markedContentVisible 解析 BDC 使用的属性资源，直接属性字典也允许 OCMD。
func (p *pdfInterpreter) markedContentVisible(args []any, resources types.Dict) bool {
	if len(args) < 2 || anyName(args[0]) != "OC" {
		return true
	}
	var object types.Object
	if name, ok := args[1].(pdfName); ok {
		if properties, found := dereferencedSubDict(p.ctx, resources, "Properties"); found {
			object, _ = properties.Find(string(name))
		}
	} else if dict, ok := args[1].(map[string]any); ok {
		object = inlineImageObject(dict)
	}
	if object == nil {
		p.report("optional_content.unsupported", "标记内容的可选内容属性无法解析，按可见处理")
		return true
	}
	return p.xobjectVisible(object)
}

func (p *pdfInterpreter) optionalContentVisible(object types.Object, config types.Dict, depth int) (bool, bool) {
	if depth > 16 {
		return true, false
	}
	resolved, err := dereferencePDFObject(p.ctx, object)
	if err != nil || resolved == nil {
		return true, false
	}
	dict, ok := resolved.(types.Dict)
	if !ok {
		return true, false
	}
	kind, _ := dereferenceName(p.ctx, dict["Type"])
	if kind == "OCG" {
		visible := true
		if name, ok := dereferenceName(p.ctx, config["BaseState"]); ok && name == "OFF" {
			visible = false
		}
		if ref, ok := object.(types.IndirectRef); ok {
			if p.optionalGroupInArray(config["ON"], ref) {
				visible = true
			}
			if p.optionalGroupInArray(config["OFF"], ref) {
				visible = false
			}
		} else {
			return true, false
		}
		return visible, true
	}
	if kind != "OCMD" {
		return true, false
	}
	if _, found := dict.Find("VE"); found {
		return true, false
	}
	groups, found := dict.Find("OCGs")
	if !found {
		return true, true
	}
	resolved, err = dereferencePDFObject(p.ctx, groups)
	if err != nil || resolved == nil {
		return true, true
	}
	entries, ok := resolved.(types.Array)
	if !ok {
		entries = types.Array{groups}
	}
	policy, _ := dereferenceName(p.ctx, dict["P"])
	switch policy {
	case "", "AnyOn", "AllOn", "AnyOff", "AllOff":
	default:
		return true, false
	}
	on, off := 0, 0
	for _, entry := range entries {
		visible, known := p.optionalContentVisible(entry, config, depth+1)
		if !known {
			return true, false
		}
		if visible {
			on++
		} else {
			off++
		}
	}
	if on+off == 0 {
		return true, true
	}
	switch policy {
	case "AllOn":
		return off == 0, true
	case "AnyOff":
		return off > 0, true
	case "AllOff":
		return on == 0, true
	default:
		return on > 0, true
	}
}

func (p *pdfInterpreter) optionalGroupInArray(object types.Object, ref types.IndirectRef) bool {
	value, err := dereferencePDFObject(p.ctx, object)
	if err != nil {
		return false
	}
	array, ok := value.(types.Array)
	if !ok {
		return false
	}
	for _, item := range array {
		if candidate, ok := item.(types.IndirectRef); ok && candidate == ref {
			return true
		}
	}
	return false
}
