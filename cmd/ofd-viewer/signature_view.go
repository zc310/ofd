package main

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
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

const (
	signatureSidebarWidth = 280
	maxSignatureStamps    = 50
)

// signatureState 是签章侧栏的界面状态；data 由 worker 发布后只读。
type signatureState struct {
	open  bool
	data  *documentSignatures
	list  widget.List
	rows  map[int]*signatureRow
	close widget.Clickable
}

type signatureRow struct {
	selectButton widget.Clickable
	stamps       []widget.Clickable
	seals        []widget.Clickable
}

func (s *signatureState) reset(data *documentSignatures) {
	s.data = data
	s.list = widget.List{}
	s.rows = nil
}

func (v *viewer) handleSignatures(gtx layout.Context, settings *viewerSettings, persist func()) {
	s := &v.signatures
	if v.signatureButton.Clicked(gtx) && !v.busy && v.scene != nil {
		s.open = !s.open
		if s.open {
			v.thumbnails.open, v.thumbnails.buttons = false, nil
			v.navigation.open = false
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
	if v.busy || s.data == nil {
		return
	}
	for index, row := range s.rows {
		if index >= len(s.data.infos) {
			continue
		}
		info := &s.data.infos[index]
		if row.selectButton.Clicked(gtx) {
			for _, stamp := range info.Stamps {
				if _, ok := stamp.page(v.total); ok {
					v.gotoSeal(pageSeal{Info: *info, Stamp: stamp}, v.submit)
					break
				}
			}
			return
		}
		for stampIndex := range info.Stamps {
			stamp := &info.Stamps[stampIndex]
			if stampIndex < len(row.stamps) && row.stamps[stampIndex].Clicked(gtx) {
				v.gotoSeal(pageSeal{Info: *info, Stamp: *stamp}, v.submit)
				return
			}
			if stamp.HasSeal && stampIndex < len(row.seals) && row.seals[stampIndex].Clicked(gtx) {
				v.requestSeal(pageSeal{Info: *info, Stamp: *stamp}, true)
				return
			}
		}
	}
}

func (s *signatureState) layout(gtx layout.Context, t *theme.Theme, current int, busy bool) layout.Dimensions {
	paint.FillShape(gtx.Ops, t.Colors.SurfaceVariant, clip.Rect{Max: gtx.Constraints.Max}.Op())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: t.Space.M, Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, t.BodyLarge("签章").Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &s.close, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("关闭签章侧栏").Add(gtx.Ops)
						return layout.UniformInset(unit.Dp(10)).Layout(gtx, t.BodyLarge("×").Layout)
					})
				}))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if s.data == nil || len(s.data.infos) == 0 {
				return layout.Center.Layout(gtx, t.Body("文档没有签名").Layout)
			}
			if busy {
				gtx = gtx.Disabled()
			}
			s.list.Axis = layout.Vertical
			rows := make(map[int]*signatureRow)
			dims := material.List(t.Material(), &s.list).Layout(gtx, len(s.data.infos), func(gtx layout.Context, index int) layout.Dimensions {
				row := s.rows[index]
				if row == nil {
					row = new(signatureRow)
				}
				rows[index] = row
				return s.layoutItem(gtx, t, index, row, current)
			})
			s.rows = rows
			return dims
		}))
}

func (s *signatureState) layoutItem(gtx layout.Context, t *theme.Theme, index int, row *signatureRow, current int) layout.Dimensions {
	info := &s.data.infos[index]
	selected := false
	for _, stamp := range info.Stamps {
		if stamp.Page == current {
			selected = true
			break
		}
	}
	recording := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(10), Right: t.Space.S, Top: t.Space.S, Bottom: t.Space.S}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return material.Clickable(gtx, &row.selectButton, func(gtx layout.Context) layout.Dimensions {
					semantic.DescriptionOp(info.label()).Add(gtx.Ops)
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							title := t.BodyLarge(info.label())
							title.MaxLines = 1
							return title.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							meta := signatureMeta(info)
							if meta == "" {
								return layout.Dimensions{}
							}
							label := t.Caption(meta)
							label.MaxLines = 2
							label.Color = t.Colors.FgMuted
							return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, label.Layout)
						}))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(signatureBadge(t, signatureDigestLabel(*info))),
						layout.Rigid(layout.Spacer{Width: t.Space.XS}.Layout),
						layout.Rigid(signatureBadge(t, signatureVerifyLabel(*info))),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							label := signatureTrustLabel(*info)
							if label == "" {
								return layout.Dimensions{}
							}
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(layout.Spacer{Width: t.Space.XS}.Layout),
								layout.Rigid(signatureBadge(t, label)))
						}))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if len(info.Stamps) == 0 {
					return layout.Inset{Top: t.Space.XS}.Layout(gtx, t.Caption("没有可定位的签章").Layout)
				}
				return layout.Inset{Top: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, signatureStampRows(t, info, row, true)...)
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

