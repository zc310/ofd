//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/Cyenoch/mygoicons/lucide"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/ncruces/zenity"
	"github.com/zc310/ofd/pkg/compare"
)

// 窗口状态在主线程更新，耗时的比较和保存使用独立协程。
type window struct {
	session Desktop
	win     *mygo.Window
	// rev 在视图显示的普通状态改变时递增；绑定和动态区域读取它来跟随变化。
	rev *ui.Signal[uint64]
	// 对话框和页面的开关是信号，ui.Dialog 和 ui.Show 直接跟随。
	showAbout             *ui.Signal[bool]
	showHistory           *ui.Signal[bool]
	showDocumentSettings  *ui.Signal[bool]
	showHistorySettings   *ui.Signal[bool]
	historyEntries        []historyEntry
	historyStatus         message
	reviewHistory         bool
	historyOptionsMissing bool
	icon                  *ui.SVG
	iconPNG               []byte
	openWindowMenu        func(bounds ui.Rect, keyboard bool)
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
	// compact 在窗口较矮时收紧布局，由 drawMain 随窗口大小更新。
	compact bool
}

// newWindow 建立带界面信号的窗口。
func newWindow() *window {
	return &window{
		rev:                  ui.NewSignal(uint64(0)),
		showAbout:            ui.NewSignal(false),
		showHistory:          ui.NewSignal(false),
		showDocumentSettings: ui.NewSignal(false),
		showHistorySettings:  ui.NewSignal(false),
	}
}

// changed 标记界面状态已改变，让绑定和动态区域重新运行。
func (w *window) changed() {
	if w.rev != nil {
		w.rev.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// setStatus 更新状态提示并通知视图。
func (w *window) setStatus(status message) {
	w.status = status
	w.changed()
}

// responsive 在窗口尺寸跨过紧凑阈值时重建内容。
func responsive(fn func(compact bool)) {
	ui.DynamicOn(func() bool {
		return ui.Current().Size().Get().Height < 700
	}, fn)
}

func launch(paths []string, options compare.DocumentPairOptions) error {
	icon, iconPNG, err := loadAppIcon()
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadIcon"), err)
	}
	w := newWindow()
	w.icon, w.iconPNG = icon, iconPNG
	w.status = msg("welcome")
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
		initWindowMenu(w.win)
		w.openWindowMenu = func(bounds ui.Rect, keyboard bool) {
			win := w.win
			// 菜单可能运行原生事件循环，等本帧绘制结束后再交回主线程。
			go mygo.RunOnMain(func() { popupWindowMenu(win, bounds, keyboard) })
		}
		mygo.App.OnLocaleChanged(func(string) {
			w.win.SetTitle(tr("appTitle"))
		})
		if err := w.win.SetIcon(w.iconPNG); err != nil {
			w.setStatus(failure("setIcon", err))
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

func iconButton(button ui.Element, icon *ui.SVG, label string, disabled bool) ui.Element {
	return button.Label(label).Disabled(disabled).Children(func() {
		ui.Icon(icon).Style(s.Width(18), s.Height(18))
		ui.Text(label).Style(s.SingleLine(true))
	})
}

func (w *window) headerAction[V ui.StringValue](button ui.Element, icon *ui.SVG, label V, disabled func() bool, primary bool, iconOnly ...bool) ui.Element {
	c := ui.Current()
	dark := ui.Untrack(c.Theme).Dark
	button = button.Label(label).Tooltip(label).Disabled(disabled)
	if primary {
		button.Style(s.Padding(6, 10))
	} else {
		button.Style(s.Padding(6, 10), s.Background(reportHeaderSurface(dark)), s.BorderWidth(1),
			s.BorderColor(reportHeaderBorder(dark)), s.TextColor(reportHeaderText(dark)))
	}
	return button.Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17))
		if len(iconOnly) == 0 || !iconOnly[0] {
			ui.Text(label).Style(s.SingleLine(true))
		}
	})
}

func (w *window) toolbarAction[V ui.StringValue](button ui.Element, icon *ui.SVG, label V, disabled func() bool, iconOnly ...bool) ui.Element {
	return button.Label(label).Tooltip(label).Disabled(disabled).Children(func() {
		ui.Icon(icon).Style(s.Width(17), s.Height(17))
		if len(iconOnly) == 0 || !iconOnly[0] {
			ui.Text(label).Style(s.SingleLine(true))
		}
	})
}

