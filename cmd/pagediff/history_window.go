//go:build (linux && !android) || darwin || windows

package main

import (
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/yldm-tech/mygo-kubai-icons/kubai"
)

func (w *window) history() {
	var err error
	w.historyEntries, err = loadHistory()
	w.historyStatus = nil
	if err != nil {
		w.historyStatus = failure("loadHistory", err)
	}
	w.showHistory = true
}

func (w *window) drawHistory(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		w.showHistory = false
	}
	theme := c.Theme()
	ui.Column(c).Fill().Padding(0, 24, 18, 24).Gap(12).Children(func() {
		bar := c.TitleBar()
		ui.Row(c).FillWidth().MinHeight(max(bar.Height, 32)).Padding(18, max(0, bar.Right-24), 0, max(0, bar.Left-24)).
			AlignItems(ui.Center).Gap(12).DragWindow().Children(func() {
			w.drawWindowIcon(c)
			if iconButton(c, ui.Button(c, ""), kubai.ArrowLeft(), tr("backToComparison"), false).Clicked() {
				w.showHistory = false
			}
			ui.Text(c, tr("comparisonHistory")).FontSize(22).Bold()
			ui.Row(c).Grow(1)
			ui.Text(c, tr("historyCount", "count", len(w.historyEntries))).TextColor(theme.TextMuted)
		})
		ui.Text(c, tr("historyDescription")).Wrap().TextColor(theme.TextMuted)
		ui.Divider(c)
		if w.historyStatus != nil {
			ui.Text(c, w.historyStatus()).Wrap()
		}
		if len(w.historyEntries) == 0 && w.historyStatus == nil {
			ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
				ui.Text(c, tr("noHistory")).FontSize(18).Bold()
				ui.Text(c, tr("noHistoryDescription")).TextColor(theme.TextMuted)
			})
		}
		if len(w.historyEntries) == 0 {
			return
		}
		ui.Scroll(c).Grow(1).Gap(12).Children(func() {
			for _, entry := range w.historyEntries {
				ui.Column(c.Key(entry.Paths[0]+"\x00"+entry.Paths[1])).FillWidth().
					Padding(14, 16).Gap(10).Radius(8).Background(theme.Surface).Border(1, theme.Border).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, entry.Time.Local().Format("2006-01-02 15:04")).TextColor(theme.TextMuted)
						ui.Row(c).Grow(1)
						if ui.PrimaryButton(c, tr("compareAgain")).Disabled(w.cancel != nil || w.dialog).Clicked() {
							if err := w.session.setFiles(0, entry.Paths[:]); err != nil {
								w.historyStatus = failure("openHistoryFiles", err)
							} else {
								w.showHistory = false
								w.start()
							}
						}
						if ui.Button(c, tr("delete")).Clicked() {
							entries, err := removeHistory(entry.Paths)
							if err != nil {
								w.historyStatus = failure("deleteHistory", err)
							} else {
								w.historyEntries = entries
								w.historyStatus = nil
							}
						}
					})
					for i, role := range []string{tr("baseline"), tr("target")} {
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Text(c, role).Width(90).Shrink(0).TextColor(theme.TextMuted)
							ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
								ui.Text(c, filepath.Base(entry.Paths[i])).Bold().Wrap()
								ui.Text(c, entry.Paths[i]).FontSize(12).Wrap().TextColor(theme.TextMuted)
							})
						})
					}
				})
			}
		})
	})
}
