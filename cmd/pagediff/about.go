//go:build (linux && !android) || darwin || windows

package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/version"
)

func (w *window) about() {
	w.showAbout = true
}

func (w *window) drawAbout(c *ui.Context) {
	const projectURL = "https://github.com/zc310/ofd"
	ui.Modal(c, &w.showAbout, func() {
		ui.Scroll(c).Shrink(1).Gap(12).Children(func() {
			ui.Image(c, w.icon).Size(64, 64).AlignSelf(ui.Center)
			ui.Text(c, tr("aboutTitle")).FontSize(22).Bold()
			ui.Text(c, tr("version", "version", version.Version)).TextColor(c.Theme().TextMuted)
			ui.Text(c, tr("aboutDescription")).Wrap()
			ui.Divider(c)
			ui.Text(c, tr("projectURL"))
			ui.Link(c, projectURL, projectURL)
			ui.Row(c).Gap(6).Children(func() {
				ui.Text(c, tr("desktopUI"))
				ui.Link(c, "MyGo", "https://github.com/egoist/mygo")
			})
			ui.Text(c, tr("license"))
		})
		ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
			if ui.Button(c, tr("close")).Clicked() {
				w.showAbout = false
			}
		})
	}).Width(520)
}