func signatureStampRows(t *theme.Theme, info *signatureInfo, row *signatureRow, withSeal bool) []layout.FlexChild {
	if len(row.stamps) != len(info.Stamps) {
		row.stamps = make([]widget.Clickable, len(info.Stamps))
	}
	if len(row.seals) != len(info.Stamps) {
		row.seals = make([]widget.Clickable, len(info.Stamps))
	}
	count := min(len(info.Stamps), maxSignatureStamps)
	items := make([]layout.FlexChild, 0, count+1)
	for stampIndex := range count {
		stamp := &info.Stamps[stampIndex]
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &row.stamps[stampIndex], func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("定位签章 " + stamp.ID).Add(gtx.Ops)
						return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							label := t.Caption(signatureStampLabel(*stamp))
							label.MaxLines = 2
							return label.Layout(gtx)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !withSeal || !stamp.HasSeal {
						return layout.Dimensions{}
					}
					return signatureSmallButton(t, &row.seals[stampIndex], "印章")(gtx)
				}))
		}))
	}
	if len(info.Stamps) > count {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: t.Space.XS}.Layout(gtx, t.Caption(fmt.Sprintf("…其余 %d 个签章", len(info.Stamps)-count)).Layout)
		}))
	}
	return items
}

func signatureSmallButton(t *theme.Theme, button *widget.Clickable, label string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return t.SmallButton(button, label).Layout(gtx)
	}
}

func signatureMeta(info *signatureInfo) string {
	parts := make([]string, 0, 4)
	if info.Company != "" && info.Company != info.Provider {
		parts = append(parts, info.Company)
	}
	if method := signatureMethodLabel(info.Method); method != "" {
		parts = append(parts, method)
	}
	if info.Date != "" {
		parts = append(parts, info.Date)
	}
	if info.ID != "" {
		parts = append(parts, "ID "+info.ID)
	}
	return joinSignatureParts(parts)
}

func joinSignatureParts(parts []string) string {
	out := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if out != "" {
			out += " · "
		}
		out += part
	}
	return out
}

func signatureStampLabel(stamp signatureStamp) string {
	label := "签章"
	if stamp.ID != "" {
		label += " " + stamp.ID
	}
	if stamp.Page >= 0 {
		label += fmt.Sprintf(" · 第 %d 页", stamp.Page+1)
	} else {
		label += " · 页码无法解析"
	}
	if box := stamp.bounds(); box.valid() {
		label += fmt.Sprintf(" · %.1f, %.1f · %.1f × %.1f mm", box.X, box.Y, box.Width, box.Height)
	}
	return label
}

func signatureDigestLabel(info signatureInfo) string {
	switch {
	case !info.HasDigest:
		return "摘要未检查"
	case info.DigestValid:
		return "摘要一致"
	default:
		return "摘要不一致"
	}
}

func signatureVerifyLabel(info signatureInfo) string {
	switch {
	case !info.HasVerification:
		return "签名值未检查"
	case info.Verified:
		return "签名值通过"
	default:
		return "签名值失败"
	}
}

func signatureTrustLabel(info signatureInfo) string {
	if !info.TrustChecked {
		return ""
	}
	if info.Trusted {
		return "证书链可信"
	}
	return "证书链未授信"
}

func signatureBadge(t *theme.Theme, text string) layout.Widget {
	tone := theme.Neutral
	switch text {
	case "摘要一致", "签名值通过", "完整验证通过", "证书链可信":
		tone = theme.Success
	case "摘要不一致", "签名值失败", "完整验证失败", "证书链未授信":
		tone = theme.Danger
	}
	return func(gtx layout.Context) layout.Dimensions {
		return t.Badge(text, tone).Layout(gtx)
	}
}

// sealHotspotPointer 把页面上的签章可见边界变成可点击热区。
type sealHotspotPointer struct {
	scene      pageScene
	pressed    int
	id         pointer.ID
	start      f32.Point
	last       f32.Point
	cursorTags []hotspotHoverTag
	hovered    int
}

