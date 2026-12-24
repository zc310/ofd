// Package theme 提供 OFD Viewer 的界面主题 token 和常用样式构造器。
//
// 主题建立在 gioui.org/widget/material 之上：material.Theme 负责字体整形和
// 基础调色板，本包负责语义颜色、字号、间距、圆角、阴影和常用组件样式。
package theme

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Colors 是界面语义色。字段按角色命名，不按具体色值命名。
type Colors struct {
	Bg             color.NRGBA
	Surface        color.NRGBA
	SurfaceVariant color.NRGBA
	SurfaceRaised  color.NRGBA
	PageControls   color.NRGBA

	Fg         color.NRGBA
	FgMuted    color.NRGBA
	FgDisabled color.NRGBA

	Primary          color.NRGBA
	OnPrimary        color.NRGBA
	PrimaryContainer color.NRGBA

	Control       color.NRGBA
	ControlActive color.NRGBA
	ControlFg     color.NRGBA

	Outline       color.NRGBA
	OutlineStrong color.NRGBA
	Border        color.NRGBA

	Overlay       color.NRGBA
	OverlayStrong color.NRGBA
	Shadow        color.NRGBA

	Success   color.NRGBA
	SuccessBg color.NRGBA
	Danger    color.NRGBA
	DangerBg  color.NRGBA
	Warning   color.NRGBA
	WarningBg color.NRGBA
	Info      color.NRGBA
	InfoBg    color.NRGBA

	PageBadgeBg color.NRGBA
	PageBadgeFg color.NRGBA

	Thumbnail         color.NRGBA
	ThumbnailSelected color.NRGBA

	TitlebarBg color.NRGBA
	TitlebarFg color.NRGBA
}

// Type 是界面字号阶梯。
type Type struct {
	Title    unit.Sp
	Subtitle unit.Sp
	Body     unit.Sp
	Label    unit.Sp
	Caption  unit.Sp
}

// Spacing 是 4dp 网格上的间距 token。
type Spacing struct {
	XS  unit.Dp
	S   unit.Dp
	M   unit.Dp
	L   unit.Dp
	XL  unit.Dp
	XXL unit.Dp
}

// Radius 是圆角 token。
type Radius struct {
	S  unit.Dp
	M  unit.Dp
	L  unit.Dp
	XL unit.Dp
}

// Mode 是主题模式。
type Mode string

const (
	// Light 是浅色主题。
	Light Mode = "light"
	// Dark 是深色主题。
	Dark Mode = "dark"
)

// Theme 组合 material.Theme 和项目 token。
type Theme struct {
	Base   *material.Theme
	Mode   Mode
	Colors Colors
	Type   Type
	Space  Spacing
	Radius Radius
}

// New 使用当前阅读器的浅色主题创建 Theme。
func New() *Theme {
	return NewWithMode(Light)
}

// NewDark 创建深色主题。
func NewDark() *Theme {
	return NewWithMode(Dark)
}

// NewWithMode 按模式创建 Theme；未知模式回退为浅色。
func NewWithMode(mode Mode) *Theme {
	if mode == Dark {
		theme := NewWithColors(DarkColors())
		theme.Mode = Dark
		return theme
	}
	theme := NewWithColors(DefaultColors())
	theme.Mode = Light
	return theme
}

// NewWithColors 使用给定语义色创建浅色 Theme。
func NewWithColors(colors Colors) *Theme {
	base := material.NewTheme()
	base.Palette = material.Palette{
		Bg:         colors.Bg,
		Fg:         colors.Fg,
		ContrastBg: colors.Primary,
		ContrastFg: colors.OnPrimary,
	}
	return &Theme{
		Base:   base,
		Mode:   Light,
		Colors: colors,
		Type:   DefaultType(),
		Space:  DefaultSpacing(),
		Radius: DefaultRadius(),
	}
}

// IsDark 报告当前主题是否为深色。
func (t *Theme) IsDark() bool {
	return t != nil && t.Mode == Dark
}

// WithBase 使用现有 material.Theme 创建项目 Theme，保留调用方的 Shaper。
func WithBase(base *material.Theme) *Theme {
	t := New()
	if base != nil {
		t.Base = base
	}
	return t
}

// Material 返回底层 material.Theme，供仍接收 *material.Theme 的布局函数使用。
func (t *Theme) Material() *material.Theme {
	if t == nil {
		return nil
	}
	return t.Base
}