func (w *window) fileChip(slot int, role string, busy bool, dark bool) {
	name := func() string {
		n := w.session.Names()[slot]
		if n == "" {
			n = tr("selectDocument")
		}
		return n
	}
	label := func() string { return role + " · " + name() }
	button := ui.Button("").Label(func() string {
		w.rev.Get()
		return label()
	}).Disabled(busy).Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 12), s.Background(reportHeaderSurface(dark)),
		s.BorderWidth(1), s.BorderColor(reportHeaderBorder(dark)), s.TextColor(reportHeaderText(dark)), s.Align(s.Center))
	button.OnClick(func() {
		w.pick(slot)
	})
	button.Children(func() {
		ui.Icon(lucide.FolderOpen()).Style(s.Width(18), s.Height(18))
		if w.compact {
			ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(func() string {
				w.rev.Get()
				return label()
			})
			return
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(0)).Children(func() {
			ui.Text(role).Style(s.FontSize(11), s.TextColor(reportHeaderMuted(dark)), s.SingleLine(true))
			ui.Text(func() string {
				w.rev.Get()
				return name()
			}).Style(s.SingleLine(true))
		})
	})
}

func (w *window) draw() {
	c := ui.Current()
	// 主题变化时重建整个界面；子视图读取主题快照无需单独订阅。
	ui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
		ui.Themed(reportTheme(dark)).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Show(w.showHistory, func() {
				w.drawHistory()
			}, func() {
				w.drawMain()
			})
			w.drawAbout()
			w.drawHistorySettings()
			w.drawDocumentSettings()
		})
	})
}

// statusText 返回当前状态行文字。
func (w *window) statusText() string {
	names := w.session.Names()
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
	return message
}

func (w *window) busy() bool { return w.cancel != nil || w.dialog }

// busyBinding 返回跟随窗口状态的忙碌判断。
func (w *window) busyBinding() func() bool {
	return func() bool {
		w.rev.Get()
		return w.busy()
	}
}

