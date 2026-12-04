//go:build (linux && !android) || darwin || windows

package main

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"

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
	images           [3]reportImage
	mode             int // 0 并排，1 叠加，2 差异图；不保存翻译后的标签。
	zoom             float32
	centerX, centerY float32
	region           int
	initialized      bool
}

func (view *pagePicture) init() {
	if !view.initialized {
		view.initialized = true
		view.reset()
	}
}

func (view *pagePicture) reset() {
	view.zoom, view.centerX, view.centerY, view.region = 1, .5, .5, -1
}

func (view *pagePicture) focus(visual *compare.VisualChange, region int) {
	view.init()
	bounds := visual.Regions[region].Bounds
	w, h := float32(max(visual.Width, 1)), float32(max(visual.Height, 1))
	view.centerX = float32(bounds[0]+bounds[2]) / (2 * w)
	view.centerY = float32(bounds[1]+bounds[3]) / (2 * h)
	view.zoom = min(16, max(1, .6*min(w/float32(max(bounds[2]-bounds[0], 1)), h/float32(max(bounds[3]-bounds[1], 1)))))
	view.region = region
}

func (view *pagePicture) stepRegion(visual *compare.VisualChange, direction int) {
	if visual == nil || len(visual.Regions) == 0 {
		return
	}
	next := view.region + direction
	if view.region < 0 {
		next = 0
		if direction < 0 {
			next = len(visual.Regions) - 1
		}
	}
	if next >= 0 && next < len(visual.Regions) {
		view.focus(visual, next)
	}
}

func (view *pagePicture) draw(c *ui.Context, report *compare.Report, page *compare.PageChange) {
	view.init()
	t := c.Theme()
	compact := compactReport(c)
	visual := page.Visual
	if visual == nil {
		reportSurfaceCard(c).Children(func() {
			reportMuted(c, tr("noPreview"))
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		if visual.ChangedPixels > 0 {
			statusBadge(c, "modified", tr("visualChanged"))
			options := []string{tr("sideBySide"), tr("overlay"), tr("differenceImage")}
			selected := options[view.mode]
			if ui.Select(c.Key("picture-mode"), &selected, options).Width(150).Label(tr("visualMode")).Changed() {
				for i, option := range options {
					if selected == option {
						view.mode = i
						break
					}
				}
			}
		} else {
			statusBadge(c, "unchanged", tr("visualEqual"))
		}
		if ui.Button(c, tr("zoomOut")).Clicked() {
			view.zoom = max(1, view.zoom/1.5)
		}
		if ui.Button(c, tr("zoomIn")).Clicked() {
			view.zoom = min(16, view.zoom*1.5)
		}
		if ui.Button(c, tr("fitWindow")).Clicked() {
			view.reset()
		}
		ui.Text(c, fmt.Sprintf("%.0f%%", view.zoom*100)).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Grow(1)
		if len(visual.Regions) > 0 && !compact {
			if ui.Button(c, tr("previousRegion")).Clicked() {
				view.stepRegion(visual, -1)
			}
			ui.Text(c, tr("regionPosition", "region", max(view.region+1, 0), "regions", len(visual.Regions))).
				FontSize(12).TextColor(t.TextMuted)
			if ui.Button(c, tr("nextRegion")).Clicked() {
				view.stepRegion(visual, 1)
			}
		}
	})
	if visual.ChangedPixels > 0 && !compact {
		ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
			ui.Text(c, tr("pixelStatistics", "pixels", visual.ChangedPixels, "total", visual.TotalPixels, "ratio", fmt.Sprintf("%.4f", visual.Ratio*100))).
				TextColor(t.TextMuted)
			if visual.RegionsTruncated {
				ui.Text(c, tr("regionsTruncated")).TextColor(t.Warning)
			}
			ui.Text(c, tr("visualHelp")).TextColor(t.TextMuted)
		})
	} else if visual.ChangedPixels == 0 && !compact {
		reportMuted(c, tr("identicalPreview"))
	}
	for i, uri := range []string{visual.BeforePNG, visual.AfterPNG, visual.DiffPNG} {
		if (view.mode == 2) != (i == 2) && visual.ChangedPixels > 0 {
			continue
		}
		view.images[i].load(uri)
		if view.images[i].err != nil {
			reportMuted(c, view.images[i].err())
		}
	}
	area := ui.Button(c, "").Key("picture-canvas").Label(tr("pagePicture")).Padding(0).FillWidth().Grow(1).MinHeight(160).
		Radius(10)
	bounds := area.Bounds()
	pane := picturePane(ui.Rect{W: bounds.W, H: bounds.H}, view.mode == 0 && visual.ChangedPixels > 0, 0)
	if dx, dy, dragged := area.Dragged(); dragged {
		view.pan(visual, pane, dx, dy)
	}
	area.HandleInput(func(event ui.InputEvent) bool {
		if event.Kind == ui.InputScroll {
			if event.Mods&ui.Ctrl != 0 {
				view.zoom = min(16, max(1, view.zoom*float32(math.Exp(float64(-event.DY)*.01))))
			} else {
				view.pan(visual, pane, -event.DX, -event.DY)
			}
			return true
		}
		if event.Kind == ui.InputZoom {
			view.zoom = min(16, max(1, view.zoom*event.Scale))
			return true
		}
		return false
	})
	if area.Clicked() && visual.ChangedPixels > 0 {
		x, y, _ := area.PointerPosition()
		if view.mode == 0 && x > bounds.W/2 {
			pane = picturePane(ui.Rect{W: bounds.W, H: bounds.H}, true, 1)
		}
		scale, originX, originY := view.transform(visual, pane)
		if scale > 0 {
			px, py := (x-originX)/scale, (y-originY)/scale
			for i, region := range visual.Regions {
				b := region.Bounds
				if px >= float32(b[0]) && px < float32(b[2]) && py >= float32(b[1]) && py < float32(b[3]) {
					view.focus(visual, i)
					break
				}
			}
		}
	}
	area.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, canvasColor(t.Dark), 10)
		if visual.ChangedPixels == 0 {
			view.paintPane(p, picturePane(r, false, 0), visual, report, page, 0, tr("beforeIdentical"))
			return
		}
		switch view.mode {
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
}

