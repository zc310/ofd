package main

import (
	"slices"
	"strconv"

	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
)

type navigationTab uint8

const (
	navigationOutlines navigationTab = iota
	navigationBookmarks
)

type navigationRow struct {
	selectButton widget.Clickable
	toggleButton widget.Clickable
}

type navigationState struct {
	open    bool
	tab     navigationTab
	items   [2][]navigationItem
	visible []int
	lists   [2]widget.List
	tabs    [2]widget.Clickable
	close   widget.Clickable
	rows    map[int]*navigationRow
}

func (s *navigationState) reset(model *documentNavigation) {
	s.items = [2][]navigationItem{}
	if model != nil {
		// 展开状态由界面独占，不能修改 worker 发布的只读切片。
		s.items = [2][]navigationItem{slices.Clone(model.outlines), slices.Clone(model.bookmarks)}
		if len(s.items[s.tab]) == 0 && len(s.items[1-s.tab]) > 0 {
			s.tab = 1 - s.tab
		}
	}
	s.lists = [2]widget.List{}
	s.rows = nil
	s.rebuildVisible()
}

func (s *navigationState) rebuildVisible() {
	s.visible = s.visible[:0]
	items := s.items[s.tab]
	for index := 0; index < len(items); {
		s.visible = append(s.visible, index)
		item := &items[index]
		if s.tab == navigationOutlines && !item.expanded && item.end > index+1 {
			index = item.end
		} else {
			index++
		}
	}
	s.rows = nil
}

func (v *viewer) persistNavigation(settings *viewerSettings, persist func()) {
	settings.Navigation, settings.Thumbnails, settings.Signatures = v.navigation.open, v.thumbnails.open, v.signatures.open
	settings.NavigationTab = "outlines"
	if v.navigation.tab == navigationBookmarks {
		settings.NavigationTab = "bookmarks"
	}
	persist()
}

func (v *viewer) handleNavigation(gtx layout.Context, settings *viewerSettings, persist func()) {
	s := &v.navigation
	if v.navigationButton.Clicked(gtx) && !v.busy && v.total > 0 {
		s.open = !s.open
		if s.open {
			v.thumbnails.open, v.thumbnails.buttons = false, nil
			v.signatures.open = false
			v.showRecent = false
		}
		v.persistNavigation(settings, persist)
	}
	if !s.open {
		return
	}
	if s.close.Clicked(gtx) {
		s.open = false
		v.persistNavigation(settings, persist)
		return
	}
	for tab := range s.tabs {
		if s.tabs[tab].Clicked(gtx) && s.tab != navigationTab(tab) {
			s.tab = navigationTab(tab)
			s.rebuildVisible()
			v.persistNavigation(settings, persist)
			return
		}
	}
	if v.busy {
		return
	}
	items := s.items[s.tab]
	for index, row := range s.rows {
		if index >= len(items) {
			continue
		}
		item := &items[index]
		toggle := row.toggleButton.Clicked(gtx)
		selected := row.selectButton.Clicked(gtx)
		hasChildren := s.tab == navigationOutlines && item.end > index+1
		if hasChildren && (toggle || (selected && item.link.target == nil && item.link.uri == "")) {
			item.expanded = !item.expanded
			s.rebuildVisible()
			gtx.Execute(op.InvalidateCmd{})
			return
		}
		if selected && (item.link.target != nil || item.link.uri != "") {
			v.activatePageLink(item.link)
			gtx.Execute(key.FocusCmd{})
			gtx.Execute(op.InvalidateCmd{})
			if v.compactToolbar {
				s.open = false
				v.persistNavigation(settings, persist)
			}
			return
		}
	}
}

func (v *viewer) sidebarOpen() bool {
	return v.thumbnails.open || v.navigation.open || v.signatures.open
}

func (v *viewer) sidebarWidth(gtx layout.Context, compact bool) int {
	width := unit.Dp(170)
	if compact {
		width = 220
	}
	if v.navigation.open || v.signatures.open {
		width = signatureSidebarWidth
	}
	limit := gtx.Constraints.Max.X / 3
	if compact {
		limit = gtx.Constraints.Max.X * 2 / 3
	}
	return min(gtx.Dp(width), limit)
}

func (v *viewer) layoutSidebar(gtx layout.Context, th *material.Theme) layout.Dimensions {
	if v.navigation.open {
		return v.navigation.layout(gtx, v.appThemeOrDefault(), v.page, v.busy)
	}
	if v.signatures.open {
		return v.signatures.layout(gtx, v.appThemeOrDefault(), v.page, v.busy)
	}
	return v.thumbnails.layout(gtx, v.appThemeOrDefault(), v.total, v.page, v.busy)
}

