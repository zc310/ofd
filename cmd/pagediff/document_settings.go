//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/yldm-tech/mygo-kubai-icons/kubai"
	"github.com/zc310/ofd/pkg/compare"
)

func documentOptionsSummary(options documentComparisonOptions) string {
	options = options.defaults()
	scope := tr("documentAll")
	switch options.mode {
	case "ranges":
		before, after := options.pages[0], options.pages[1]
		if before == "" {
			before = tr("allPages")
		}
		if after == "" {
			after = tr("allPages")
		}
		scope = before + " ↔ " + after
	case "pairs":
		scope = tr("documentPairs") + " " + options.pairs
	}
	return fmt.Sprintf("%s · %g DPI", scope, options.dpi)
}

func (w *window) drawDocumentSettingsButton(c *ui.Context, busy bool) {
	summary := documentOptionsSummary(w.session.documentOptions())
	button := w.headerAction(c, ui.Button(c, ""), kubai.Sliders(), tr("documentSettings"), busy, false, true).
		Size(34, 26).Padding(3, 8).
		Tooltip(tr("documentSettings") + "\n" + summary)
	if button.Clicked() {
		w.reviewHistory, w.historyOptionsMissing = false, false
		w.showDocumentSettings = true
		w.loadPagePreview()
	}
}

func (w *window) stopPagePreview() {
	if w.cancelPagePreview != nil {
		w.cancelPagePreview()
		w.cancelPagePreview = nil
	}
	w.pagePreviewLoading = false
}

func (w *window) loadPagePreview() {
	w.stopPagePreview()
	w.pagePreviewCounts, w.pagePreviewError = [2]int{}, nil
	if w.win == nil {
		return
	}
	paths, err := w.session.absolutePaths()
	if err != nil {
		w.pagePreviewError = err
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelPagePreview, w.pagePreviewLoading = cancel, true
	w.pagePreviewJobs++
	go func() {
		var counts [2]int
		var readErr error
		for i, path := range paths {
			counts[i], readErr = compare.DocumentPageCount(ctx, path)
			if readErr != nil {
				break
			}
		}
		mygo.RunOnMain(func() {
			w.pagePreviewJobs--
			if ctx.Err() != nil {
				if w.closing && w.cancel == nil && w.pagePreviewJobs == 0 {
					w.win.Close()
				}
				return
			}
			cancel()
			w.cancelPagePreview = nil
			w.pagePreviewLoading = false
			w.pagePreviewCounts, w.pagePreviewError = counts, readErr
			w.win.Invalidate()
		})
	}()
}

func (w *window) drawDocumentSettings(c *ui.Context) {
	wasOpen := w.showDocumentSettings
	ui.Modal(c, &w.showDocumentSettings, func() {
		options := w.session.documentOptions()
		busy := w.cancel != nil || w.dialog
		ui.Text(c, tr("documentSettings")).FontSize(22).Bold()
		ui.Scroll(c).Shrink(1).MinHeight(0).Gap(10).Children(func() {
			if w.reviewHistory {
				w.drawHistoryReview(c)
			}
			ui.Text(c, tr("documentSettingsHelp")).Wrap().TextColor(c.Theme().TextMuted)
			mode := 0
			switch options.mode {
			case "ranges":
				mode = 1
			case "pairs":
				mode = 2
			}
			if ui.Segmented(c, &mode, tr("documentAll"), tr("documentRanges"), tr("documentPairs")).
				Label(tr("documentSelectionMode")).Disabled(busy).Changed() {
				options.mode = []string{"all", "ranges", "pairs"}[mode]
				if mode == 2 && options.pairs == "" {
					options.pairs = "1:1"
				}
				w.editDocumentSettings(options)
			}
			switch options.mode {
			case "ranges":
				for i, label := range []string{"documentBeforePages", "documentAfterPages"} {
					row := ui.Row(c).Key(i).Gap(8).AlignItems(ui.Center)
					draft := ui.Local(row, "range", func() string { return options.pages[i] })
					previous := ui.Local(row, "previous", func() string { return options.pages[i] })
					if *previous != options.pages[i] {
						*draft, *previous = options.pages[i], options.pages[i]
					}
					row.Children(func() {
						ui.Text(c, tr(label)).Width(100)
						if ui.TextInput(c, draft).Label(tr(label)).
							Placeholder(tr("documentRangePlaceholder")).Grow(1).Disabled(busy).Changed() {
							options.pages[i], *previous = *draft, *draft
							w.editDocumentSettings(options)
						}
					})
				}
			case "pairs":
				w.drawDocumentPairRows(c, options, busy)
			}
			dpi := options.dpi
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("renderDPI")).Width(100)
				if ui.NumberInput(c, &dpi, 10, 300, 1).Width(150).Label(tr("renderDPI")).Disabled(busy).Changed() {
					options.dpi = dpi
					w.editDocumentSettings(options)
				}
				ui.Text(c, tr("documentDPIHelp")).FontSize(12).Wrap().Grow(1).TextColor(c.Theme().TextMuted)
			})
			current := w.session.documentOptions()
			settings, err := current.settings()
			if err != nil {
				ui.Text(c, displayError(err)).Wrap().TextColor(c.Theme().Danger)
			} else {
				w.drawDocumentPairPreview(c, settings)
			}
			if current.mode != "all" {
				ui.Text(c, tr("documentSelectionNote")).Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
			}
			ui.Text(c, tr("documentInputLimitNote")).Wrap().FontSize(12).TextColor(c.Theme().TextMuted)
		})
		w.drawSettingsActions(c)
	}).Width(660).MaxHeightPercent(90)
	if wasOpen && !w.showDocumentSettings {
		w.stopPagePreview()
		w.reviewHistory, w.historyOptionsMissing = false, false
	}
}