func canvasColor(dark bool) ui.Color {
	if dark {
		return ui.Hex("#0b151b")
	}
	return ui.Hex("#e9eff3")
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
	scale := min(r.W/w, r.H/h) * view.zoom
	return scale, r.X + r.W/2 - view.centerX*w*scale, r.Y + r.H/2 - view.centerY*h*scale
}

func (view *pagePicture) pan(visual *compare.VisualChange, pane ui.Rect, dx, dy float32) {
	scale, _, _ := view.transform(visual, pane)
	if scale <= 0 {
		return
	}
	view.centerX = min(1, max(0, view.centerX-dx/(scale*float32(max(visual.Width, 1)))))
	view.centerY = min(1, max(0, view.centerY-dy/(scale*float32(max(visual.Height, 1)))))
}

func (view *pagePicture) paintPane(p *ui.Painter, pane ui.Rect, visual *compare.VisualChange, report *compare.Report, page *compare.PageChange, side int, title string) {
	t := p.Theme()
	p.Text(pane.X, pane.Y-24, title, 13, t.TextMuted)
	p.Fill(pane, canvasColor(t.Dark), 4)
	p.Stroke(pane, t.Border, 4, 1)
	p.Clip(pane, 4, func() {
		scale, x, y := view.transform(visual, pane)
		p.Fill(ui.Rect{X: x, Y: y, W: float32(visual.Width) * scale, H: float32(visual.Height) * scale},
			ui.RGB(255, 255, 255), 0)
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
				ui.ImageOptions{Tint: ui.RGBA(255, 255, 255, opacity)})
		}
		if side == 3 {
			draw(0, 1)
			draw(1, .5)
		} else {
			draw(side, 1)
			if view.images[side].bitmap == nil {
				p.Text(pane.X+12, pane.Y+12, tr("noSidePreview"), 14, t.TextMuted)
			}
		}
		for i, region := range visual.Regions {
			b := region.Bounds
			r := ui.Rect{X: x + float32(b[0])*scale, Y: y + float32(b[1])*scale, W: float32(b[2]-b[0]) * scale, H: float32(b[3]-b[1]) * scale}
			color, width := ui.RGB(199, 53, 69), float32(1)
			if i == view.region {
				color, width = ui.RGB(38, 134, 168), 3
				p.Fill(r, ui.RGBA(38, 134, 168, 0.12), 0)
			}
			p.Stroke(r, color, 0, width)
		}
	})
}