func (s *navigationState) layout(gtx layout.Context, t *theme.Theme, current int, busy bool) layout.Dimensions {
	paint.FillShape(gtx.Ops, t.Colors.SurfaceVariant, clip.Rect{Max: gtx.Constraints.Max}.Op())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, s.tabButton(t, navigationOutlines, "目录")),
				layout.Flexed(1, s.tabButton(t, navigationBookmarks, "书签")),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &s.close, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("关闭书签/目录侧栏").Add(gtx.Ops)
						return layout.UniformInset(unit.Dp(10)).Layout(gtx, t.BodyLarge("×").Layout)
					})
				}))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(s.visible) == 0 {
				label := "文档没有目录"
				if s.tab == navigationBookmarks {
					label = "文档没有书签"
				}
				return layout.Center.Layout(gtx, t.Body(label).Layout)
			}
			if busy {
				gtx = gtx.Disabled()
			}
			list := &s.lists[s.tab]
			list.Axis = layout.Vertical
			rows := make(map[int]*navigationRow)
			dims := material.List(t.Material(), list).Layout(gtx, len(s.visible), func(gtx layout.Context, rowIndex int) layout.Dimensions {
				index := s.visible[rowIndex]
				row := s.rows[index]
				if row == nil {
					row = new(navigationRow)
				}
				rows[index] = row
				return s.layoutRow(gtx, t, index, row, current)
			})
			s.rows = rows
			return dims
		}))
}

func (s *navigationState) tabButton(t *theme.Theme, tab navigationTab, title string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		button := material.Button(t.Material(), &s.tabs[tab], title)
		button.Inset = layout.UniformInset(unit.Dp(10))
		button.CornerRadius = 0
		button.Background = t.Colors.Control
		button.Color = t.Colors.Fg
		if s.tab == tab {
			button.Background = t.Colors.ControlActive
		}
		return button.Layout(gtx)
	}
}

func (s *navigationState) layoutRow(gtx layout.Context, t *theme.Theme, index int, row *navigationRow, current int) layout.Dimensions {
	item := &s.items[s.tab][index]
	selected := item.link.target != nil && item.link.target.Page == current
	recording := op.Record(gtx.Ops)
	indent := min(gtx.Dp(unit.Dp(8+12*item.depth)), gtx.Constraints.Max.X/3)
	dims := layout.Inset{Left: gtx.Metric.PxToDp(indent)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.tab != navigationOutlines || item.end <= index+1 {
					return layout.Spacer{Width: t.Space.XL}.Layout(gtx)
				}
				return material.Clickable(gtx, &row.toggleButton, func(gtx layout.Context) layout.Dimensions {
					label, description := "▸", "展开 "+item.title
					if item.expanded {
						label, description = "▾", "折叠 "+item.title
					}
					semantic.DescriptionOp(description).Add(gtx.Ops)
					return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Right: t.Space.S}.Layout(gtx, t.Body(label).Layout)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if item.link.target == nil && item.link.uri == "" && item.end <= index+1 {
					gtx = gtx.Disabled()
				}
				return material.Clickable(gtx, &row.selectButton, func(gtx layout.Context) layout.Dimensions {
					semantic.DescriptionOp(item.title).Add(gtx.Ops)
					semantic.SelectedOp(selected).Add(gtx.Ops)
					return layout.Inset{Top: t.Space.M, Bottom: t.Space.M, Right: t.Space.S}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if item.link.target == nil {
									return layout.Dimensions{}
								}
								// 页码固定宽度，长标题不能挤掉全局目标页码。
								width := min(gtx.Dp(unit.Dp(40)), gtx.Constraints.Max.X/3)
								gtx.Constraints.Min.X, gtx.Constraints.Max.X = width, width
								label := t.Caption(strconv.Itoa(item.link.target.Page + 1))
								label.MaxLines = 1
								return label.Layout(gtx)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								label := t.Body(item.title)
								label.MaxLines = 1
								if !gtx.Enabled() {
									label.Color = t.Colors.FgDisabled
								}
								return label.Layout(gtx)
							}))
					})
				})
			}))
	})
	call := recording.Stop()
	if selected {
		paint.FillShape(gtx.Ops, t.Colors.PrimaryContainer, clip.Rect{Max: dims.Size}.Op())
	}
	call.Add(gtx.Ops)
	return dims
}
