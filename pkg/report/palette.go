package report

import "github.com/zc310/ofd/pkg/creator"

// Palette 按用途覆盖报告组件配色。nil 字段沿用默认值，显式黑色有效。
// Info、Success、Warning、Danger 同时作用于提示框和指标卡。
type Palette struct {
	Info, Success, Warning, Danger *creator.Color
	// Ink 用于普通指标值，Muted 用于指标标签、树枝和节点补充文字。
	Ink, Muted *creator.Color
	// StripeFill 仅在表格启用 Striped 时使用。
	StripeFill *creator.Color
}

func reportPalette(options []Options) Palette {
	var p Palette
	if len(options) == 1 {
		p = options[0].Palette
	}
	return Palette{
		Info: cloneCellColor(p.Info), Success: cloneCellColor(p.Success),
		Warning: cloneCellColor(p.Warning), Danger: cloneCellColor(p.Danger),
		Ink: cloneCellColor(p.Ink), Muted: cloneCellColor(p.Muted),
		StripeFill: cloneCellColor(p.StripeFill),
	}
}

func paletteColor(override *creator.Color, fallback creator.Color) *creator.Color {
	if override != nil {
		return cloneCellColor(override)
	}
	return cloneCellColor(&fallback)
}

func (p Palette) variantColor(variant string) (*creator.Color, bool) {
	switch variant {
	case "info":
		return paletteColor(p.Info, Blue), true
	case "warning":
		return paletteColor(p.Warning, Orange), true
	case "danger":
		return paletteColor(p.Danger, Red), true
	case "success":
		return paletteColor(p.Success, Green), true
	}
	return paletteColor(p.Muted, Muted), false
}
