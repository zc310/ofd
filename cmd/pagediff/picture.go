//go:build (linux && !android) || darwin || windows

package main

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

type reportImage struct {
	bitmap *ui.Bitmap
	err    message
	loaded bool
}

func (img *reportImage) load(uri string) {
	if img.loaded {
		return
	}
	img.loaded = true
	if uri == "" {
		return
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(uri, prefix) {
		img.err = msg("previewNotPNG")
		return
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, prefix))
	if err == nil {
		img.bitmap, err = ui.DecodeBitmap(data)
	}
	if err != nil {
		img.err = failure("loadPreview", err)
	}
}

type pagePicture struct {
	images      [3]reportImage
	mode        *ui.Signal[int]     // 0 并排，1 叠加，2 差异图；不保存翻译后的标签。
	overlay     *ui.Signal[float64] // 叠加模式下对比版的不透明度百分比。
	zoom        *ui.Signal[float32]
	center      *ui.Signal[ui.Point]
	region      *ui.Signal[int]
	initialized bool
}

func (view *pagePicture) init() {
	if view.initialized {
		return
	}
	view.initialized = true
	view.mode = ui.NewSignal(0)
	view.overlay = ui.NewSignal(float64(50))
	view.zoom = ui.NewSignal(float32(1))
	view.center = ui.NewSignal(ui.Point{X: .5, Y: .5})
	view.region = ui.NewSignal(-1)
}

func (view *pagePicture) reset() {
	view.init()
	view.zoom.Set(1)
	view.center.Set(ui.Point{X: .5, Y: .5})
	view.region.Set(-1)
}

func (view *pagePicture) focus(visual *compare.VisualChange, region int) {
	view.init()
	bounds := visual.Regions[region].Bounds
	w, h := float32(max(visual.Width, 1)), float32(max(visual.Height, 1))
	view.center.Set(ui.Point{
		X: float32(bounds[0]+bounds[2]) / (2 * w),
		Y: float32(bounds[1]+bounds[3]) / (2 * h),
	})
	view.zoom.Set(min(16, max(1, .6*min(w/float32(max(bounds[2]-bounds[0], 1)), h/float32(max(bounds[3]-bounds[1], 1))))))
	view.region.Set(region)
}

func (view *pagePicture) stepRegion(visual *compare.VisualChange, direction int) {
	if visual == nil || len(visual.Regions) == 0 {
		return
	}
	region := view.region.Peek()
	next := region + direction
	if region < 0 {
		next = 0
		if direction < 0 {
			next = len(visual.Regions) - 1
		}
	}
	if next >= 0 && next < len(visual.Regions) {
		view.focus(visual, next)
	}
}

// setZoom 限制缩放范围并更新显示。
func (view *pagePicture) setZoom(zoom float32) {
	view.init()
	view.zoom.Set(min(16, max(1, zoom)))
}