func (w *window) drawMain() {
	c := ui.Current()
	dark := ui.Untrack(c.Theme).Dark
	responsive(func(compact bool) {
		w.compact = compact
		padding, gap := float32(18), float32(10)
		if compact {
			padding, gap = 8, 4
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, padding, 0),
				s.Gap(gap), s.Background(reportHeader(dark))).Children(func() {
				bar := c.TitleBar()
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(func() float32 { return max(bar.Get().Height, 32) }),
					s.Padding(func() s.Edges {
						b := bar.Get()
						return s.Edges{Top: padding, Right: max(16, b.Right), Left: max(16, b.Left)}
					}),
					s.Align(s.Center), s.Wrap(true), s.Gap(10)).DragWindow().Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
						w.drawWindowIcon()
						ui.Column().Style(s.Gap(1)).Children(func() {
							ui.Text("PageDiff").Style(s.FontSize(25), s.FontWeight(s.Bold), s.TextColor(reportHeaderText(dark)))
							ui.Show(func() bool { return !w.compact }, func() {
								ui.Text(tr("appTitle")).Style(s.FontSize(12), s.TextColor(reportHeaderMuted(dark)))
							})
						})
					})
					ui.Row().Style(s.Grow(1))
					ui.Toolbar(func() {
						busy := w.busyBinding()
						ui.Show(func() bool { return !busy() }, func() {
							w.toolbarAction(ui.Button(""), lucide.FolderOpen(), tr("newComparison"), busy, compact).OnClick(func() {
								w.newComparison()
							})
						})
						w.toolbarAction(ui.PrimaryButton(""), lucide.RotateCw(),
							func() string { w.rev.Get(); return w.compareActionLabel() },
							func() bool {
								w.rev.Get()
								names := w.session.Names()
								return w.busy() || names[0] == "" || names[1] == ""
							}).OnClick(func() {
							w.start()
						})
						ui.Show(func() bool { w.rev.Get(); return w.cancel != nil }, func() {
							w.toolbarAction(ui.Button(""), lucide.CircleX(), tr("cancelComparison"), func() bool { return false }).OnClick(func() {
								if w.cancel != nil {
									w.cancel()
								}
							})
						})
						w.toolbarAction(ui.Button(""), lucide.FileDown(), tr("exportHTML"),
							func() bool {
								w.rev.Get()
								return w.busy() || w.reportID == 0
							}, compact).OnClick(func() {
							w.export()
						})
						w.toolbarAction(ui.Button(""), lucide.History(), tr("history"), w.busyBinding(), true).OnClick(func() {
							w.history()
						})
						w.toolbarAction(ui.Button(""), lucide.Info(), tr("about"), w.busyBinding(), true).OnClick(func() {
							w.about()
						})
					}).Label(tr("appTitle")).Style(s.MinWidth(0), s.Padding(0))
				})
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					for i, role := range []string{tr("baseline"), tr("target")} {
						if i == 1 {
							ui.Column().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
								button := w.headerAction(ui.Button(""), lucide.ArrowLeftRight(), tr("swap"),
									func() bool {
										w.rev.Get()
										return w.busy() || w.session.Names() == [2]string{}
									}, false, true)
								ui.Show(func() bool { w.rev.Get(); return visualInputs(w.session.Names()) }, func() {
									button.Style(s.Width(34), s.Height(26), s.Padding(3, 8))
								})
								button.OnClick(func() {
									if err := w.session.Swap(); err == nil {
										w.inputsReady()
									}
								})
								ui.Show(func() bool { w.rev.Get(); return visualInputs(w.session.Names()) }, func() {
									w.drawDocumentSettingsButton()
								})
							})
						}
						name := func() string {
							w.rev.Get()
							name := w.session.Names()[i]
							if name == "" {
								name = tr("selectDocument")
							}
							return name
						}
						w.fileChip(i, role, w.busy(), dark)
						_ = name
					}
					ui.Show(func() bool { w.rev.Get(); return !standaloneInputs(w.session.Names()) }, func() {
						ui.Column().Style(s.Gap(1)).Children(func() {
							ui.Show(func() bool { return !w.compact }, func() {
								ui.Text(tr("pdfBackend")).Style(s.FontSize(11), s.TextColor(reportHeaderMuted(dark)))
							})
							selectedValue := 0
							if w.session.PDFBackend() == "pdfium" {
								selectedValue = 1
							}
							selected := ui.NewSignal(selectedValue)
							ui.Segmented(selected, "Poppler", "PDFium").Key("pdf-backend").Label(tr("pdfBackend")).
								Disabled(w.busyBinding()).OnChange(func() {
								if err := w.session.setPDFBackend([]string{"poppler", "pdfium"}[selected.Peek()]); err != nil {
									w.setStatus(errorMessage(err))
								} else {
									w.backendNotice = nil
									w.inputsReady()
								}
							})
						})
					})
					ui.Show(func() bool { w.rev.Get(); return mixedImageInputs(w.session.Names()) }, func() {
						w.drawImageDocumentOptions()
					})
					ui.Show(func() bool {
						w.rev.Get()
						names := w.session.Names()
						return textFileName(names[0]) || textFileName(names[1])
					}, func() {
						w.drawTextEncodingOptions()
					})
				})
				ui.Text(func() string {
					w.rev.Get()
					return w.statusText()
				}).Style(s.Padding(0, 16), s.TextColor(reportHeaderMuted(dark)), func() s.Attr {
					if w.compact {
						return s.Of(s.SingleLine(true))
					}
					return s.Of(s.Wrap(true))
				}())
			})
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				type bodyKey struct {
					report uint64
					busy   bool
				}
				ui.DynamicOn(func() bodyKey {
					w.rev.Get()
					return bodyKey{report: w.reportID, busy: w.busy()}
				}, func(key bodyKey) {
					switch {
					case key.report != 0:
						w.review.draw()
					case key.busy:
						w.drawWaiting()
					default:
						w.drawWelcome()
					}
				})
			})
		})
	})
}

func (w *window) drawImageDocumentOptions() {
	c := ui.Current()
	selected := w.session.imageDocumentOptions()
	page := ui.NewSignal(float64(selected.page))
	dpi := ui.NewSignal(selected.dpi)
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(tr("documentPage")).Style(s.FontSize(12), s.TextColor(reportHeaderMuted(ui.Untrack(c.Theme).Dark)))
		pageInput := ui.NumberInput(page, 1, 10000, 1).Key("document-page").
			Style(s.Width(100)).Label(tr("documentPage")).Disabled(w.busyBinding())
		ui.Text(tr("renderDPI")).Style(s.FontSize(12), s.TextColor(reportHeaderMuted(ui.Untrack(c.Theme).Dark)))
		dpiInput := ui.NumberInput(dpi, 10, 300, 1).Key("document-dpi").
			Style(s.Width(160), s.NoShrink(true)).Label(tr("renderDPI")).Disabled(w.busyBinding())
		apply := func() {
			if err := w.session.setImageDocumentOptions(int(page.Peek()), dpi.Peek()); err != nil {
				w.setStatus(errorMessage(err))
			} else {
				w.inputsReady()
			}
		}
		pageInput.OnChange(apply)
		dpiInput.OnChange(apply)
	})
}

