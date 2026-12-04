//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/ui"
	"github.com/yldm-tech/mygo-kubai-icons/kubai"
)

func (w *window) history() {
	var err error
	w.historyEntries, err = loadHistory()
	w.stopPagePreview()
	w.showDocumentSettings, w.showHistorySettings, w.reviewHistory = false, false, false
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
				ui.Column(c.Key(fmt.Sprintf("%#v", entry.identity()))).FillWidth().
					Padding(14, 16).Gap(10).Radius(8).Background(theme.Surface).Border(1, theme.Border).Children(func() {
					ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, entry.Time.Local().Format("2006-01-02 15:04")).TextColor(theme.TextMuted)
						ui.Row(c).Grow(1)
						busy := w.cancel != nil || w.dialog
						if entry.Options != nil {
							if ui.PrimaryButton(c, tr("compareAgain")).Label(tr("historyRepeat")).Disabled(busy).Clicked() {
								w.openHistory(entry, false)
							}
						}
						action := tr("historyAdjust")
						if entry.Options == nil {
							action = tr("historyReview")
						}
						if ui.Button(c, action).Disabled(busy).Clicked() {
							w.openHistory(entry, true)
						}
						if ui.Button(c, tr("delete")).Disabled(busy).Clicked() {
							entries, err := removeHistory(entry)
							if err != nil {
								w.historyStatus = failure("deleteHistory", err)
							} else {
								w.historyEntries = entries
								w.historyStatus = nil
							}
						}
					})
					ui.Text(c, entry.summary()).Wrap().TextColor(theme.TextMuted)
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

func (w *window) openHistory(entry historyEntry, adjust bool) {
	if w.cancel != nil || w.dialog {
		return
	}
	if err := w.session.restoreHistory(entry); err != nil {
		w.historyStatus = failure("openHistoryFiles", err)
		return
	}
	w.stopPagePreview()
	w.pagePreviewCounts = [2]int{}
	w.showHistory, w.backendNotice = false, nil
	w.inputsReady()
	w.historyOptionsMissing = entry.Options == nil
	w.reviewHistory = adjust || w.historyOptionsMissing
	if !w.reviewHistory {
		w.start()
		return
	}
	if documentInputs(entry.Paths) {
		w.showDocumentSettings = true
		w.loadPagePreview()
	} else {
		w.showHistorySettings = true
	}
}

func (w *window) drawHistoryReview(c *ui.Context) {
	if w.historyOptionsMissing {
		ui.Text(c, tr("historyLegacyNote")).Wrap().TextColor(c.Theme().TextMuted)
	}
	names := w.session.Names()
	if !standaloneInputs(names) {
		backend := w.session.PDFBackend()
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			ui.Text(c, tr("pdfBackend"))
			if ui.Select(c, &backend, []string{"poppler", "pdfium"}).Label(tr("pdfBackend")).Changed() {
				if err := w.session.setPDFBackend(backend); err != nil {
					w.status = errorMessage(err)
				} else {
					w.inputsReady()
				}
			}
		})
	}
}

func (w *window) drawHistorySettings(c *ui.Context) {
	wasOpen := w.showHistorySettings
	ui.Modal(c, &w.showHistorySettings, func() {
		ui.Text(c, tr("documentSettings")).FontSize(22).Bold()
		ui.Scroll(c).Shrink(1).MinHeight(0).Gap(12).Children(func() {
			w.drawHistoryReview(c)
			names := w.session.Names()
			switch {
			case mixedImageInputs(names):
				w.drawImageDocumentOptions(c, false)
			case textFileName(names[0]) || textFileName(names[1]):
				w.drawTextEncodingOptions(c, false)
			default:
				ui.Text(c, tr("imageComparisonNote")).Wrap()
			}
		})
		w.drawSettingsActions(c)
	}).Width(660).MaxHeightPercent(90)
	if wasOpen && !w.showHistorySettings {
		w.reviewHistory, w.historyOptionsMissing = false, false
	}
}

func (w *window) drawSettingsActions(c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
		if ui.Button(c, tr("close")).Clicked() {
			w.showDocumentSettings, w.showHistorySettings = false, false
		}
		if w.reviewHistory && ui.PrimaryButton(c, tr("compare")).Disabled(w.cancel != nil || w.dialog).Clicked() {
			w.showDocumentSettings, w.showHistorySettings = false, false
			w.reviewHistory, w.historyOptionsMissing = false, false
			w.start()
		}
	})
}