func (view *pagePicture) draw(report *compare.Report, page *compare.PageChange, compact bool) {
	c := ui.Current()
	view.init()
	t := ui.Untrack(c.Theme)
	visual := page.Visual
	if visual == nil {
		reportSurfaceCard().Children(func() {
			reportMuted(tr("noPreview"))
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		if visual.ChangedPixels > 0 {
			statusBadge("modified", tr("visualChanged"))
			options := []string{tr("sideBySide"), tr("overlay"), tr("differenceImage")}
			selected := ui.NewSignal(options[view.mode.Peek()])
			ui.Select(selected, options).Key("picture-mode").Style(s.Width(150)).Label(tr("visualMode")).OnChange(func() {
				for i, option := range options {
					if selected.Peek() == option {
						view.mode.Set(i)
						break
					}
				}
			})
			ui.DynamicOn(view.mode.Get, func(mode int) {
				if mode != 1 {
					return
				}
				if compact {
					ui.Textf("%.0f%%", view.overlay).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				} else {
					ui.Textf("%s %.0f%%", tr("overlayBlend"), view.overlay).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				ui.Slider(view.overlay, 0, 100).Key("picture-overlay-blend").Style(s.Width(140)).
					Label(tr("overlayBlend")).Tooltip(tr("overlayBlend"))
			})
		} else {
			statusBadge("unchanged", tr("visualEqual"))
		}
		ui.Button(tr("zoomOut")).OnClick(func() {
			view.setZoom(view.zoom.Peek() / 1.5)
		})
		ui.Button(tr("zoomIn")).OnClick(func() {
			view.setZoom(view.zoom.Peek() * 1.5)
		})
		ui.Button(tr("fitWindow")).OnClick(func() {
			view.reset()
		})
		ui.Textf("%.0f%%", view.zoom).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Grow(1))
		if len(visual.Regions) > 0 && !compact {
			ui.Button(tr("previousRegion")).OnClick(func() {
				view.stepRegion(visual, -1)
			})
			ui.Text(func() string {
				return tr("regionPosition", "region", max(view.region.Get()+1, 0), "regions", len(visual.Regions))
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Button(tr("nextRegion")).OnClick(func() {
				view.stepRegion(visual, 1)
			})
		}
	})
	if visual.ChangedPixels > 0 && !compact {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10)).Children(func() {
			ui.Text(tr("pixelStatistics", "pixels", visual.ChangedPixels, "total", visual.TotalPixels, "ratio", fmt.Sprintf("%.4f", visual.Ratio*100))).
				Style(s.TextColor(s.Palette.TextMuted))
			if visual.RegionsTruncated {
				ui.Text(tr("regionsTruncated")).Style(s.TextColor(s.Palette.Warning))
			}
			ui.Text(tr("visualHelp")).Style(s.TextColor(s.Palette.TextMuted))
		})
	} else if visual.ChangedPixels == 0 && !compact {
		reportMuted(tr("identicalPreview"))
	}
	ui.DynamicOn(view.mode.Get, func(mode int) {
		for i, uri := range []string{visual.BeforePNG, visual.AfterPNG, visual.DiffPNG} {
			if (mode == 2) != (i == 2) && visual.ChangedPixels > 0 {
				continue
			}
			view.images[i].load(uri)
			if view.images[i].err != nil {
				reportMuted(view.images[i].err())
			}
		}
		area := ui.Button("").Key("picture-canvas").Label(tr("pagePicture")).Style(s.Padding(0), s.Width(s.Fill), s.Grow(1), s.MinHeight(140), s.Radius(10))
		var press ui.Point
		panning, dragged := false, false
		paneAt := func() ui.Rect {
			bounds := area.Bounds()
			return picturePane(ui.Rect{W: bounds.W, H: bounds.H}, mode == 0 && visual.ChangedPixels > 0, 0)
		}
		area.OnPointer(func(event ui.PointerEvent) {
			switch event.Kind {
			case ui.PointerPress:
				press = ui.Point{X: event.X, Y: event.Y}
				panning, dragged = true, false
			case ui.PointerMove:
				if !panning {
					return
				}
				if math.Abs(float64(event.X-press.X))+math.Abs(float64(event.Y-press.Y)) > 4 {
					dragged = true
				}
				view.pan(visual, paneAt(), event.X-press.X, event.Y-press.Y)
				press = ui.Point{X: event.X, Y: event.Y}
			case ui.PointerRelease, ui.PointerCancel:
				panning = false
				if event.Kind == ui.PointerRelease && !dragged && visual.ChangedPixels > 0 {
					view.click(visual, area.Bounds(), event.X, event.Y)
				}
			}
		})
		area.OnScroll(func(event ui.ScrollEvent) bool {
			if event.Mods&ui.Ctrl != 0 {
				view.setZoom(view.zoom.Peek() * float32(math.Exp(float64(-event.DY)*.01)))
			} else {
				view.pan(visual, paneAt(), -event.DX, -event.DY)
			}
			return true
		})
		area.OnPinch(func(event ui.Pinch) {
			view.setZoom(view.zoom.Peek() * event.Scale)
		})
		// 画面按状态重绘：Draw 本身不跟踪信号。
		ui.Effect(func() {
			view.zoom.Get()
			view.center.Get()
			view.region.Get()
			view.overlay.Get()
			area.Repaint()
		})
		area.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, canvasColor(t.Dark), 10)
			if visual.ChangedPixels == 0 {
				view.paintPane(p, picturePane(r, false, 0), visual, report, page, 0, tr("beforeIdentical"))
				return
			}
			switch mode {
			case 0:
				if report.Image != nil {
					view.paintPane(p, picturePane(r, true, 0), visual, report, page, 0, tr("baseline"))
					view.paintPane(p, picturePane(r, true, 1), visual, report, page, 1, tr("target"))
					return
				}
				view.paintPane(p, picturePane(r, true, 0), visual, report, page, 0,
					tr("beforePageTitle", "page", numberLabel(page.Before)))
				view.paintPane(p, picturePane(r, true, 1), visual, report, page, 1,
					tr("afterPageTitle", "page", numberLabel(page.After)))
			case 1:
				view.paintPane(p, picturePane(r, false, 0), visual, report, page, 3, tr("overlayTitle"))
			case 2:
				view.paintPane(p, picturePane(r, false, 0), visual, report, page, 2, tr("differenceImage"))
			}
		})
	})
}