func (w *window) drawWelcome() {
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
			ui.Column().Style(s.Width(760), s.MaxWidth(s.Percent(100)), s.Padding(28), s.Gap(16)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(28), s.Gap(14), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
					Border), s.Radius(12)).Children(func() {
					ui.Text(tr("welcomeTitle")).Style(s.FontSize(28), s.FontWeight(s.Bold), s.Balance(true))
					ui.Text(tr("welcomeDescription")).
						Style(s.TextColor(s.Palette.TextMuted), s.LineHeight(1.7))
					ui.Row().Style(s.Wrap(true), s.Gap(10)).Children(func() {
						ui.PrimaryButton(tr("selectBaseline")).OnClick(func() {
							w.pick(0)
						})
						ui.Button(tr("selectTarget")).OnClick(func() {
							w.pick(1)
						})
						ui.Button(tr("viewHistory")).OnClick(func() {
							w.history()
						})
					})
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(6, 0)).Children(func() {
						w.drawLanguage()
					})
				})
				ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(12)).Children(func() {
					for i, item := range []struct{ title, detail string }{
						{tr("stepSelect"), tr("stepSelectDescription")},
						{tr("stepCompare"), tr("stepCompareDescription")},
						{tr("stepReview"), tr("stepReviewDescription")},
					} {
						ui.Column().Key(i).Style(s.Padding(16), s.Gap(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
							Border), s.Radius(10)).Children(func() {
							ui.Text(item.title).Style(s.FontWeight(s.Bold))
							ui.Text(item.detail).Style(s.TextColor(s.Palette.TextMuted))
						})
					}
				})
			})
		})
	})
}

func (w *window) drawWaiting() {
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Width(520), s.MaxWidth(s.Percent(100)), s.Padding(28), s.Gap(12), s.Background(s.Palette.
			Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
			Border), s.Radius(12)).Children(func() {
			ui.Text(tr("preparing")).Style(s.FontSize(22), s.FontWeight(s.Bold))
			ui.Show(func() bool { w.rev.Get(); return w.status != nil }, func() {
				ui.Text(func() string {
					w.rev.Get()
					if w.status == nil {
						return ""
					}
					return w.status()
				}).Style(s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(func() bool { w.rev.Get(); return w.cancel != nil }, func() {
				ui.Button(tr("cancelComparison")).OnClick(func() {
					if w.cancel != nil {
						w.cancel()
					}
				})
			})
		})
	})
}

func (w *window) selectFiles(slot int, paths []string) {
	if w.cancel != nil {
		w.setStatus(errorMessage(errBusy))
		return
	}
	if err := w.session.setFiles(slot, paths); err != nil {
		w.setStatus(errorMessage(err))
		return
	}
	w.stopPagePreview()
	w.pagePreviewCounts = [2]int{}
	w.showHistory.Set(false)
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
		w.setStatus(msg("selectOther"))
		return
	}
	w.setStatus(func() string { return tr("inputsReady", "action", w.compareActionLabel()) })
}

func (w *window) newComparison() {
	if w.busy() {
		return
	}
	if err := w.session.clearFiles(); err != nil {
		w.setStatus(errorMessage(err))
		return
	}
	w.clearReport()
	w.stopPagePreview()
	w.showDocumentSettings.Set(false)
	w.showHistorySettings.Set(false)
	w.reviewHistory, w.historyOptionsMissing = false, false
	w.pagePreviewCounts = [2]int{}
	w.showHistory.Set(false)
	w.setStatus(msg("newInputs"))
}

func (w *window) pick(slot int) {
	directory := w.session.selectionDirectory(slot)
	w.dialog = true
	w.changed()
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
				w.setStatus(failure("openDialog", err))
			}
			w.changed()
		})
	}()
}

func (w *window) start() {
	if w.busy() {
		return
	}
	names := w.session.Names()
	if names[0] == "" || names[1] == "" {
		w.setStatus(msg("selectOther"))
		return
	}
	w.showHistory.Set(false)
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.setStatus(msg("preparing"))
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
				w.changed()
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
			w.changed()
		})
	}()
}

func (w *window) clearReport() {
	w.reportID = 0
	w.review = nativeReport{}
}

func (w *window) export() {
	w.dialog = true
	w.changed()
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
				w.setStatus(errorMessage(err))
			} else if path != "" {
				w.setStatus(msg("saved", "path", path))
			} else {
				w.changed()
			}
		})
	}()
}
