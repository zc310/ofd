//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/ncruces/zenity"
	"github.com/yldm-tech/mygo-kubai-icons/kubai"
	"github.com/zc310/ofd/pkg/compare"
)

// 窗口状态在主线程更新，耗时的比较和保存使用独立协程。
type window struct {
	session               Desktop
	win                   *mygo.Window
	showAbout             bool
	showHistory           bool
	historyEntries        []historyEntry
	historyStatus         message
	showHistorySettings   bool
	reviewHistory         bool
	historyOptionsMissing bool
	icon                  *ui.SVG
	iconPNG               []byte
	openWindowMenu        func(bounds ui.Rect, keyboard bool)
	showDocumentSettings  bool
	pagePreviewCounts     [2]int
	pagePreviewError      error
	pagePreviewLoading    bool
	pagePreviewJobs       int
	cancelPagePreview     context.CancelFunc
	review                nativeReport
	reportID              uint64
	cancel                context.CancelFunc
	cancelPick            context.CancelFunc
	dialog, closing       bool
	status                message
	backendNotice         message
}

func launch(paths []string, options compare.DocumentPairOptions) error {
	icon, iconPNG, err := loadAppIcon()
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadIcon"), err)
	}
	w := &window{icon: icon, iconPNG: iconPNG, status: msg("welcome")}
	if err := w.session.setImageDocumentOptions(options.DocumentPage, options.DPI); err != nil {
		return err
	}
	if err := w.session.setTextEncodings(options.TextEncodings); err != nil {
		return err
	}
	if err := w.session.setTextComparisonOptions(options.TextMode, options.TextPages); err != nil {
		return err
	}
	if err := w.session.setDocumentOptions(options); err != nil {
		return err
	}
	if len(paths) > 0 {
		if err := w.session.setFiles(0, paths); err != nil {
			return err
		}
		w.inputsReady()
	}
	mygo.App.SetName("zc310.PageDiff")
	return runDesktop(func() {
		w.detectPDFBackend()
		w.win = mygo.NewWindow(mygo.WindowOptions{Title: tr("appTitle"), Width: 840, Height: 870, MinWidth: 780, MinHeight: 480, StateKey: "pagediff-main", TitleBarStyle: mygo.TitleBarHidden, Content: ui.View(w.draw)})
		w.openWindowMenu = func(bounds ui.Rect, keyboard bool) {
			win := w.win
			// 菜单可能运行原生事件循环，等本帧绘制结束后再交回主线程。
			go mygo.RunOnMain(func() { popupWindowMenu(win, bounds, keyboard) })
		}
		mygo.App.OnLocaleChanged(func(string) {
			w.win.SetTitle(tr("appTitle"))
		})
		if err := w.win.SetIcon(w.iconPNG); err != nil {
			w.status = failure("setIcon", err)
		}
		w.win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if w.cancel != nil || w.dialog {
				return
			}
			slot := 0
			if w.session.Names()[0] != "" {
				slot = 1
			}
			w.selectFiles(slot, e.Paths)
			w.win.Invalidate()
		})
		w.win.OnClose(func(e *mygo.CloseEvent) {
			if w.pagePreviewJobs > 0 {
				e.PreventDefault()
				w.closing = true
			}
			w.stopPagePreview()
			if w.cancelPick != nil {
				w.cancelPick()
			}
			if w.cancel != nil {
				e.PreventDefault()
				w.closing = true
				w.cancel()
			}
		})
		if len(paths) == 2 {
			w.start()
		}
	})
}

func iconButton(c *ui.Context, button ui.Element, icon *kubai.Icon, label string, disabled bool) ui.Element {
	return button.Label(label).Disabled(disabled).Children(func() {
		icon.View(c, kubai.Options{Size: 18, NoShadow: true, Still: true, Hovered: !disabled && button.Hovered()})
		ui.Text(c, label).SingleLine()
	})
}

func (w *window) headerAction(c *ui.Context, button ui.Element, icon *kubai.Icon, label string, disabled, primary bool, iconOnly ...bool) ui.Element {
	dark := c.Theme().Dark
	button = button.Label(label).Tooltip(label).Disabled(disabled).Padding(6, 10)
	if !primary {
		button.Background(reportHeaderSurface(dark)).Border(1, reportHeaderBorder(dark)).
			TextColor(reportHeaderText(dark))
	}
	color := reportHeaderText(dark)
	if primary {
		color = c.Theme().AccentText
	}
	return button.Children(func() {
		icon.View(c, kubai.Options{Size: 17, Color: color, NoShadow: true, Still: true, Hovered: !disabled && button.Hovered()})
		if len(iconOnly) == 0 || !iconOnly[0] {
			ui.Text(c, label).SingleLine()
		}
	})
}

