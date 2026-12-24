package main

import (
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"math"
	"path/filepath"
	"runtime"

	"gioui.org/f32"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

// widget.Icon 内部缓存光栅化结果，因此每个窗口各自持有，不在窗口间并发共享。
type toolbarIcons struct {
	initialized                  bool
	open, recent, previous, next *widget.Icon
	zoomOut, zoomIn              *widget.Icon
	menu                         *widget.Icon
	thumbnail, fitPage, fitWidth *widget.Icon
	navigation, signature        *widget.Icon
	continuous, pageControls     *widget.Icon
	about, exit                  *widget.Icon
	background                   *widget.Icon
	document                     *widget.Icon
}

func (i *toolbarIcons) init() {
	if i.initialized {
		return
	}
	i.initialized = true
	load := func(name string, data []byte) *widget.Icon {
		icon, err := widget.NewIcon(data)
		if err != nil {
			slog.Warn("工具栏图标不可用，使用文字", "icon", name, "error", err)
		}
		return icon
	}
	i.open = load("打开", icons.FileFolderOpen)
	i.recent = load("最近文件", icons.ActionHistory)
	i.previous = load("上一页", icons.NavigationChevronLeft)
	i.next = load("下一页", icons.NavigationChevronRight)
	i.zoomOut = load("缩小", icons.ActionZoomOut)
	i.zoomIn = load("放大", icons.ActionZoomIn)
	i.menu = load("菜单", icons.NavigationMoreVert)
	i.thumbnail = load("缩略图", icons.ActionViewModule)
	i.navigation = load("书签/目录", icons.ActionBookmarkBorder)
	i.signature = load("签章", icons.ActionVerifiedUser)
	i.fitPage = load("适合页面", icons.ImageCropFree)
	i.fitWidth = load("适合宽度", icons.ImageCropLandscape)
	i.continuous = load("连续阅读", icons.ActionViewStream)
	i.pageControls = load("底部页码", icons.ActionChromeReaderMode)
	i.about = load("关于", icons.ActionInfoOutline)
	i.exit = load("退出", icons.ActionExitToApp)
	i.background = load("背景色", icons.ImagePalette)
	i.document = load("文档", icons.ActionDescription)
}

// 菜单固定在工具栏右侧，不随工具栏换行或滚动离开窗口。
func (v *viewer) layoutHeader(gtx layout.Context, th *material.Theme) layout.Dimensions {
	t := v.appThemeOrDefault()
	v.compactToolbar = gtx.Constraints.Max.X < gtx.Dp(unit.Dp(600))
	return layout.Flex{Alignment: layout.Start}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return v.layoutToolbar(gtx, th) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(t.Space.S).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				v.toolbarIcons.init()
				return toolbarSquareButton(v.appThemeOrDefault(), &v.menu.button, v.toolbarIcons.menu, "菜单", false, v.menu.open)(gtx)
			})
		}))
}

// 顶栏使用中性圆角矩形，与 Fyne 版工具栏一致，并保留适合触摸的点击面积。
func toolbarSquareButton(t *theme.Theme, button *widget.Clickable, icon *widget.Icon, label string, disabled, active bool) layout.Widget {
	if icon == nil {
		return toolbarButton(t, button, label, disabled, active)
	}
	return func(gtx layout.Context) layout.Dimensions {
		if disabled {
			gtx = gtx.Disabled()
		}
		size := min(gtx.Dp(unit.Dp(54)), gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return layout.UniformInset(unit.Dp(3)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			style := material.ButtonLayout(t.Material(), button)
			style.CornerRadius = t.Radius.S + unit.Dp(1)
			style.Background = t.Colors.Control
			if active {
				style.Background = t.Colors.ControlActive
			}
			return style.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp(label).Add(gtx.Ops)
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					iconSize := min(gtx.Dp(unit.Dp(22)), gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
					gtx.Constraints = layout.Exact(image.Pt(iconSize, iconSize))
					foreground := t.Colors.ControlFg
					if disabled {
						foreground = t.Colors.FgDisabled
					}
					return icon.Layout(gtx, foreground)
				})
			})
		})
	}
}

func (v *viewer) handleScaleButtons(gtx layout.Context, settings *viewerSettings, persist func()) {
	if v.fitPageButton.Clicked(gtx) && !v.busy && v.scene != nil {
		v.menu.open = false
		v.viewport.fit(fitWhole)
		settings.Fit = "page"
		persist()
	}
	if v.fitWidthButton.Clicked(gtx) && !v.busy && v.scene != nil {
		v.menu.open = false
		v.viewport.fit(fitWidth)
		settings.Fit = "width"
		persist()
	}
	center := f32.Pt(float32(v.viewport.viewport.X)/2, float32(v.viewport.viewport.Y)/2)
	if v.zoomIn.Clicked(gtx) && !v.busy && v.scene != nil {
		v.menu.open = false
		v.zoomViewport(1.2, center, gtx.Metric.PxPerDp)
	}
	if v.zoomOut.Clicked(gtx) && !v.busy && v.scene != nil {
		v.menu.open = false
		v.zoomViewport(1/1.2, center, gtx.Metric.PxPerDp)
	}
}