func (w *window) editDocumentSettings(options documentComparisonOptions) {
	if err := w.session.editDocumentOptions(options); errors.Is(err, errBusy) {
		return
	}
	w.inputsReady()
}

type documentPairDraft struct{ before, after string }

func (w *window) drawDocumentPairRows(c *ui.Context, options documentComparisonOptions, busy bool) {
	container := ui.Column(c.Key("document-page-pairs")).Gap(6)
	previous := ui.Local(container, "previous", func() string { return "" })
	rows := ui.Local(container, "rows", func() []documentPairDraft { return nil })
	if *previous != options.pairs {
		*rows = nil
		for part := range strings.SplitSeq(options.pairs, ",") {
			before, after, _ := strings.Cut(part, ":")
			*rows = append(*rows, documentPairDraft{before, after})
		}
		*previous = options.pairs
	}
	save := func() {
		parts := make([]string, len(*rows))
		for i, row := range *rows {
			parts[i] = row.before + ":" + row.after
		}
		options.pairs = strings.Join(parts, ",")
		*previous = options.pairs
		w.editDocumentSettings(options)
	}
	container.Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, tr("baselinePage")).Width(150)
			ui.Text(c, tr("targetPage")).Width(150)
		})
		remove := -1
		ui.Scroll(c).Height(110).Children(func() {
			for i := range *rows {
				ui.Row(c).Key(i).Gap(8).AlignItems(ui.Center).Children(func() {
					before := ui.TextInput(c, &(*rows)[i].before).Width(150).
						Label(tr("documentPairBefore", "row", i+1)).Disabled(busy)
					after := ui.TextInput(c, &(*rows)[i].after).Width(150).
						Label(tr("documentPairAfter", "row", i+1)).Disabled(busy)
					if before.Changed() || after.Changed() {
						save()
					}
					if ui.Button(c, tr("delete")).Label(tr("documentPairDelete", "row", i+1)).
						Disabled(busy || len(*rows) == 1).Clicked() {
						remove = i
					}
				})
			}
		})
		if remove >= 0 {
			*rows = append((*rows)[:remove], (*rows)[remove+1:]...)
			save()
		}
		if ui.Button(c, tr("documentAddPair")).Disabled(busy || len(*rows) >= 10000).Clicked() {
			*rows = append(*rows, documentPairDraft{})
			save()
		}
	})
}

func (w *window) drawDocumentPairPreview(c *ui.Context, settings compare.DocumentPairOptions) {
	ui.Divider(c)
	if w.pagePreviewLoading {
		ui.Text(c, tr("documentReadingPages"))
		return
	}
	if w.pagePreviewError != nil {
		ui.Text(c, displayError(w.pagePreviewError)).Wrap().TextColor(c.Theme().Danger)
		return
	}
	if w.pagePreviewCounts[0] == 0 || w.pagePreviewCounts[1] == 0 {
		ui.Text(c, tr("documentPreviewPending")).Wrap()
		return
	}
	plan, err := compare.PlanDocumentPages(w.pagePreviewCounts, settings.PageSelection)
	if err != nil {
		ui.Text(c, displayError(err)).Wrap().TextColor(c.Theme().Danger)
		return
	}
	ui.Text(c, tr("documentPlanCount", "count", len(plan.Pairs), "before", plan.Selected[0], "after", plan.Selected[1])).Bold().Wrap()
	ui.Text(c, tr("documentPairPreview")).FontSize(12).TextColor(c.Theme().TextMuted)
	labels := make([]string, 0, min(len(plan.Pairs), 8))
	for _, pair := range plan.Pairs[:min(len(plan.Pairs), 8)] {
		label := func(number int) string {
			if number == 0 {
				return "—"
			}
			return strconv.Itoa(number)
		}
		labels = append(labels, label(pair.Before)+" ↔ "+label(pair.After))
	}
	ui.Text(c, strings.Join(labels, "　")).Wrap()
	if len(plan.Pairs) > 8 {
		ui.Text(c, tr("documentPreviewMore", "count", len(plan.Pairs)-8)).FontSize(12)
	}
	if plan.Selected[0] != plan.Selected[1] {
		ui.Text(c, tr("documentUnpairedNote")).Wrap().FontSize(12)
	}
}