func (w *window) fileChip(c *ui.Context, slot int, role, name string, busy bool, dark bool) {
	label := role + " · " + name
	button := ui.Button(c, "").Label(label).Disabled(busy).Grow(1).MinWidth(0).Padding(8, 12).
		Background(reportHeaderSurface(dark)).Border(1, reportHeaderBorder(dark)).
		TextColor(reportHeaderText(dark)).AlignItems(ui.Center)
	if button.Clicked() {
		w.pick(slot)
	}
	button.Children(func() {
		kubai.FolderOpen().View(c, kubai.Options{Size: 18, Color: reportHeaderText(dark), NoShadow: true, Still: true, Hovered: !busy && button.Hovered()})
		if compactReport(c) {
			ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().Tooltip(label)
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() {
			ui.Text(c, role).FontSize(11).TextColor(reportHeaderMuted(dark)).SingleLine()
			ui.Text(c, name).SingleLine()
		})
	})
}

func (w *window) draw(c *ui.Context) {
	ui.Themed(c, reportTheme(c.Theme().Dark)).Fill().Children(func() {
		w.drawContent(c)
		w.drawAbout(c)
		w.drawHistorySettings(c)
		w.drawDocumentSettings(c)
	})
}

func (w *window) drawContent(c *ui.Context) {
	names := w.session.Names()
	busy := w.cancel != nil || w.dialog
	if w.showHistory {
		w.drawHistory(c)
		return
	}
	theme := c.Theme()
	dark := theme.Dark
	compact := compactReport(c)
	padding, gap := float32(18), float32(10)
	if compact {
		padding, gap = 8, 4
	}
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(0, 0, padding, 0).Gap(gap).
			Background(reportHeader(dark)).Children(func() {
			bar := c.TitleBar()
			ui.Row(c).FillWidth().MinHeight(max(bar.Height, 32)).Padding(padding, max(16, bar.Right), 0, max(16, bar.Left)).
				AlignItems(ui.Center).Wrap().Gap(10).DragWindow().Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					w.drawWindowIcon(c)
					ui.Column(c).Gap(1).Children(func() {
						ui.Text(c, "PageDiff").FontSize(25).Bold().TextColor(reportHeaderText(dark))
						if !compact {
							ui.Text(c, tr("appTitle")).FontSize(12).TextColor(reportHeaderMuted(dark))
						}
					})
				})
				ui.Row(c).Grow(1)
				if !busy && w.headerAction(c, ui.Button(c, ""), kubai.FolderOpen(), tr("newComparison"), false, false, compact).Clicked() {
					w.newComparison()
				}
				if w.headerAction(c, ui.PrimaryButton(c, ""), kubai.RotateCw(), w.compareActionLabel(), busy || names[0] == "" || names[1] == "", true).Clicked() {
					w.start()
				}
				if w.cancel != nil && w.headerAction(c, ui.Button(c, ""), kubai.CircleX(), tr("cancelComparison"), false, false).Clicked() {
					w.cancel()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.FileDown(), tr("exportHTML"), busy || w.reportID == 0, false, compact).Clicked() {
					w.export()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.History(), tr("history"), busy, false, true).Clicked() {
					w.history()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.Info(), tr("about"), busy, false, true).Clicked() {
					w.about()
				}
			})
			ui.Row(c).FillWidth().Padding(0, 16).AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
				for i, role := range []string{tr("baseline"), tr("target")} {
					if i == 1 {
						ui.Column(c).AlignItems(ui.Center).Gap(2).Shrink(0).Children(func() {
							button := w.headerAction(c, ui.Button(c, ""), kubai.ArrowLeftRight(), tr("swap"), busy || names == [2]string{}, false, true)
							if documentInputs(names) {
								button.Size(34, 26).Padding(3, 8)
							}
							if button.Clicked() {
								if err := w.session.Swap(); err == nil {
									w.inputsReady()
								}
							}
							if documentInputs(names) {
								w.drawDocumentSettingsButton(c, busy)
							}
						})
					}
					name := names[i]
					if name == "" {
						name = tr("selectDocument")
					}
					w.fileChip(c, i, role, name, busy, dark)
				}
				if standaloneInputs(names) {
					return
				}
				ui.Column(c).Gap(1).Children(func() {
					if !compact {
						ui.Text(c, tr("pdfBackend")).FontSize(11).TextColor(reportHeaderMuted(dark))
					}
					selected := 0
					if w.session.PDFBackend() == "pdfium" {
						selected = 1
					}
					if ui.Segmented(c.Key("pdf-backend"), &selected, "Poppler", "PDFium").Label(tr("pdfBackend")).Disabled(busy).Changed() {
						if err := w.session.setPDFBackend([]string{"poppler", "pdfium"}[selected]); err != nil {
							w.status = errorMessage(err)
						} else {
							w.backendNotice = nil
							w.inputsReady()
						}
					}
				})
			})
			if mixedImageInputs(names) {
				w.drawImageDocumentOptions(c, busy)
			}
			if textFileName(names[0]) || textFileName(names[1]) {
				w.drawTextEncodingOptions(c, busy)
			}
			message := ""
			if w.status != nil {
				message = w.status()
			}
			if w.reportID != 0 && !w.session.reportMatchesInputs() {
				message = tr("previousResult", "message", message)
			}
			if w.backendNotice != nil && !standaloneInputs(names) {
				message = w.backendNotice() + " " + message
			}
			if documentInputs(names) {
				message += " · " + documentOptionsSummary(w.session.documentOptions())
			}
			status := ui.Text(c, message).Padding(0, 16).TextColor(reportHeaderMuted(dark))
			if compact {
				status.SingleLine().Tooltip(message)
			} else {
				status.Wrap()
			}
		})
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
			switch {
			case w.reportID != 0:
				w.review.draw(c)
			case busy:
				w.drawWaiting(c)
			default:
				w.drawWelcome(c)
			}
		})
	})
}