// click 选择点击位置下的变化区域。
func (view *pagePicture) click(visual *compare.VisualChange, bounds ui.Rect, x, y float32) {
	split := view.mode.Peek() == 0
	side := 0
	if split && x > bounds.W/2 {
		side = 1
	}
	pane := picturePane(bounds, split, side)
	scale, originX, originY := view.transform(visual, pane)
	if scale <= 0 {
		return
	}
	px, py := (x-originX)/scale, (y-originY)/scale
	for i, region := range visual.Regions {
		b := region.Bounds
		if px >= float32(b[0]) && px < float32(b[2]) && py >= float32(b[1]) && py < float32(b[3]) {
			view.focus(visual, i)
			break
		}
	}
}

func canvasColor(dark bool) s.Color {
	if dark {
		return s.Hex("#0b151b")
	}
	return s.Hex("#e9eff3")
}

func picturePane(r ui.Rect, split bool, side int) ui.Rect {
	if split {
		const gap = 12
		r.W = (r.W - gap) / 2
		r.X += float32(side) * (r.W + gap)
	}
	r.X, r.Y, r.W, r.H = r.X+12, r.Y+38, max(1, r.W-24), max(1, r.H-50)
	return r
}

func (view *pagePicture) transform(visual *compare.VisualChange, r ui.Rect) (float32, float32, float32) {
	w, h := float32(max(visual.Width, 1)), float32(max(visual.Height, 1))
	scale := min(r.W/w, r.H/h) * view.zoom.Peek()
	center := view.center.Peek()
	return scale, r.X + r.W/2 - center.X*w*scale, r.Y + r.H/2 - center.Y*h*scale
}

func (view *pagePicture) pan(visual *compare.VisualChange, pane ui.Rect, dx, dy float32) {
	scale, _, _ := view.transform(visual, pane)
	if scale <= 0 {
		return
	}
	view.center.Update(func(center ui.Point) ui.Point {
		center.X = min(1, max(0, center.X-dx/(scale*float32(max(visual.Width, 1)))))
		center.Y = min(1, max(0, center.Y-dy/(scale*float32(max(visual.Height, 1)))))
		return center
	})
}

func (view *pagePicture) paintPane(p *ui.Painter, pane ui.Rect, visual *compare.VisualChange, report *compare.Report, page *compare.PageChange, side int, title string) {
	t := p.Theme()
	layout := p.ShapeText(title, s.FontSize(13), pane.W)
	p.Text(layout, pane.X, pane.Y-24, t.TextMuted)
	p.Fill(pane, canvasColor(t.Dark), 4)
	p.Border(pane, t.Border, 1, 4)
	p.Clip(pane, 4, func() {
		scale, x, y := view.transform(visual, pane)
		p.Fill(ui.Rect{X: x, Y: y, W: float32(visual.Width) * scale, H: float32(visual.Height) * scale},
			s.RGB(255, 255, 255), 0)
		draw := func(index int, opacity float32) {
			bitmap := view.images[index].bitmap
			if bitmap == nil {
				return
			}
			w, h := float32(visual.Width), float32(visual.Height)
			if index < 2 {
				input, number := report.Inputs[report.Baseline-1], page.Before
				if index == 1 {
					input, number = report.Inputs[report.Comparisons[0].Target-1], page.After
				}
				if number > 0 && number <= len(input.Pages) {
					size := input.Pages[number-1]
					if size.PixelWidth > 0 && size.PixelHeight > 0 {
						w, h = float32(size.PixelWidth), float32(size.PixelHeight)
					} else {
						w = float32(math.Ceil(size.Width * report.Options.DPI / 25.4))
						h = float32(math.Ceil(size.Height * report.Options.DPI / 25.4))
					}
				}
			}
			p.ImageRegion(bitmap, ui.Rect{}, ui.Rect{X: x, Y: y, W: w * scale, H: h * scale},
				ui.ImageOptions{Tint: s.RGBA(255, 255, 255, opacity)})
		}
		if side == 3 {
			draw(0, 1)
			// 对比版覆盖在基准版上；50% 即各占一半，0% 只看基准版，100% 只看对比版。
			if opacity := float32(view.overlay.Peek() / 100); opacity > 0 {
				draw(1, opacity)
			}
		} else {
			draw(side, 1)
			if view.images[side].bitmap == nil {
				note := p.ShapeText(tr("noSidePreview"), s.FontSize(14), pane.W-24)
				p.Text(note, pane.X+12, pane.Y+12, t.TextMuted)
			}
		}
		for i, region := range visual.Regions {
			b := region.Bounds
			r := ui.Rect{X: x + float32(b[0])*scale, Y: y + float32(b[1])*scale, W: float32(b[2]-b[0]) * scale, H: float32(b[3]-b[1]) * scale}
			color, width := s.RGB(199, 53, 69), float32(1)
			if i == view.region.Peek() {
				color, width = s.RGB(38, 134, 168), 3
				p.Fill(r, s.RGBA(38, 134, 168, 0.12), 0)
			}
			p.Border(r, color, width, 0)
		}
	})
}