func (p *sealHotspotPointer) layout(gtx layout.Context, scene pageScene, scale float32, dragging bool, activate func(pageSeal)) {
	p.hovered = 0
	if p.scene != scene {
		*p = sealHotspotPointer{scene: scene}
	}
	linked, ok := scene.(*linkedPageScene)
	if !ok || len(linked.seals) == 0 {
		return
	}
	if !gtx.Enabled() {
		p.pressed = 0
		return
	}
	defer clip.Rect{Max: image.Pt(int(math.Ceil(scene.Width())), int(math.Ceil(scene.Height())))}.Push(gtx.Ops).Pop()
	for {
		e, ok := gtx.Event(pointer.Filter{Target: p, Kinds: pointer.Press | pointer.Release | pointer.Drag | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := e.(pointer.Event); ok {
			p.handle(e, linked.seals, scale, gtx.Metric.PxPerDp, activate)
		}
	}
	event.Op(gtx.Ops, p)
	if dragging {
		return
	}
	if len(p.cursorTags) != len(linked.seals) {
		p.cursorTags = make([]hotspotHoverTag, len(linked.seals))
	}
	for i := range linked.seals {
		seal := &linked.seals[i]
		tag := &p.cursorTags[i]
		for {
			ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Enter | pointer.Move | pointer.Leave | pointer.Cancel})
			if !ok {
				break
			}
			if e, ok := ev.(pointer.Event); ok {
				tag.inside = e.Source == pointer.Mouse && (e.Kind == pointer.Enter || e.Kind == pointer.Move)
				tag.position = e.Position
			}
		}
		box := seal.Stamp.bounds()
		position := f32.Pt(float32(box.X)+tag.position.X*float32(box.Width),
			float32(box.Y)+tag.position.Y*float32(box.Height))
		if tag.inside && sealContains(*seal, position) {
			p.hovered = i + 1
		}
		transform := op.Affine(f32.NewAffine2D(float32(box.Width), 0, float32(box.X),
			0, float32(box.Height), float32(box.Y))).Push(gtx.Ops)
		area := clip.Rect{Max: image.Pt(1, 1)}.Push(gtx.Ops)
		event.Op(gtx.Ops, tag)
		pointer.CursorPointer.Add(gtx.Ops)
		area.Pop()
		transform.Pop()
	}
}

func (p *sealHotspotPointer) handle(e pointer.Event, seals []pageSeal, scale, pixelsPerDp float32, activate func(pageSeal)) {
	lookup := func() int {
		for i := range slices.Backward(seals) {
			if sealContains(seals[i], e.Position) {
				return i + 1
			}
		}
		return 0
	}
	switch e.Kind { //nolint:exhaustive // 滚轮由阅读区统一处理。
	case pointer.Leave:
		p.pressed = 0
	case pointer.Press:
		p.pressed = 0
		if (e.Source == pointer.Mouse && e.Buttons == pointer.ButtonPrimary) || e.Source == pointer.Touch {
			p.pressed, p.id, p.start, p.last = lookup(), e.PointerID, e.Position, e.Position
		}
	case pointer.Drag:
		if e.PointerID == p.id && linkDragExceeded(e.Position.Sub(p.start).Mul(scale), pixelsPerDp) {
			p.pressed = 0
		}
	case pointer.Release:
		if e.PointerID == p.id {
			index := p.pressed
			p.pressed = 0
			p.last = e.Position
			if index != 0 && lookup() == index && !linkDragExceeded(e.Position.Sub(p.start).Mul(scale), pixelsPerDp) && activate != nil {
				activate(seals[index-1])
			}
		}
	case pointer.Cancel:
		p.pressed = 0
	}
}

func sealContains(seal pageSeal, p f32.Point) bool {
	box := seal.Stamp.bounds()
	if !box.valid() {
		return false
	}
	x, y := (float64(p.X)-box.X)/box.Width, (float64(p.Y)-box.Y)/box.Height
	return x >= 0 && x <= 1 && y >= 0 && y <= 1
}

