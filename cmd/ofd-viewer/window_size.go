package main

import (
	"image"
	"math"
	"runtime"

	"gioui.org/app"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
)

func rememberWindowGeometry() bool {
	return runtime.GOOS != "android" && runtime.GOOS != "ios" && runtime.GOOS != "js"
}

func validWindowSize(width, height unit.Dp) bool {
	// 限制损坏或手工编辑的异常值；实际显示范围仍交给窗口管理器约束。
	return width > 0 && height > 0 && width <= 32768 && height <= 32768
}

func initialWindowOptions(th *material.Theme, settings viewerSettings) []app.Option {
	width, height := defaultWindowSize(th)
	if rememberWindowGeometry() && validWindowSize(settings.WindowWidth, settings.WindowHeight) {
		width, height = settings.WindowWidth, settings.WindowHeight
	}
	// Wayland 的 Configure 在 Maximized 分支不应用 Size，且从旧配置
	// 读取还原尺寸。因此首次配置必须保持 Windowed，不能同时最大化。
	return []app.Option{app.Title(initialWindowTitle), app.Size(width, height)}
}

type windowStartup struct {
	maximize bool
}

// afterFrame 在首个有效普通窗口帧提交后恢复最大化，让后端先建立还原尺寸。
func (s *windowStartup) afterFrame(size image.Point, option func(...app.Option)) {
	if !s.maximize || size.X <= 0 || size.Y <= 0 {
		return
	}
	s.maximize = false
	option(app.Maximized.Option())
}

// recordWindowGeometry 只记录普通窗口尺寸，最小化和全屏不能覆盖上次可恢复的状态。
func recordWindowGeometry(settings *viewerSettings, mode app.WindowMode, size image.Point, metric unit.Metric) bool {
	if !rememberWindowGeometry() || size.X <= 0 || size.Y <= 0 {
		return false
	}
	switch mode {
	case app.Maximized:
		changed := !settings.WindowMaximized
		settings.WindowMaximized = true
		return changed
	case app.Windowed:
		width, height := metric.PxToDp(size.X), metric.PxToDp(size.Y)
		if !validWindowSize(width, height) {
			return false
		}
		changed := settings.WindowWidth != width || settings.WindowHeight != height || settings.WindowMaximized
		settings.WindowWidth, settings.WindowHeight = width, height
		settings.WindowMaximized = false
		return changed
	case app.Minimized, app.Fullscreen:
		return false
	default:
		return false
	}
}

const (
	defaultWindowWidth = unit.Dp(700)
	readingMargin      = unit.Dp(12)
)

// 初始窗口扣除工具栏、状态栏和阅读边距后，按 A4 竖版比例计算。
// 系统可以限制窗口尺寸；用户调整窗口后不再自动改回该尺寸。
func defaultWindowSize(th *material.Theme) (unit.Dp, unit.Dp) {
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(int(defaultWindowWidth), 2000)},
	}
	v := viewer{appTheme: theme.WithBase(th)}
	header := v.layoutHeader(gtx, th).Size.Y
	ops.Reset()
	status := v.layoutStatus(gtx).Size.Y
	pageWidth := float64(defaultWindowWidth - 2*readingMargin)
	pageHeight := math.Ceil(pageWidth * 297 / 210)
	return defaultWindowWidth, unit.Dp(pageHeight) + 2*readingMargin + unit.Dp(header+status)
}

func (v *viewer) layoutStatus(gtx layout.Context) layout.Dimensions {
	status := v.status
	if status == "" {
		if v.compactToolbar {
			return layout.Dimensions{}
		}
		if v.continuous.enabled {
			status = "Ctrl+滚轮：缩放 | 拖动 / 滚轮：连续滚动 | 方向键：翻页 | G：跳转 | Esc：退出"
		} else {
			status = "Ctrl+滚轮：缩放 | 拖动 / 滚轮：平移 | 方向键：翻页 | G：跳转 | Esc：退出"
		}
	}
	space := v.appThemeOrDefault().Space.S
	return layout.Inset{Left: space, Right: space}.Layout(gtx, v.appThemeOrDefault().Caption(status).Layout)
}
