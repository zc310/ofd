//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"path/filepath"

	"github.com/Cyenoch/mygoicons/lucide"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) history() {
	var err error
	w.historyEntries, err = loadHistory()
	w.stopPagePreview()
	w.showDocumentSettings.Set(false)
	w.showHistorySettings.Set(false)
	w.reviewHistory = false
	w.historyStatus = nil
	if err != nil {
		w.historyStatus = failure("loadHistory", err)
	}
	w.showHistory.Set(true)
	w.changed()
}

func (w *window) drawHistory() {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, func() {
		w.showHistory.Set(false)
	})

	ui.Dynamic(func() {
		w.rev.Get()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 24, 18, 24), s.Gap(12)).Children(func() {
			bar := c.TitleBar()
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return max(bar.Get().Height, 32) }),
				s.Padding(func() s.Edges {
					b := bar.Get()
					return s.Edges{Top: 18, Right: max(0, b.Right-24), Left: max(0, b.Left-24)}
				}), s.Align(s.Center), s.Gap(12)).DragWindow().Children(func() {
				w.drawWindowIcon()
				iconButton(ui.Button(""), lucide.ArrowLeft(), tr("backToComparison"), false).OnClick(func() {
					w.showHistory.Set(false)
				})
				ui.Text(tr("comparisonHistory")).Style(s.FontSize(22), s.FontWeight(s.Bold))
				ui.Row().Style(s.Grow(1))
				ui.Text(tr("historyCount", "count", len(w.historyEntries))).Style(s.TextColor(s.Palette.TextMuted))
			})
			ui.Text(tr("historyDescription")).Style(s.TextColor(s.Palette.TextMuted))
			ui.Divider()
			if w.historyStatus != nil {
				ui.Text(w.historyStatus())
			}
			if len(w.historyEntries) == 0 && w.historyStatus == nil {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
					ui.Text(tr("noHistory")).Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text(tr("noHistoryDescription")).Style(s.TextColor(s.Palette.TextMuted))
				})
			}
			if len(w.historyEntries) == 0 {
				return
			}
			ui.ScrollView().Style(s.Grow(1), s.Gap(12)).Children(func() {
				for _, entry := range w.historyEntries {
					ui.Column().Key(fmt.Sprintf("%#v", entry.identity())).Style(s.Width(s.Fill), s.Padding(14, 16), s.Gap(10), s.Radius(8), s.Background(s.Palette.
						Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
						Border)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(entry.Time.Local().Format("2006-01-02 15:04")).Style(s.TextColor(s.Palette.TextMuted))
							ui.Row().Style(s.Grow(1))
							busy := w.busy()
							if entry.Options != nil {
								ui.PrimaryButton(tr("compareAgain")).Label(tr("historyRepeat")).Disabled(busy).OnClick(func() {
									w.openHistory(entry, false)
								})
							}
							action := tr("historyAdjust")
							if entry.Options == nil {
								action = tr("historyReview")
							}
							ui.Button(action).Disabled(busy).OnClick(func() {
								w.openHistory(entry, true)
							})
							ui.Button(tr("delete")).Disabled(busy).OnClick(func() {
								entries, err := removeHistory(entry)
								if err != nil {
									w.historyStatus = failure("deleteHistory", err)
								} else {
									w.historyEntries = entries
									w.historyStatus = nil
								}
								w.changed()
							})
						})
						ui.Text(entry.summary()).Style(s.TextColor(s.Palette.TextMuted))
						for i, role := range []string{tr("baseline"), tr("target")} {
							ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
								ui.Text(role).Style(s.Width(90), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Text(filepath.Base(entry.Paths[i])).Style(s.FontWeight(s.Bold))
									ui.Text(entry.Paths[i]).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								})
							})
						}
					})
				}
			})
		})
	})
}

func (w *window) openHistory(entry historyEntry, adjust bool) {
	if w.busy() {
		return
	}
	if err := w.session.restoreHistory(entry); err != nil {
		w.historyStatus = failure("openHistoryFiles", err)
		w.changed()
		return
	}
	w.stopPagePreview()
	w.pagePreviewCounts = [2]int{}
	w.showHistory.Set(false)
	w.backendNotice = nil
	w.inputsReady()
	w.historyOptionsMissing = entry.Options == nil
	w.reviewHistory = adjust || w.historyOptionsMissing
	if !w.reviewHistory {
		w.start()
		return
	}
	if documentInputs(entry.Paths) {
		w.showDocumentSettings.Set(true)
		w.loadPagePreview()
	} else {
		w.showHistorySettings.Set(true)
	}
	w.changed()
}

func (w *window) drawHistoryReview() {
	ui.Show(func() bool { w.rev.Get(); return w.historyOptionsMissing }, func() {
		ui.Text(tr("historyLegacyNote")).Style(s.TextColor(s.Palette.TextMuted))
	})
	names := w.session.Names()
	if standaloneInputs(names) {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Text(tr("pdfBackend"))
		backend := ui.NewSignal(w.session.PDFBackend())
		ui.Select(backend, []string{"poppler", "pdfium"}).Label(tr("pdfBackend")).OnChange(func() {
			if err := w.session.setPDFBackend(backend.Peek()); err != nil {
				w.setStatus(errorMessage(err))
			} else {
				w.inputsReady()
			}
		})
	})
}

func (w *window) drawHistorySettings() {
	ui.Watch(w.showHistorySettings.Get, func(open, was bool) {
		if was && !open {
			w.reviewHistory, w.historyOptionsMissing = false, false
		}
	})
	ui.Dialog(w.showHistorySettings, func(panel ui.Element) {
		panel.Style(s.Width(660), s.MaxHeight(s.Percent(90)))
		ui.Text(tr("documentSettings")).Style(s.FontSize(22), s.FontWeight(s.Bold))
		ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0), s.Gap(12)).Children(func() {
			w.drawHistoryReview()
			names := w.session.Names()
			switch {
			case mixedImageInputs(names):
				w.drawImageDocumentOptions()
			case textFileName(names[0]) || textFileName(names[1]):
				w.drawTextEncodingOptions()
			default:
				ui.Text(tr("imageComparisonNote"))
			}
			if visualInputs(names) {
				w.drawRegionOptions()
			}
		})
		w.drawSettingsActions()
	})
}

func (w *window) drawSettingsActions() {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
		ui.Button(tr("close")).OnClick(func() {
			w.showDocumentSettings.Set(false)
			w.showHistorySettings.Set(false)
		})
		ui.Show(func() bool { w.rev.Get(); return w.reviewHistory }, func() {
			ui.PrimaryButton(tr("compare")).Disabled(w.busyBinding()).OnClick(func() {
				w.showDocumentSettings.Set(false)
				w.showHistorySettings.Set(false)
				w.reviewHistory, w.historyOptionsMissing = false, false
				w.start()
			})
		})
	})
}