func (v *viewer) layoutPageSeals(gtx layout.Context, p *sealHotspotPointer, scene pageScene, scale float32, dragging bool) {
	p.layout(gtx, scene, scale, dragging, func(seal pageSeal) {
		v.openSealPopover(seal, p.last, scale)
	})
	if !v.sealPopover.open {
		return
	}
	linked, ok := scene.(*linkedPageScene)
	if !ok {
		return
	}
	for _, seal := range linked.seals {
		if seal.key() != v.sealPopover.seal.key() {
			continue
		}
		box := seal.Stamp.bounds()
		if !box.valid() {
			continue
		}
		rect := image.Rect(int(math.Round(box.X)), int(math.Round(box.Y)),
			int(math.Round(box.X+box.Width)), int(math.Round(box.Y+box.Height)))
		primary := v.appThemeOrDefault().Colors.Primary
		paint.FillShape(gtx.Ops, color.NRGBA{R: primary.R, G: primary.G, B: primary.B, A: 45}, clip.Rect{Min: rect.Min, Max: rect.Max}.Op())
	}
}

// sealPopoverState 是页面签章点击后的属性浮层。
type sealPopoverState struct {
	open         bool
	seal         pageSeal
	anchor       image.Rectangle
	position     f32.Point
	hasPosition  bool
	closeButton  widget.Clickable
	backdrop     widget.Clickable
	checksButton widget.Clickable
	stampButtons []widget.Clickable
	sealButtons  []widget.Clickable
	list         widget.List
	panel        struct{}
	showChecks   bool
}

func (s *sealPopoverState) openSeal(seal pageSeal, anchor image.Rectangle) {
	s.open = true
	s.seal = seal
	s.anchor = anchor
	s.hasPosition = !anchor.Empty()
	s.showChecks = false
	s.list = widget.List{}
}

func (s *sealPopoverState) close() {
	s.open = false
	s.seal = pageSeal{}
	s.anchor = image.Rectangle{}
	s.hasPosition = false
	s.stampButtons = nil
	s.sealButtons = nil
}

func (s *sealPopoverState) listen(gtx layout.Context) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	defer (pointer.PassOp{}).Push(gtx.Ops).Pop()
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: s, Kinds: pointer.Enter | pointer.Move | pointer.Leave | pointer.Press | pointer.Drag | pointer.Cancel})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok {
			s.position = e.Position
			s.hasPosition = true
		}
	}
	event.Op(gtx.Ops, s)
}

func (v *viewer) openSealPopover(seal pageSeal, position f32.Point, scale float32) {
	anchor := image.Rectangle{}
	box := seal.Stamp.bounds()
	if box.valid() && v.sealPopover.hasPosition {
		width, height := float32(box.Width)*scale, float32(box.Height)*scale
		nx := (position.X - float32(box.X)) / float32(box.Width)
		ny := (position.Y - float32(box.Y)) / float32(box.Height)
		left := v.sealPopover.position.X - nx*width
		top := v.sealPopover.position.Y - ny*height
		anchor = image.Rect(int(math.Round(float64(left))), int(math.Round(float64(top))),
			int(math.Round(float64(left+width))), int(math.Round(float64(top+height))))
	}
	v.sealPopover.openSeal(seal, anchor)
}

func (v *viewer) handleSealPopover(gtx layout.Context, submit func(request)) {
	s := &v.sealPopover
	if !s.open {
		return
	}
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &s.panel, Kinds: pointer.Press | pointer.Release | pointer.Cancel}); !ok {
			break
		}
	}
	if s.backdrop.Clicked(gtx) || s.closeButton.Clicked(gtx) {
		s.close()
		return
	}
	if s.checksButton.Clicked(gtx) {
		s.showChecks = !s.showChecks
		return
	}
	if v.busy {
		return
	}
	for index := range s.stampButtons {
		if s.stampButtons[index].Clicked(gtx) {
			if index < len(s.seal.Info.Stamps) {
				v.gotoSeal(pageSeal{Info: s.seal.Info, Stamp: s.seal.Info.Stamps[index]}, submit)
			}
			return
		}
		if index < len(s.sealButtons) && s.sealButtons[index].Clicked(gtx) {
			if index < len(s.seal.Info.Stamps) && s.seal.Info.Stamps[index].HasSeal {
				v.requestSeal(pageSeal{Info: s.seal.Info, Stamp: s.seal.Info.Stamps[index]}, false)
			}
			return
		}
	}
}