// 页码控件叠放在阅读区底部，不改变页面视口尺寸。
func (v *viewer) layoutPageControls(gtx layout.Context, th *material.Theme) layout.Dimensions {
	t := v.appThemeOrDefault()
	v.toolbarIcons.init()
	return layout.Inset{Bottom: t.Space.M, Left: t.Space.XS, Right: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, t.Colors.PageControls, clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Min}, gtx.Dp(unit.Dp(14))).Op(gtx.Ops))
				return layout.Dimensions{Size: gtx.Constraints.Min}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(pageNavigationButton(v.appThemeOrDefault(), &v.previous, v.toolbarIcons.previous, "上一页", v.busy || v.total == 0 || v.page <= 0)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if v.busy || v.total == 0 {
							gtx = gtx.Disabled()
						}
						width := min(gtx.Dp(unit.Dp(55)), gtx.Constraints.Max.X)
						gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
						borderColor := t.Colors.Outline
						if gtx.Focused(&v.pageInput) {
							borderColor = t.Colors.Info
						}
						border := widget.Border{Color: borderColor, CornerRadius: unit.Dp(6), Width: unit.Dp(1)}
						return border.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: t.Space.XS, Bottom: t.Space.XS}.Layout(gtx, material.Editor(th, &v.pageInput, "页码").Layout)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, t.BodyLarge(fmt.Sprintf("/ %d", v.total)).Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if v.busy || v.total == 0 {
							gtx = gtx.Disabled()
						}
						button := material.Button(th, &v.jumpButton, "跳转")
						button.Background = t.Colors.Control
						button.Color = t.Colors.ControlFg
						button.CornerRadius = unit.Dp(6)
						return button.Layout(gtx)
					}),
					layout.Rigid(pageNavigationButton(v.appThemeOrDefault(), &v.next, v.toolbarIcons.next, "下一页", v.busy || v.total == 0 || v.page+1 >= v.total)),
				)
			}))
	})
}

// 翻页图标使用透明背景，避免在浮动栏上出现与工具栏不一致的实心圆。
func pageNavigationButton(t *theme.Theme, button *widget.Clickable, icon *widget.Icon, label string, disabled bool) layout.Widget {
	if icon == nil {
		return toolbarButton(t, button, label, disabled, false)
	}
	return func(gtx layout.Context) layout.Dimensions {
		if disabled {
			gtx = gtx.Disabled()
		}
		style := material.IconButton(t.Material(), button, icon, label)
		style.Background = color.NRGBA{}
		style.Color = t.Colors.ControlFg
		if disabled {
			style.Color = t.Colors.FgDisabled
		}
		return style.Layout(gtx)
	}
}

// toolbarFlow 先记录每个控件，再按实际尺寸换行；控件只布局一次，事件区域随操作一起平移。
func toolbarFlow(gtx layout.Context, gap int, items ...layout.Widget) layout.Dimensions {
	width := gtx.Constraints.Max.X
	var x, y, rowHeight int
	clipStack := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	defer clipStack.Pop()
	for _, item := range items {
		child := gtx
		child.Constraints = layout.Constraints{Max: image.Pt(width, gtx.Constraints.Max.Y)}
		macro := op.Record(gtx.Ops)
		dims := item(child)
		call := macro.Stop()
		if x > 0 && x+gap+dims.Size.X > width {
			x, y, rowHeight = 0, y+rowHeight+gap, 0
		}
		if x > 0 {
			x += gap
		}
		offset := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		offset.Pop()
		x += dims.Size.X
		rowHeight = max(rowHeight, dims.Size.Y)
	}
	return layout.Dimensions{Size: gtx.Constraints.Constrain(image.Pt(width, y+rowHeight))}
}

func toolbarButton(t *theme.Theme, button *widget.Clickable, label string, disabled, active bool) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		if disabled {
			gtx = gtx.Disabled()
		}
		return t.ToolbarButton(button, label, active).Layout(gtx)
	}
}

