//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Cyenoch/mygoicons/lucide"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

func (w *window) drawDocumentSettingsButton() {
	regions := w.session.regionOptions()
	summary := tr("regionDisplaySettings", "pixels", regions.minPixels, "density", fmt.Sprintf("%g%%", regions.minDensity*100))
	if documentInputs(w.session.Names()) {
		summary = documentOptionsSummary(w.session.documentOptions()) + "\n" + summary
	}
	button := w.headerAction(ui.Button(""), lucide.SlidersHorizontal(), tr("documentSettings"),
		w.busyBinding(), false, true).
		Style(s.Width(34), s.Height(26), s.Padding(3, 8)).
		Tooltip(tr("documentSettings") + "\n" + summary)
	button.OnClick(func() {
		w.reviewHistory, w.historyOptionsMissing = false, false
		if documentInputs(w.session.Names()) {
			w.showDocumentSettings.Set(true)
			w.loadPagePreview()
		} else {
			w.showHistorySettings.Set(true)
		}
	})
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
		w.changed()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelPagePreview, w.pagePreviewLoading = cancel, true
	w.pagePreviewJobs++
	w.changed()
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
			w.changed()
		})
	}()
}

func (w *window) drawDocumentSettings() {
	// 关闭后释放预览任务和审阅标记。
	ui.Watch(w.showDocumentSettings.Get, func(open, was bool) {
		if was && !open {
			w.stopPagePreview()
			w.reviewHistory, w.historyOptionsMissing = false, false
		}
	})
	ui.Dialog(w.showDocumentSettings, func(panel ui.Element) {
		panel.Style(s.Width(660), s.MaxHeight(s.Percent(90)))
		options := w.session.documentOptions()
		ui.Text(tr("documentSettings")).Style(s.FontSize(22), s.FontWeight(s.Bold))
		ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0), s.Gap(10)).Children(func() {
			ui.Show(func() bool { w.rev.Get(); return w.reviewHistory }, func() {
				w.drawHistoryReview()
			})
			ui.Text(tr("documentSettingsHelp")).Style(s.TextColor(s.Palette.TextMuted))
			modeValue := 0
			switch options.mode {
			case "ranges":
				modeValue = 1
			case "pairs":
				modeValue = 2
			}
			mode := ui.NewSignal(modeValue)
			ui.Segmented(mode, tr("documentAll"), tr("documentRanges"), tr("documentPairs")).
				Label(tr("documentSelectionMode")).Disabled(w.busyBinding()).OnChange(func() {
				options.mode = []string{"all", "ranges", "pairs"}[mode.Peek()]
				if mode.Peek() == 2 && options.pairs == "" {
					options.pairs = "1:1"
				}
				w.editDocumentSettings(options)
			})
			ui.DynamicOn(mode.Get, func(mode int) {
				switch mode {
				case 1:
					for i, label := range []string{"documentBeforePages", "documentAfterPages"} {
						ui.Row().Key(i).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(tr(label)).Style(s.Width(100))
							draft := ui.NewSignal(options.pages[i])
							ui.TextInput(draft).
								Placeholder(tr("documentRangePlaceholder")).Label(tr(label)).
								Style(s.Grow(1)).Disabled(w.busyBinding()).OnChange(func() {
								options.pages[i] = draft.Peek()
								w.editDocumentSettings(options)
							})
						})
					}
				case 2:
					w.drawDocumentPairRows(options)
				}
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(tr("renderDPI")).Style(s.Width(100))
				dpi := ui.NewSignal(options.dpi)
				ui.NumberInput(dpi, 10, 300, 1).Style(s.Width(150)).Label(tr("renderDPI")).
					Disabled(w.busyBinding()).OnChange(func() {
					options.dpi = dpi.Peek()
					w.editDocumentSettings(options)
				})
				ui.Text(tr("documentDPIHelp")).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.TextMuted))
			})
			ui.Dynamic(func() {
				w.rev.Get()
				current := w.session.documentOptions()
				settings, err := current.settings()
				if err != nil {
					ui.Text(displayError(err)).Style(s.TextColor(s.Palette.Danger))
				} else {
					w.drawDocumentPairPreview(settings)
				}
				if current.mode != "all" {
					ui.Text(tr("documentSelectionNote")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
			})
			ui.Text(tr("documentInputLimitNote")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			w.drawRegionOptions()
		})
		w.drawSettingsActions()
	})
}