func (v *viewer) layoutSealPopover(gtx layout.Context, t *theme.Theme) {
	s := &v.sealPopover
	if !s.open || v.menu.open || v.menu.about || v.showRecent {
		return
	}
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	background := gtx
	background.Constraints = layout.Exact(size)
	s.backdrop.Layout(background, func(gtx layout.Context) layout.Dimensions {
		paint.Fill(gtx.Ops, t.Colors.Overlay)
		return layout.Dimensions{Size: size}
	})
	width := min(gtx.Dp(unit.Dp(360)), size.X-2*gtx.Dp(t.Space.M))
	height := min(gtx.Dp(unit.Dp(480)), size.Y-2*gtx.Dp(t.Space.M))
	if width <= 0 || height <= 0 {
		return
	}
	frame := sealPopoverFrame(size, s.anchor, width, height)
	if frame.Empty() {
		return
	}
	defer op.Offset(frame.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(frame.Size())
	t.Shadow(gtx, frame.Size(), t.Radius.L, 1)
	radius := gtx.Dp(t.Radius.L)
	defer clip.UniformRRect(image.Rectangle{Max: frame.Size()}, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, t.Colors.SurfaceRaised)
	event.Op(gtx.Ops, &s.panel)
	if len(s.stampButtons) != len(s.seal.Info.Stamps) {
		s.stampButtons = make([]widget.Clickable, len(s.seal.Info.Stamps))
		s.sealButtons = make([]widget.Clickable, len(s.seal.Info.Stamps))
	}
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					title := t.BodyLarge("签章属性")
					title.MaxLines = 1
					return layout.Inset{Left: t.Space.M, Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, title.Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &s.closeButton, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("关闭签章属性").Add(gtx.Ops)
						return layout.UniformInset(unit.Dp(10)).Layout(gtx, t.BodyLarge("×").Layout)
					})
				}))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			s.list.Axis = layout.Vertical
			return material.List(t.Material(), &s.list).Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				return layout.Inset{Left: t.Space.M, Right: t.Space.M, Bottom: t.Space.M}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							title := t.BodyLarge(s.seal.label())
							title.MaxLines = 2
							return title.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							meta := signatureMeta(&s.seal.Info)
							if meta == "" {
								return layout.Dimensions{}
							}
							label := t.Caption(meta)
							label.MaxLines = 3
							label.Color = t.Colors.FgMuted
							return layout.Inset{Top: unit.Dp(3)}.Layout(gtx, label.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(signatureBadge(t, signatureDigestLabel(s.seal.Info))),
									layout.Rigid(layout.Spacer{Width: t.Space.XS}.Layout),
									layout.Rigid(signatureBadge(t, signatureVerifyLabel(s.seal.Info))),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										label := signatureTrustLabel(s.seal.Info)
										if label == "" {
											return layout.Dimensions{}
										}
										return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(layout.Spacer{Width: t.Space.XS}.Layout),
											layout.Rigid(signatureBadge(t, label)))
									}))
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if s.seal.Info.ValidationStatus == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, signatureBadge(t, signatureValidationLabel(s.seal.Info.ValidationStatus)))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if len(s.seal.Info.Checks) == 0 {
								return layout.Dimensions{}
							}
							label := "展开完整验证明细"
							if s.showChecks {
								label = "收起完整验证明细"
							}
							return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, signatureSmallButton(t, &s.checksButton, label))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !s.showChecks {
								return layout.Dimensions{}
							}
							return layout.Inset{Top: t.Space.XS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, signatureCheckRows(t, s.seal.Info.Checks)...)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if len(s.seal.Info.Stamps) == 0 {
								return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, t.Caption("没有可定位的签章").Layout)
							}
							return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, signaturePopoverStampRows(t, s)...)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if s.seal.Info.VerificationError == "" {
								return layout.Dimensions{}
							}
							label := t.Caption("验签错误：" + s.seal.Info.VerificationError)
							label.Color = t.Colors.Danger
							return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, label.Layout)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							label := t.Caption("显示解析时的签名检查；未完成的检查不代表通过。")
							label.Color = t.Colors.FgMuted
							return layout.Inset{Top: t.Space.S}.Layout(gtx, label.Layout)
						}))
				})
			})
		}))
}

func signatureCheckRows(t *theme.Theme, checks []signatureCheck) []layout.FlexChild {
	items := make([]layout.FlexChild, 0, len(checks))
	for _, check := range checks {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			text := signatureCheckLabel(check.Code) + "：" + signatureCheckStatusLabel(check.Status)
			if check.Message != "" {
				text += "（" + check.Message + "）"
			}
			label := t.Caption(text)
			label.MaxLines = 3
			return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, label.Layout)
		}))
	}
	return items
}