// DefaultColors 返回当前阅读器的浅色语义色。
//
//nolint:dupl // 浅色和深色 token 结构相同，值不同。
func DefaultColors() Colors {
	return Colors{
		Bg:             rgb(0xE1E4E8),
		Surface:        rgb(0xFAFAFA),
		SurfaceVariant: rgb(0xF2F4F7),
		SurfaceRaised:  rgb(0xFCFCFC),
		PageControls:   color.NRGBA{R: 242, G: 243, B: 245, A: 248},

		Fg:         rgb(0x30343A),
		FgMuted:    rgb(0x646C76),
		FgDisabled: rgb(0x9B9EA3),

		Primary:          rgb(0x1E5C9B),
		OnPrimary:        rgb(0xFFFFFF),
		PrimaryContainer: rgb(0xD0E1F4),

		Control:       rgb(0xE5E7EA),
		ControlActive: rgb(0xB9D0E8),
		ControlFg:     rgb(0x30343A),

		Outline:       rgb(0xB9BEC5),
		OutlineStrong: rgb(0xB7C0CC),
		Border:        rgb(0x8290A2),

		Overlay:       color.NRGBA{A: 110},
		OverlayStrong: color.NRGBA{A: 120},
		Shadow:        rgb(0x172033),

		Success:   rgb(0x18693E),
		SuccessBg: rgb(0xDCF2E4),
		Danger:    rgb(0x962A2A),
		DangerBg:  rgb(0xFAE2E2),
		Warning:   rgb(0x8A5A00),
		WarningBg: rgb(0xFAF0DC),
		Info:      rgb(0x4375AD),
		InfoBg:    rgb(0xE8F1FC),

		PageBadgeBg: color.NRGBA{R: 20, G: 24, B: 30, A: 210},
		PageBadgeFg: rgb(0xFFFFFF),

		Thumbnail:         rgb(0xD2D6DC),
		ThumbnailSelected: rgb(0xA5C2E5),

		TitlebarBg: rgb(0xF3F4F6),
		TitlebarFg: rgb(0x2D3138),
	}
}

// DarkColors 返回深色语义色。
//
//nolint:dupl // 浅色和深色 token 结构相同，值不同。
func DarkColors() Colors {
	return Colors{
		Bg:             rgb(0x1E2126),
		Surface:        rgb(0x262A30),
		SurfaceVariant: rgb(0x2E333A),
		SurfaceRaised:  rgb(0x2A2F36),
		PageControls:   color.NRGBA{R: 38, G: 42, B: 48, A: 248},

		Fg:         rgb(0xE6E8EB),
		FgMuted:    rgb(0xA8AFB8),
		FgDisabled: rgb(0x6F7780),

		Primary:          rgb(0x7FAEDC),
		OnPrimary:        rgb(0x0B1B2B),
		PrimaryContainer: rgb(0x2C4A66),

		Control:       rgb(0x343A42),
		ControlActive: rgb(0x3E5F80),
		ControlFg:     rgb(0xE6E8EB),

		Outline:       rgb(0x4A515A),
		OutlineStrong: rgb(0x5A626C),
		Border:        rgb(0x6B7684),

		Overlay:       color.NRGBA{A: 150},
		OverlayStrong: color.NRGBA{A: 170},
		Shadow:        rgb(0x000000),

		Success:   rgb(0x6FD08C),
		SuccessBg: rgb(0x1E3A2A),
		Danger:    rgb(0xF08A8A),
		DangerBg:  rgb(0x3A2020),
		Warning:   rgb(0xE0B060),
		WarningBg: rgb(0x3A3020),
		Info:      rgb(0x8AB4E0),
		InfoBg:    rgb(0x203040),

		PageBadgeBg: color.NRGBA{R: 10, G: 12, B: 15, A: 220},
		PageBadgeFg: rgb(0xFFFFFF),

		Thumbnail:         rgb(0x3A4048),
		ThumbnailSelected: rgb(0x4A6A8A),

		TitlebarBg: rgb(0x24282E),
		TitlebarFg: rgb(0xE6E8EB),
	}
}

// DefaultType 返回当前字号阶梯。
func DefaultType() Type {
	return Type{Title: 20, Subtitle: 16, Body: 14, Label: 14, Caption: 12}
}