// toolbarIconButton 保留可见文字与语义描述；图标不可用时退回文字按钮。
func toolbarIconButton(t *theme.Theme, button *widget.Clickable, icon *widget.Icon, label string, disabled, active bool) layout.Widget {
	if icon == nil {
		return toolbarButton(t, button, label, disabled, active)
	}
	return func(gtx layout.Context) layout.Dimensions {
		if disabled {
			gtx = gtx.Disabled()
		}
		style := material.ButtonLayout(t.Material(), button)
		style.Background = t.Colors.Control
		if active {
			style.Background = t.Colors.Primary
		}
		return style.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp(label).Add(gtx.Ops)
			return (layout.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						size := min(gtx.Dp(unit.Dp(18)), gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
						if size <= 0 {
							return layout.Dimensions{}
						}
						gtx.Constraints.Min = image.Pt(size, size)
						return icon.Layout(gtx, t.Colors.OnPrimary)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(5)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						labelStyle := t.Body(label)
						labelStyle.Color = t.Colors.OnPrimary
						return labelStyle.Layout(gtx)
					}))
			})
		})
	}
}

func (v *viewer) layoutToolbar(gtx layout.Context, th *material.Theme) layout.Dimensions {
	// 极矮窗口中保留阅读区；工具栏自身可滚动，不丢失换行后的控件。
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, max(gtx.Dp(unit.Dp(80)), gtx.Constraints.Max.Y/2))
	gtx.Constraints.Min.Y = min(gtx.Constraints.Min.Y, gtx.Constraints.Max.Y)
	v.toolbarList.Axis = layout.Vertical
	return material.List(th, &v.toolbarList).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
		return v.layoutToolbarContent(gtx, th)
	})
}

func (v *viewer) layoutToolbarContent(gtx layout.Context, _ *material.Theme) layout.Dimensions {
	return v.layoutToolbarContentForOS(gtx, v.appThemeOrDefault(), runtime.GOOS)
}

func (v *viewer) toolbarDocumentName() string {
	if v.total <= 0 || v.thumbnails.filename == "" {
		return ""
	}
	return filepath.Base(v.thumbnails.filename)
}

func (v *viewer) layoutToolbarContentForOS(gtx layout.Context, t *theme.Theme, goos string) layout.Dimensions {
	return layout.UniformInset(t.Space.S).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		v.toolbarIcons.init()
		disabled := v.busy || v.scene == nil
		thumbnails := "缩略图：关"
		if v.thumbnails.open {
			thumbnails = "缩略图：开"
		}
		zoom := v.zoomLabel(gtx.Metric.PxPerDp)
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(toolbarSquareButton(t, &v.open, v.toolbarIcons.open, "打开 (O)", v.busy, false)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if goos == "android" || goos == "js" {
					return layout.Dimensions{}
				}
				return toolbarSquareButton(t, &v.recentButton, v.toolbarIcons.recent, "最近文件", v.busy, v.showRecent)(gtx)
			}),
			layout.Rigid(toolbarSquareButton(t, &v.thumbnailButton, v.toolbarIcons.thumbnail, thumbnails, disabled, v.thumbnails.open)),
			layout.Rigid(toolbarSquareButton(t, &v.navigationButton, v.toolbarIcons.navigation, "书签/目录", disabled, v.navigation.open)),
			layout.Rigid(toolbarSquareButton(t, &v.signatureButton, v.toolbarIcons.signature, "签章", disabled, v.signatures.open)),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				title := v.toolbarDocumentName()
				if goos != "android" || title == "" {
					return layout.Dimensions{Size: gtx.Constraints.Min}
				}
				label := t.Body(title)
				label.MaxLines = 1
				return layout.Center.Layout(gtx, label.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if v.compactToolbar {
					return layout.Dimensions{}
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(toolbarSquareButton(t, &v.zoomOut, v.toolbarIcons.zoomOut, "缩小", disabled, false)),
					layout.Rigid(zoomIndicator(t, zoom)),
					layout.Rigid(toolbarSquareButton(t, &v.zoomIn, v.toolbarIcons.zoomIn, "放大", disabled, false)))
			}),
		)
	})
}

// 后台加载页面时 scene 会暂时置空，仍显示当前文档的缩放比例。
func (v *viewer) zoomLabel(pixelsPerDp float32) string {
	if v.total <= 0 || v.viewport.scale <= 0 {
		return "—"
	}
	percent := v.viewport.scale / (96.0 / 25.4 * max(pixelsPerDp, 1)) * 100
	return fmt.Sprintf("%.0f%%", math.Round(float64(percent)))
}

// 固定比例文本宽度，避免跨页或缩放时数字位数变化推动相邻按钮。
func zoomIndicator(t *theme.Theme, value string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		width := min(gtx.Dp(unit.Dp(72)), gtx.Constraints.Max.X)
		gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
		label := t.BodyLarge(value)
		label.MaxLines = 1
		return layout.Center.Layout(gtx, label.Layout)
	}
}
