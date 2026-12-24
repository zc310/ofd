package main

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/zc310/ofd/cmd/ofd-viewer/theme"
)

// 内容只布局、记录一次，再按实际高度居中重放，避免固定高度留下空白或重复处理事件。
func (v *viewer) layoutAbout(gtx layout.Context, th *material.Theme, window image.Point) {
	t := v.appThemeOrDefault()
	width := min(gtx.Dp(unit.Dp(380)), window.X-gtx.Dp(t.Space.XXL))
	maxHeight := window.Y - gtx.Dp(t.Space.XXL)
	if width <= 0 || maxHeight <= 0 {
		return
	}
	padding := min(gtx.Dp(t.Space.L), width/4, maxHeight/4)
	contentWidth, availableHeight := width-2*padding, maxHeight-2*padding
	content := gtx
	content.Constraints = layout.Constraints{Min: image.Pt(contentWidth, 0), Max: image.Pt(contentWidth, availableHeight)}

	footer := op.Record(gtx.Ops)
	footerDims := layout.Inset{Top: t.Space.M}.Layout(content, func(gtx layout.Context) layout.Dimensions {
		return layout.E.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			button := material.ButtonLayout(th, &v.menu.closeAbout)
			button.Background = t.Colors.Control
			button.CornerRadius = unit.Dp(6)
			return button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp("关闭关于").Add(gtx.Ops)
				return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(10), Left: unit.Dp(20), Right: unit.Dp(20)}.Layout(gtx,
					t.Body("关闭").Layout)
			})
		})
	})
	footerCall := footer.Stop()

	content.Constraints.Max.Y = max(0, availableHeight-footerDims.Size.Y)
	body := op.Record(gtx.Ops)
	bodyDims := v.layoutAboutContent(content, t)
	bodyCall := body.Stop()
	size := image.Pt(width, bodyDims.Size.Y+footerDims.Size.Y+2*padding)
	defer op.Offset(image.Pt((window.X-size.X)/2, (window.Y-size.Y)/2)).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(size)
	t.Shadow(gtx, size, t.Radius.L, 1)
	defer clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(t.Radius.L)).Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &v.menu.panel)
	paint.Fill(gtx.Ops, t.Colors.OutlineStrong)
	border := gtx.Dp(unit.Dp(1))
	inner := image.Rectangle{Max: size}.Inset(border)
	paint.FillShape(gtx.Ops, t.Colors.Surface,
		clip.UniformRRect(inner, max(0, gtx.Dp(t.Radius.L)-border)).Op(gtx.Ops))

	offset := op.Offset(image.Pt(padding, padding)).Push(gtx.Ops)
	bodyCall.Add(gtx.Ops)
	offset.Pop()
	offset = op.Offset(image.Pt(padding, padding+bodyDims.Size.Y)).Push(gtx.Ops)
	footerCall.Add(gtx.Ops)
	offset.Pop()
	semantic.DescriptionOp("关于 OFD Viewer").Add(gtx.Ops)
}

func (v *viewer) layoutAboutContent(gtx layout.Context, t *theme.Theme) layout.Dimensions {
	if gtx.Constraints.Max.Y <= 0 {
		return layout.Dimensions{}
	}
	if v.menu.aboutIcon == nil {
		icon := loadViewerIcon()
		v.menu.aboutIcon = &icon
	}
	lines := aboutLines()
	v.menu.aboutList.Axis = layout.Vertical
	return material.List(t.Material(), &v.menu.aboutList).Layout(gtx, len(lines)+1, func(gtx layout.Context, index int) layout.Dimensions {
		return layout.Inset{Bottom: t.Space.S}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if index == 0 {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					size := min(gtx.Dp(unit.Dp(80)), gtx.Constraints.Max.X)
					gtx.Constraints = layout.Exact(image.Pt(size, size))
					return (widget.Image{Src: *v.menu.aboutIcon, Fit: widget.Contain}).Layout(gtx)
				})
			}
			index--
			if index == 0 {
				label := t.Title(lines[index])
				label.Alignment = text.Middle
				return label.Layout(gtx)
			}
			if index == len(lines)-1 {
				return material.Clickable(gtx, &v.menu.aboutLink, func(gtx layout.Context) layout.Dimensions {
					semantic.DescriptionOp(viewerProjectURL).Add(gtx.Ops)
					label := t.Body(lines[index])
					label.Color, label.Alignment = t.Colors.Primary, text.Middle
					return label.Layout(gtx)
				})
			}
			label := t.Body(lines[index])
			label.Alignment = text.Middle
			if index != 2 {
				label = t.Caption(lines[index])
				label.Alignment = text.Middle
				label.Color = t.Colors.FgMuted
			}
			return label.Layout(gtx)
		})
	})
}