func (w *window) drawImageDocumentOptions(c *ui.Context, busy bool) {
	selected := w.session.imageDocumentOptions()
	page, dpi := float64(selected.page), selected.dpi
	ui.Row(c).FillWidth().Padding(0, 16).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, tr("documentPage")).FontSize(12).TextColor(reportHeaderMuted(c.Theme().Dark))
		pageInput := ui.NumberInput(c.Key("document-page"), &page, 1, 10000, 1).
			Width(100).Label(tr("documentPage")).Disabled(busy)
		ui.Text(c, tr("renderDPI")).FontSize(12).TextColor(reportHeaderMuted(c.Theme().Dark))
		dpiInput := ui.NumberInput(c.Key("document-dpi"), &dpi, 10, 300, 1).
			Width(160).Shrink(0).Label(tr("renderDPI")).Disabled(busy)
		if pageInput.Changed() || dpiInput.Changed() {
			if err := w.session.setImageDocumentOptions(int(page), dpi); err != nil {
				w.status = errorMessage(err)
			} else {
				w.inputsReady()
			}
		}
	})
}

func (w *window) drawWelcome(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).Width(760).MaxWidthPercent(100).Padding(28).Gap(16).Children(func() {
				ui.Column(c).FillWidth().Padding(28).Gap(14).Background(t.Surface).
					Border(1, t.Border).Radius(12).Children(func() {
					ui.Text(c, tr("welcomeTitle")).FontSize(28).Bold().Balance()
					ui.Text(c, tr("welcomeDescription")).
						Wrap().TextColor(t.TextMuted).LineHeight(1.7)
					ui.Row(c).Wrap().Gap(10).Children(func() {
						if ui.PrimaryButton(c, tr("selectBaseline")).Clicked() {
							w.pick(0)
						}
						if ui.Button(c, tr("selectTarget")).Clicked() {
							w.pick(1)
						}
						if ui.Button(c, tr("viewHistory")).Clicked() {
							w.history()
						}
					})
					ui.Row(c).FillWidth().Justify(ui.Center).Padding(6, 0).Children(func() {
						w.drawLanguage(c)
					})
				})
				ui.Grid(c).Columns(3).Gap(12).Children(func() {
					for i, item := range []struct{ title, detail string }{
						{tr("stepSelect"), tr("stepSelectDescription")},
						{tr("stepCompare"), tr("stepCompareDescription")},
						{tr("stepReview"), tr("stepReviewDescription")},
					} {
						ui.Column(c).Key(i).Padding(16).Gap(6).Background(t.Surface).
							Border(1, t.Border).Radius(10).Children(func() {
							ui.Text(c, item.title).Bold()
							ui.Text(c, item.detail).Wrap().TextColor(t.TextMuted)
						})
					}
				})
			})
		})
	})
}

func (w *window) drawWaiting(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Grow(1).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(520).MaxWidthPercent(100).Padding(28).Gap(12).
			Background(t.Surface).Border(1, t.Border).Radius(12).Children(func() {
			ui.Text(c, tr("preparing")).FontSize(22).Bold()
			if w.status != nil {
				ui.Text(c, w.status()).Wrap().TextColor(t.TextMuted)
			}
			if w.cancel != nil {
				if ui.Button(c, tr("cancelComparison")).Clicked() {
					w.cancel()
				}
			}
		})
	})
}

func (w *window) selectFiles(slot int, paths []string) {
	if w.cancel != nil {
		w.status = errorMessage(errBusy)
		return
	}
	if err := w.session.setFiles(slot, paths); err != nil {
		w.status = errorMessage(err)
		return
	}
	w.stopPagePreview()
	w.pagePreviewCounts = [2]int{}
	w.showHistory = false
	w.inputsReady()
}

