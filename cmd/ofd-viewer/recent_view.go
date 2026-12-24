package main

import (
	"image"
	"image/color"
	"path/filepath"
	"strconv"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
)

func recentFilesFrame(window image.Point, toolbarBottom, count int, scale float32) image.Rectangle {
	margin := max(1, int(12*scale))
	top := max(margin, toolbarBottom)
	width := min(int(560*scale), window.X-2*margin)
	height := min(int(float32(52+68*max(1, count)+44)*scale), window.Y-top-margin)
	if width <= 0 || height <= 0 {
		return image.Rectangle{}
	}
	return image.Rect(margin, top, margin+width, top+height)
}

// 最近文档叠放在阅读区上方，不改变页面视口；卡片外点击只关闭列表，不传给正文。
func (v *viewer) layoutRecentOverlay(gtx layout.Context, th *material.Theme) {
	t := v.appThemeOrDefault()
	if !v.showRecent {
		return
	}
	frame := recentFilesFrame(gtx.Constraints.Max, v.recentTop, len(v.recentFiles), max(1, gtx.Metric.PxPerDp))
	if frame.Empty() {
		return
	}
	backdrop := gtx
	backdrop.Constraints = layout.Exact(gtx.Constraints.Max)
	// 工具栏保持可操作，再次点击最近文档图标即可收起。
	area := clip.Rect{Min: image.Pt(0, v.recentTop), Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &v.recentOutside)
	v.recentBackdrop.Layout(backdrop, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	area.Pop()
	defer op.Offset(frame.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(frame.Size())
	t.Shadow(gtx, frame.Size(), t.Radius.L, 1)
	defer clip.UniformRRect(image.Rectangle{Max: frame.Size()}, gtx.Dp(t.Radius.L)).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &v.recentPanel)
	paint.Fill(gtx.Ops, t.Colors.OutlineStrong)
	layout.UniformInset(unit.Dp(1)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		defer clip.UniformRRect(image.Rectangle{Max: gtx.Constraints.Max}, gtx.Dp(t.Radius.M)).Push(gtx.Ops).Pop()
		paint.Fill(gtx.Ops, t.Colors.Surface)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return v.layoutRecentHeader(gtx, t)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if len(v.recentFiles) == 0 {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(t.Space.M).Layout(gtx, t.Body("暂无最近文档，打开文件后会显示在这里").Layout)
					})
				}
				if v.busy {
					gtx = gtx.Disabled()
				}
				v.recentList.Axis = layout.Vertical
				return material.List(t.Material(), &v.recentList).Layout(gtx, len(v.recentFiles), func(gtx layout.Context, index int) layout.Dimensions {
					return v.layoutRecentEntry(gtx, t, index)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: t.Space.S, Right: t.Space.S, Bottom: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if v.busy || len(v.recentFiles) == 0 {
						gtx = gtx.Disabled()
					}
					button := material.Button(t.Material(), &v.clearRecent, "清空记录")
					button.Background = color.NRGBA{}
					button.Color = t.Colors.FgMuted
					button.TextSize = unit.Sp(12)
					button.Inset = layout.Inset{Top: t.Space.S, Bottom: t.Space.S, Left: t.Space.S, Right: t.Space.S}
					return layout.E.Layout(gtx, button.Layout)
				})
			}))
	})
}

func (v *viewer) layoutRecentHeader(gtx layout.Context, t *theme.Theme) layout.Dimensions {
	return layout.Inset{Left: t.Space.L, Right: unit.Dp(6), Top: t.Space.XS, Bottom: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				title := t.BodyLarge("最近文档")
				title.Font.Weight = font.SemiBold
				title.MaxLines = 1
				return title.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := t.Caption(strconv.Itoa(len(v.recentFiles)) + " 项")
				label.Color = t.Colors.FgMuted
				return label.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.Clickable(gtx, &v.closeRecent, func(gtx layout.Context) layout.Dimensions {
					semantic.DescriptionOp("关闭最近文档").Add(gtx.Ops)
					return layout.UniformInset(unit.Dp(10)).Layout(gtx, t.BodyLarge("×").Layout)
				})
			}))
	})
}

func (v *viewer) layoutRecentEntry(gtx layout.Context, t *theme.Theme, index int) layout.Dimensions {
	path := v.recentFiles[index]
	button := &v.recentEntries[index]
	current := v.isCurrentRecentFile(path)
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		background := t.Colors.Surface
		if current {
			background = t.Colors.InfoBg
		}
		if button.Hovered() {
			background = t.Colors.PrimaryContainer
		}
		style := material.ButtonLayout(t.Material(), button)
		style.Background, style.CornerRadius = background, unit.Dp(6)
		return style.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp(path).Add(gtx.Ops)
			semantic.SelectedOp(current).Add(gtx.Ops)
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							size := min(gtx.Dp(unit.Dp(30)), gtx.Constraints.Max.X, gtx.Constraints.Max.Y)
							gtx.Constraints = layout.Exact(image.Pt(size, size))
							v.toolbarIcons.init()
							if v.toolbarIcons.document == nil {
								return layout.Dimensions{Size: gtx.Constraints.Min}
							}
							return v.toolbarIcons.document.Layout(gtx, t.Colors.Primary)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								title := t.Body(filepath.Base(path))
								title.Font.Weight, title.MaxLines = font.SemiBold, 1
								return title.Layout(gtx)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(3)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								directory := t.Caption(filepath.Dir(path))
								directory.Color = t.Colors.FgMuted
								directory.MaxLines = 1
								return directory.Layout(gtx)
							}))
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !current {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: t.Space.S}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							label := t.Caption("当前")
							label.Color = t.Colors.Primary
							return label.Layout(gtx)
						})
					}))
			})
		})
	})
}

func (v *viewer) isCurrentRecentFile(path string) bool {
	if v.total <= 0 || v.thumbnails.filename == "" {
		return false
	}
	current, err := filepath.Abs(v.thumbnails.filename)
	return err == nil && filepath.Clean(path) == current
}