func (w *window) editDocumentSettings(options documentComparisonOptions) {
	if err := w.session.editDocumentOptions(options); errors.Is(err, errBusy) {
		return
	}
	w.inputsReady()
}

type documentPairDraft struct{ before, after string }

func (w *window) drawDocumentPairRows(options documentComparisonOptions) {
	rows := make([]documentPairDraft, 0, 4)
	for part := range strings.SplitSeq(options.pairs, ",") {
		before, after, _ := strings.Cut(part, ":")
		rows = append(rows, documentPairDraft{before, after})
	}
	if len(rows) == 0 {
		rows = append(rows, documentPairDraft{})
	}
	rowRev := ui.NewSignal(uint64(0))
	save := func() {
		parts := make([]string, len(rows))
		for i, row := range rows {
			parts[i] = row.before + ":" + row.after
		}
		options.pairs = strings.Join(parts, ",")
		w.editDocumentSettings(options)
	}
	ui.Column().Key("document-page-pairs").Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(tr("baselinePage")).Style(s.Width(150))
			ui.Text(tr("targetPage")).Style(s.Width(150))
		})
		ui.ScrollView().Style(s.Height(110)).Children(func() {
			ui.Dynamic(func() {
				rowRev.Get()
				for i := range rows {
					ui.Row().Key(i).Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						before := ui.NewSignal(rows[i].before)
						ui.TextInput(before).Style(s.Width(150)).
							Label(tr("documentPairBefore", "row", i+1)).Disabled(w.busyBinding()).
							OnChange(func() {
								rows[i].before = before.Peek()
								save()
							})
						after := ui.NewSignal(rows[i].after)
						ui.TextInput(after).Style(s.Width(150)).
							Label(tr("documentPairAfter", "row", i+1)).Disabled(w.busyBinding()).
							OnChange(func() {
								rows[i].after = after.Peek()
								save()
							})
						ui.Button(tr("delete")).Label(tr("documentPairDelete", "row", i+1)).
							Disabled(busyOr(w.busy(), len(rows) == 1)).OnClick(func() {
							rows = append(rows[:i], rows[i+1:]...)
							rowRev.Update(func(n uint64) uint64 { return n + 1 })
							save()
						})
					})
				}
			})
		})
		ui.Button(tr("documentAddPair")).Disabled(busyOr(w.busy(), len(rows) >= 10000)).OnClick(func() {
			rows = append(rows, documentPairDraft{})
			rowRev.Update(func(n uint64) uint64 { return n + 1 })
			save()
		})
	})
}

// busyOr 组合忙碌状态与固定条件。
func busyOr(busy, other bool) func() bool {
	return func() bool { return busy || other }
}

func (w *window) drawDocumentPairPreview(settings compare.DocumentPairOptions) {
	ui.Divider()
	if w.pagePreviewLoading {
		ui.Text(tr("documentReadingPages"))
		return
	}
	if w.pagePreviewError != nil {
		ui.Text(displayError(w.pagePreviewError)).Style(s.TextColor(s.Palette.Danger))
		return
	}
	if w.pagePreviewCounts[0] == 0 || w.pagePreviewCounts[1] == 0 {
		ui.Text(tr("documentPreviewPending"))
		return
	}
	plan, err := compare.PlanDocumentPages(w.pagePreviewCounts, settings.PageSelection)
	if err != nil {
		ui.Text(displayError(err)).Style(s.TextColor(s.Palette.Danger))
		return
	}
	ui.Text(tr("documentPlanCount", "count", len(plan.Pairs), "before", plan.Selected[0], "after", plan.Selected[1])).Style(s.FontWeight(s.Bold))
	ui.Text(tr("documentPairPreview")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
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
	ui.Text(strings.Join(labels, "　"))
	if len(plan.Pairs) > 8 {
		ui.Text(tr("documentPreviewMore", "count", len(plan.Pairs)-8)).Style(s.FontSize(12))
	}
	if plan.Selected[0] != plan.Selected[1] {
		ui.Text(tr("documentUnpairedNote")).Style(s.FontSize(12))
	}
}
