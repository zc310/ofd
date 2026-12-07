//go:build (linux && !android) || darwin || windows

package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/version"
)

func (w *window) about() {
	w.showAbout.Set(true)
}

func (w *window) drawAbout() {
	const projectURL = "https://github.com/zc310/ofd"
	ui.Dialog(w.showAbout, func(panel ui.Element) {
		panel.Style(s.Width(520))
		ui.ScrollView().Style(s.Shrink(1), s.Gap(12)).Children(func() {
			ui.Image(w.icon).Style(s.Width(64), s.Height(64), s.AlignSelf(s.Center))
			ui.Text(tr("aboutTitle")).Style(s.FontSize(22), s.FontWeight(s.Bold))
			ui.Text(tr("version", "version", version.Version)).Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("aboutDescription"))
			ui.Divider()
			ui.Text(tr("projectURL"))
			ui.Link(projectURL, projectURL)
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Text(tr("desktopUI"))
				ui.Link("MyGo", "https://github.com/egoist/mygo")
			})
			ui.Text(tr("license"))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Button(tr("close")).OnClick(func() {
				w.showAbout.Set(false)
			})
		})
	})
}