func signaturePopoverStampRows(t *theme.Theme, s *sealPopoverState) []layout.FlexChild {
	count := min(len(s.seal.Info.Stamps), maxSignatureStamps)
	items := make([]layout.FlexChild, 0, count+1)
	for index := range count {
		stamp := &s.seal.Info.Stamps[index]
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &s.stampButtons[index], func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("定位签章 " + stamp.ID).Add(gtx.Ops)
						label := t.Caption(signatureStampLabel(*stamp))
						label.MaxLines = 3
						return layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, label.Layout)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !stamp.HasSeal {
						return layout.Dimensions{}
					}
					return signatureSmallButton(t, &s.sealButtons[index], "印章")(gtx)
				}))
		}))
	}
	if len(s.seal.Info.Stamps) > count {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: t.Space.XS}.Layout(gtx, t.Caption(fmt.Sprintf("…其余 %d 个签章", len(s.seal.Info.Stamps)-count)).Layout)
		}))
	}
	return items
}

func sealPopoverFrame(window image.Point, anchor image.Rectangle, width, height int) image.Rectangle {
	margin := 12
	left := (window.X - width) / 2
	top := (window.Y - height) / 2
	if !anchor.Empty() {
		left = anchor.Max.X + margin
		if left+width > window.X-margin {
			left = anchor.Min.X - margin - width
		}
		top = anchor.Min.Y
	}
	left = max(margin, min(left, window.X-margin-width))
	top = max(margin, min(top, window.Y-margin-height))
	if left < 0 || top < 0 || left+width > window.X || top+height > window.Y {
		return image.Rectangle{}
	}
	return image.Rectangle{Min: image.Pt(left, top), Max: image.Pt(left+width, top+height)}
}

// sealPreviewState 是印章图像弹层；图像由 worker 读取并解码。
type sealPreviewState struct {
	open        bool
	loading     bool
	title       string
	err         string
	image       paint.ImageOp
	hasImage    bool
	closeButton widget.Clickable
	backdrop    widget.Clickable
	panel       struct{}
}

func (s *sealPreviewState) closePreview() {
	s.open = false
	s.loading = false
	s.title = ""
	s.err = ""
	s.image = paint.ImageOp{}
	s.hasImage = false
}

func (s *sealPreviewState) accept(result sealResult) {
	s.loading = false
	if result.err != nil {
		s.err, s.hasImage = result.err.Error(), false
		return
	}
	if result.image == nil {
		s.err, s.hasImage = "印章图像为空", false
		return
	}
	s.image, s.hasImage, s.err = paint.NewImageOp(result.image), true, ""
}

func (v *viewer) requestSeal(seal pageSeal, thumbnail bool) {
	if v.busy {
		v.status = "请等待当前操作完成"
		return
	}
	index := seal.stampIndex()
	if index < 0 || !seal.Stamp.HasSeal {
		v.status = "此签章没有可预览的印章"
		return
	}
	v.sealPreview = sealPreviewState{open: true, loading: true, title: "印章 " + seal.Stamp.ID}
	if v.submitSeal == nil {
		v.sealPreview.loading = false
		v.sealPreview.err = "无法请求印章"
		return
	}
	v.submitSeal(sealRequest{scope: seal.Info.Scope, signatureID: seal.Info.ID, stampIndex: index, thumbnail: thumbnail})
}

func (v *viewer) handleSealPreview(gtx layout.Context) {
	s := &v.sealPreview
	if !s.open {
		return
	}
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &s.panel, Kinds: pointer.Press | pointer.Release | pointer.Cancel}); !ok {
			break
		}
	}
	if s.closeButton.Clicked(gtx) || s.backdrop.Clicked(gtx) {
		s.closePreview()
	}
}