// DefaultSpacing 返回当前间距阶梯。
func DefaultSpacing() Spacing {
	return Spacing{XS: 4, S: 8, M: 12, L: 16, XL: 24, XXL: 32}
}

// DefaultRadius 返回当前圆角阶梯。
func DefaultRadius() Radius {
	return Radius{S: 4, M: 6, L: 8, XL: 12}
}

// textSize 按 material.Theme.TextSize 的 16sp 基准缩放字号。
func (t *Theme) textSize(size unit.Sp) unit.Sp {
	if t == nil || t.Base == nil || t.Base.TextSize <= 0 {
		return size
	}
	return t.Base.TextSize * size / 16
}

// Title 返回标题样式。
func (t *Theme) Title(text string) material.LabelStyle {
	label := material.Label(t.Base, t.textSize(t.Type.Title), text)
	label.Font.Weight = font.Medium
	return label
}

// Subtitle 返回副标题样式。
func (t *Theme) Subtitle(text string) material.LabelStyle {
	return material.Label(t.Base, t.textSize(t.Type.Subtitle), text)
}

// BodyLarge 返回较大正文样式，对应 material.Body1。
func (t *Theme) BodyLarge(text string) material.LabelStyle {
	return t.Subtitle(text)
}

// Body 返回正文样式，对应 material.Body2。
func (t *Theme) Body(text string) material.LabelStyle {
	return material.Label(t.Base, t.textSize(t.Type.Body), text)
}

// Label 返回控件标签样式。
func (t *Theme) Label(text string) material.LabelStyle {
	return material.Label(t.Base, t.textSize(t.Type.Label), text)
}

// Caption 返回说明文字样式。
func (t *Theme) Caption(text string) material.LabelStyle {
	return material.Label(t.Base, t.textSize(t.Type.Caption), text)
}

// PrimaryButton 返回主按钮样式。
func (t *Theme) PrimaryButton(button *widget.Clickable, text string) material.ButtonStyle {
	style := material.Button(t.Base, button, text)
	style.Background = t.Colors.Primary
	style.Color = t.Colors.OnPrimary
	style.CornerRadius = t.Radius.M
	style.Inset = layout.UniformInset(unit.Dp(10))
	return style
}

// SecondaryButton 返回次按钮样式。
func (t *Theme) SecondaryButton(button *widget.Clickable, text string) material.ButtonStyle {
	style := material.Button(t.Base, button, text)
	style.Background = t.Colors.Control
	style.Color = t.Colors.ControlFg
	style.CornerRadius = t.Radius.M
	style.Inset = layout.UniformInset(unit.Dp(10))
	return style
}

// SmallButton 返回紧凑按钮样式。
func (t *Theme) SmallButton(button *widget.Clickable, text string) material.ButtonStyle {
	style := material.Button(t.Base, button, text)
	style.Background = t.Colors.Control
	style.Color = t.Colors.ControlFg
	style.CornerRadius = t.Radius.S
	style.Inset = layout.UniformInset(unit.Dp(5))
	return style
}

// ToolbarButton 返回工具栏文字按钮样式。
func (t *Theme) ToolbarButton(button *widget.Clickable, text string, active bool) material.ButtonStyle {
	style := material.Button(t.Base, button, text)
	style.Background = t.Colors.Control
	style.Color = t.Colors.ControlFg
	if active {
		style.Background = t.Colors.ControlActive
	}
	style.CornerRadius = unit.Dp(5)
	return style
}

// Shadow 在给定尺寸外绘制统一阴影；level 保留给后续层级扩展。
func (t *Theme) Shadow(gtx layout.Context, size image.Point, radius unit.Dp, level int) {
	offset := image.Pt(0, gtx.Dp(unit.Dp(5)))
	bounds := image.Rectangle{Max: size}.Add(offset)
	alpha := 3 + level*2
	for spread := 12; spread > 0; spread-- {
		spreadRadius := gtx.Dp(unit.Dp(spread))
		a := uint8(alpha + (12-spread)/2)
		shadow := t.Colors.Shadow
		shadow.A = a
		paint.FillShape(gtx.Ops, shadow,
			clip.UniformRRect(bounds.Inset(-spreadRadius), gtx.Dp(radius+unit.Dp(spread))).Op(gtx.Ops))
	}
}

func rgb(value uint32) color.NRGBA {
	return color.NRGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
}