func (w *window) compareActionLabel() string {
	if w.reportID != 0 && w.session.reportMatchesInputs() {
		return tr("compareAgain")
	}
	return tr("compare")
}

func (w *window) inputsReady() {
	names := w.session.Names()
	if names[0] == "" || names[1] == "" {
		w.status = msg("selectOther")
		return
	}
	w.status = func() string { return tr("inputsReady", "action", w.compareActionLabel()) }
}

func (w *window) newComparison() {
	if w.cancel != nil || w.dialog {
		return
	}
	if err := w.session.clearFiles(); err != nil {
		w.status = errorMessage(err)
		return
	}
	w.clearReport()
	w.stopPagePreview()
	w.showDocumentSettings = false
	w.showHistorySettings, w.reviewHistory, w.historyOptionsMissing = false, false, false
	w.pagePreviewCounts = [2]int{}
	w.showHistory = false
	w.status = msg("newInputs")
}

func (w *window) pick(slot int) {
	directory := w.session.selectionDirectory(slot)
	w.dialog = true
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelPick = cancel
	go func() {
		path, err := zenity.SelectFile(zenity.Context(ctx), zenity.Filename(directory),
			zenity.FileFilter{Name: "OFD / PDF / PNG / JPEG / WebP / TXT", Patterns: []string{"*.ofd", "*.pdf", "*.png", "*.jpg", "*.jpeg", "*.webp", "*.txt"}, CaseFold: true})
		if ctx.Err() != nil {
			return
		}
		mygo.RunOnMain(func() {
			defer cancel()
			if ctx.Err() != nil {
				return
			}
			w.dialog = false
			w.cancelPick = nil
			if err == nil && path != "" {
				w.selectFiles(slot, []string{path})
			} else if err != nil && !errors.Is(err, zenity.ErrCanceled) {
				w.status = failure("openDialog", err)
			}
			w.win.Invalidate()
		})
	}()
}

func (w *window) start() {
	if w.cancel != nil || w.dialog {
		return
	}
	names := w.session.Names()
	if names[0] == "" || names[1] == "" {
		w.status = msg("selectOther")
		return
	}
	w.showHistory = false
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.status = msg("preparing")
	previous := w.reportID != 0
	preserve := previous && w.session.reportMatchesInputs()
	go func() {
		stages := map[string]string{"tools": "stageTools", "snapshot": "stageSnapshot", "inspect": "stageInspect", "text": "stageText", "structure": "stageStructure", "compare": "stageCompare", "render": "stageRender"}
		if w.session.PDFBackend() == "pdfium" {
			stages["tools"] = "stagePDFium"
		}
		id, err := w.session.compare(ctx, func(p compare.PDFProgress) {
			mygo.RunOnMain(func() {
				w.status = func() string {
					stage := tr(stages[p.Stage])
					if p.Page > 0 {
						return tr("progress", "stage", stage, "file", filepath.Base(p.Path), "page", p.Page, "pages", p.Pages)
					}
					return stage
				}
				w.win.Invalidate()
			})
		})
		var historyErr error
		if err == nil {
			var entry historyEntry
			entry, historyErr = w.session.completedHistory(id, time.Now())
			if historyErr == nil {
				historyErr = recordHistory(entry)
			}
		}
		mygo.RunOnMain(func() {
			cancel()
			w.cancel = nil
			if w.closing {
				w.win.Close()
				return
			}
			switch {
			case errors.Is(err, context.Canceled):
				w.status = msg("canceled")
			case err != nil:
				w.status = errorMessage(err)
			default:
				w.reportID = id
				report, resultErr := w.session.result(id)
				if resultErr != nil {
					w.status = errorMessage(resultErr)
					break
				}
				w.review.setReport(report, preserve)
				w.status = msg("completed")
				if historyErr != nil {
					w.status = func() string { return tr("completed") + " " + failure("saveHistory", historyErr)() }
				}
			}
			if id == 0 && previous {
				previousStatus := w.status
				w.status = func() string { return tr("previousSuccess", "message", previousStatus()) }
			}
			w.win.Invalidate()
		})
	}()
}

func (w *window) clearReport() {
	w.reportID = 0
	w.review = nativeReport{}
}

func (w *window) export() {
	w.dialog = true
	id := w.reportID
	language := mygo.App.Locale()
	title := tr("exportTitle")
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w.win, Title: title, DefaultPath: "PageDiff.html", Filters: []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html"}}}})
		if err == nil && path != "" {
			err = w.session.saveLanguage(id, path, language)
		}
		mygo.RunOnMain(func() {
			w.dialog = false
			if err != nil {
				w.status = errorMessage(err)
			} else if path != "" {
				w.status = msg("saved", "path", path)
			}
			w.win.Invalidate()
		})
	}()
}
