package main

import (
	"image"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
)

const initialWindowTitle = "OFD 阅读器"

// Wayland 不提供服务端装饰时，Gio 默认装饰仅使用 Go 字体，无法显示中文。
// 此时使用应用主题（包含系统字体）的装饰；其他情况保留系统原生标题栏。
type viewerTitlebar struct {
	wayland, custom bool
	title           string
	decorations     widget.Decorations
	icon            *paint.ImageOp
}

func (t *viewerTitlebar) configure(config app.Config) {
	t.custom = t.wayland && !config.Decorated && config.Mode != app.Fullscreen
	t.decorations.Maximized = config.Mode == app.Maximized
}

func (t *viewerTitlebar) handle(gtx layout.Context, option func(...app.Option), perform func(system.Action)) {
	if !t.custom {
		return
	}
	actions := t.decorations.Update(gtx)
	if actions&system.ActionMinimize != 0 {
		option(app.Minimized.Option())
	}
	if actions&system.ActionMaximize != 0 {
		option(app.Maximized.Option())
	}
	if actions&system.ActionUnmaximize != 0 {
		option(app.Windowed.Option())
	}
	if actions&system.ActionClose != 0 {
		perform(system.ActionClose)
	}
}

func (t *viewerTitlebar) layout(gtx layout.Context, appTheme *theme.Theme) layout.Dimensions {
	if !t.custom {
		return layout.Dimensions{}
	}
	actions := system.ActionMinimize | system.ActionMaximize | system.ActionUnmaximize | system.ActionClose | system.ActionMove
	style := material.Decorations(appTheme.Material(), &t.decorations, actions, "\u2003\u2003"+t.title)
	style.Background = appTheme.Colors.TitlebarBg
	style.Foreground = appTheme.Colors.TitlebarFg
	style.Title.Color = style.Foreground
	style.Title.MaxLines = 1
	dims := style.Layout(gtx)
	if t.icon == nil {
		icon := loadViewerIcon()
		t.icon = &icon
	}
	size := gtx.Dp(unit.Dp(22))
	offset := op.Offset(image.Pt(gtx.Dp(unit.Dp(10)), (dims.Size.Y-size)/2)).Push(gtx.Ops)
	iconContext := gtx
	iconContext.Constraints = layout.Exact(image.Pt(size, size))
	(widget.Image{Src: *t.icon, Fit: widget.Contain}).Layout(iconContext)
	offset.Pop()
	return dims
}