func (v *viewer) layoutSealPreview(gtx layout.Context, t *theme.Theme) {
	s := &v.sealPreview
	if !s.open || v.menu.open || v.menu.about || v.showRecent {
		return
	}
	size := gtx.Constraints.Max
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	background := gtx
	background.Constraints = layout.Exact(size)
	s.backdrop.Layout(background, func(gtx layout.Context) layout.Dimensions {
		paint.Fill(gtx.Ops, t.Colors.OverlayStrong)
		return layout.Dimensions{Size: size}
	})
	width := min(gtx.Dp(unit.Dp(720)), size.X-2*gtx.Dp(t.Space.L))
	height := min(gtx.Dp(unit.Dp(560)), size.Y-2*gtx.Dp(t.Space.L))
	if width <= 0 || height <= 0 {
		return
	}
	frame := image.Rectangle{Min: image.Pt((size.X-width)/2, (size.Y-height)/2), Max: image.Pt((size.X+width)/2, (size.Y+height)/2)}
	defer op.Offset(frame.Min).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Exact(frame.Size())
	t.Shadow(gtx, frame.Size(), t.Radius.L, 1)
	radius := gtx.Dp(t.Radius.L)
	defer clip.UniformRRect(image.Rectangle{Max: frame.Size()}, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, t.Colors.SurfaceRaised)
	event.Op(gtx.Ops, &s.panel)
	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					title := t.BodyLarge(s.title)
					title.MaxLines = 1
					return layout.Inset{Left: t.Space.M, Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, title.Layout)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return material.Clickable(gtx, &s.closeButton, func(gtx layout.Context) layout.Dimensions {
						semantic.DescriptionOp("关闭印章预览").Add(gtx.Ops)
						return layout.UniformInset(unit.Dp(10)).Layout(gtx, t.BodyLarge("×").Layout)
					})
				}))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(0, 0)
			switch {
			case s.loading:
				return layout.Center.Layout(gtx, t.Body("正在读取印章…").Layout)
			case s.err != "":
				return layout.Center.Layout(gtx, t.Body("印章读取失败："+s.err).Layout)
			case !s.hasImage:
				return layout.Center.Layout(gtx, t.Body("没有可显示的印章").Layout)
			default:
				return layout.UniformInset(t.Space.S).Layout(gtx, widget.Image{Src: s.image, Fit: widget.Contain}.Layout)
			}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			label := t.Caption("仅为印章图像，不代表验签通过")
			label.Color = t.Colors.FgMuted
			return layout.Inset{Left: t.Space.M, Right: t.Space.M, Bottom: unit.Dp(10)}.Layout(gtx, label.Layout)
		}))
}

// gotoSeal 请求跳转到签章所在页；页面就绪后由 acceptResponse 调用 focusSeal。
func (v *viewer) gotoSeal(seal pageSeal, submit func(request)) {
	page, ok := seal.Stamp.page(v.total)
	if !ok {
		v.status = "签章页码或位置无效"
		return
	}
	if v.busy {
		v.status = "请等待当前操作完成"
		return
	}
	if page != v.page && submit == nil {
		v.status = "无法请求跳转"
		return
	}
	v.sealPopover.close()
	if page == v.page {
		v.focusSeal(seal)
		return
	}
	v.pendingSeal = &seal
	v.status = fmt.Sprintf("正在定位第 %d 页签章…", page+1)
	submit(request{page: page})
}

// focusSeal 把签章滚动到阅读区上方三分之一，并打开属性浮层。
func (v *viewer) focusSeal(seal pageSeal) {
	box := seal.Stamp.bounds()
	if !box.valid() {
		return
	}
	scale := v.viewport.scale
	if v.continuous.enabled && v.continuous.metadata != nil && seal.Stamp.Page >= 0 && seal.Stamp.Page < len(v.continuous.metadata) {
		meta := v.continuous.metadata[seal.Stamp.Page]
		if meta.err == nil && validPositive(meta.size.width) && v.viewport.viewport.X > 0 {
			scale = float32(v.viewport.viewport.X) / float32(meta.size.width)
		}
	}
	if scale <= 0 {
		scale = 1
	}
	y := float32(box.Y) * scale
	if v.continuous.enabled {
		columns := 1
		if v.continuous.double {
			columns = 2
		}
		v.continuous.list.Position.First = seal.Stamp.Page / columns
		v.continuous.list.Position.Offset = int(max(0, y-80))
		v.continuous.scrollFraction = 0
		v.continuous.first = -1
	} else {
		v.viewport.offset.Y = y - float32(v.viewport.viewport.Y)/3
		v.viewport.clamp()
	}
	v.page = seal.Stamp.Page
	if v.total > 0 {
		v.pageInput.SetText(strconv.Itoa(v.page + 1))
	}
	v.thumbnails.reveal(v.page)
	v.sealPopover.openSeal(seal, image.Rectangle{})
}
