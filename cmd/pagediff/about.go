//go:build (linux && !android) || darwin || windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/internal/version"
)

func (w *window) about() {
	if w.aboutWindow == nil {
		const projectURL = "https://github.com/zc310/ofd"
		w.aboutWindow = mygo.NewWindow(mygo.WindowOptions{
			Parent: w.win, Title: tr("aboutTitle"), Width: 520, Height: 440,
			Content: ui.View(func(c *ui.Context) {
				if c.Shortcut(0, ui.KeyEscape) {
					w.aboutWindow.Close()
					return
				}
				ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
					ui.Image(c, w.icon).Size(64, 64).AlignSelf(ui.Center)
					ui.Text(c, "PageDiff").FontSize(22).Bold()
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
					ui.Spacer(c)
					ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
						if ui.Button(c, tr("close")).Clicked() {
							w.aboutWindow.Close()
						}
					})
				})
			}),
		})
		if err := w.aboutWindow.SetIcon(w.iconPNG); err != nil {
			w.status = failure("setIcon", err)
			w.win.Invalidate()
		}
		w.aboutWindow.OnClosed(func() { w.aboutWindow = nil })
	}
	w.aboutWindow.Show()
	w.aboutWindow.Focus()
}
