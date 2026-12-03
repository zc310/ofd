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

const windowTitle = "OFD / PDF 文档对比"

// 窗口状态在主线程更新，耗时的比较和保存使用独立协程。
type window struct {
	session         Desktop
	win             *mygo.Window
	aboutWindow     *mygo.Window
	showHistory     bool
	historyEntries  []historyEntry
	historyStatus   string
	icon            *ui.SVG
	iconPNG         []byte
	review          nativeReport
	reportID        uint64
	cancel          context.CancelFunc
	cancelPick      context.CancelFunc
	dialog, closing bool
	status          string
}

func launch(paths []string) error {
	icon, iconPNG, err := loadAppIcon()
	if err != nil {
		return fmt.Errorf("加载应用图标：%w", err)
	}
	w := &window{icon: icon, iconPNG: iconPNG, status: "拖入两份 OFD 或 PDF，或分别选择基准版和对比版。"}
	if len(paths) > 0 {
		if err := w.session.setFiles(0, paths); err != nil {
			return err
		}
		w.inputsReady()
	}
	mygo.App.SetName("PageDiff")
	return runDesktop(func() {
		w.win = mygo.NewWindow(mygo.WindowOptions{Title: windowTitle, Width: 1180, Height: 860, MinWidth: 780, MinHeight: 480, Content: ui.View(w.draw)})
		if err := w.win.SetIcon(w.iconPNG); err != nil {
			w.status = "设置窗口图标失败：" + err.Error()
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

func (w *window) headerAction(c *ui.Context, button ui.Element, icon *kubai.Icon, label string, disabled, primary bool) ui.Element {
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
		if !compactReport(c) || (label != "历史记录" && label != "关于") {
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
		ui.Column(c).FillWidth().Padding(padding, 16).Gap(gap).
			Background(reportHeader(dark)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, "PageDiff").FontSize(25).Bold().TextColor(reportHeaderText(dark))
					if !compact {
						ui.Text(c, windowTitle).FontSize(12).TextColor(reportHeaderMuted(dark))
					}
				})
				ui.Row(c).Grow(1)
				if !busy && w.headerAction(c, ui.Button(c, ""), kubai.FolderOpen(), "新一组", false, false).Clicked() {
					w.newComparison()
				}
				if w.headerAction(c, ui.PrimaryButton(c, ""), kubai.RotateCw(), w.compareActionLabel(), busy || names[0] == "" || names[1] == "", true).Clicked() {
					w.start()
				}
				if w.cancel != nil && w.headerAction(c, ui.Button(c, ""), kubai.CircleX(), "取消比较", false, false).Clicked() {
					w.cancel()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.FileDown(), "导出 HTML 报告", busy || w.reportID == 0, false).Clicked() {
					w.export()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.History(), "历史记录", busy, false).Clicked() {
					w.history()
				}
				if w.headerAction(c, ui.Button(c, ""), kubai.Info(), "关于", busy, false).Clicked() {
					w.about()
				}
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
				for i, role := range []string{"基准版", "对比版"} {
					if i == 1 {
						if w.headerAction(c, ui.Button(c, ""), kubai.ArrowLeftRight(), "交换", busy || names == [2]string{}, false).Clicked() {
							if err := w.session.Swap(); err == nil {
								w.inputsReady()
							}
						}
					}
					name := names[i]
					if name == "" {
						name = "选择文档"
					}
					w.fileChip(c, i, role, name, busy, dark)
				}
			})
			message := w.status
			if w.reportID != 0 && !w.session.reportMatchesInputs() {
				message = "当前显示上次比较结果 · " + message
			}
			status := ui.Text(c, message).TextColor(reportHeaderMuted(dark))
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

func (w *window) drawWelcome(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).Width(760).MaxWidthPercent(100).Padding(28).Gap(16).Children(func() {
				ui.Column(c).FillWidth().Padding(28).Gap(14).Background(t.Surface).
					Border(1, t.Border).Radius(12).Children(func() {
					ui.Text(c, "比较两份文档，先看结论，再看细节").FontSize(28).Bold().Balance()
					ui.Text(c, "PageDiff 比较 OFD 和 PDF 的页面画面、提取文字、包内文件与结构。结果以文档式报告呈现，差异导航保留在顶部。").
						Wrap().TextColor(t.TextMuted).LineHeight(1.7)
					ui.Row(c).Wrap().Gap(10).Children(func() {
						if ui.PrimaryButton(c, "选择基准版").Clicked() {
							w.pick(0)
						}
						if ui.Button(c, "选择对比版").Clicked() {
							w.pick(1)
						}
						if ui.Button(c, "查看历史记录").Clicked() {
							w.history()
						}
					})
				})
				ui.Grid(c).Columns(3).Gap(12).Children(func() {
					for i, item := range []struct{ title, detail string }{
						{"1 · 选择文件", "分别指定基准版和对比版，也可以把两份文件拖入窗口。"},
						{"2 · 开始比较", "选好两份文件后点击「开始比较」，提取文字、解析结构并渲染页面。"},
						{"3 · 审阅与导出", "按页查看画面、文字和结构差异，需要时导出离线 HTML 报告。"},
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
			ui.Text(c, "正在准备比较").FontSize(22).Bold()
			ui.Text(c, w.status).Wrap().TextColor(t.TextMuted)
			if w.cancel != nil {
				if ui.Button(c, "取消比较").Clicked() {
					w.cancel()
				}
			}
		})
	})
}

func (w *window) selectFiles(slot int, paths []string) {
	if w.cancel != nil {
		w.status = errBusy.Error()
		return
	}
	if err := w.session.setFiles(slot, paths); err != nil {
		w.status = err.Error()
		return
	}
	w.showHistory = false
	w.inputsReady()
}

func (w *window) compareActionLabel() string {
	if w.reportID != 0 && w.session.reportMatchesInputs() {
		return "重新比较"
	}
	return "开始比较"
}

func (w *window) inputsReady() {
	names := w.session.Names()
	if names[0] == "" || names[1] == "" {
		w.status = "请选择另一份 OFD 或 PDF。"
		return
	}
	w.status = "文件已就绪，点击「" + w.compareActionLabel() + "」。"
}

func (w *window) newComparison() {
	if w.cancel != nil || w.dialog {
		return
	}
	if err := w.session.clearFiles(); err != nil {
		w.status = err.Error()
		return
	}
	w.clearReport()
	w.showHistory = false
	w.status = "请选择新一组的基准版和对比版，再点击「开始比较」。"
}

func (w *window) pick(slot int) {
	w.dialog = true
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelPick = cancel
	go func() {
		path, err := zenity.SelectFile(zenity.Context(ctx),
			zenity.FileFilter{Name: "OFD / PDF", Patterns: []string{"*.ofd", "*.pdf"}, CaseFold: true})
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
				w.status = "打开文件选择框失败：" + err.Error()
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
		w.status = "请选择另一份 OFD 或 PDF。"
		return
	}
	w.showHistory = false
	ctx, cancel := context.WithCancel(context.Background())
	paths, pathErr := w.session.absolutePaths()
	w.cancel = cancel
	w.status = "正在准备比较…"
	previous := w.reportID != 0
	preserve := previous && w.session.reportMatchesInputs()
	go func() {
		stages := map[string]string{"tools": "检查 Poppler", "snapshot": "复制输入", "inspect": "读取文档信息", "text": "提取文字", "structure": "解析结构", "compare": "比较页面", "render": "渲染画面"}
		id, err := w.session.compare(ctx, func(p compare.PDFProgress) {
			message := stages[p.Stage]
			if p.Page > 0 {
				message = fmt.Sprintf("%s · %s · 第 %d / %d 页", message, filepath.Base(p.Path), p.Page, p.Pages)
			}
			mygo.RunOnMain(func() { w.status = message; w.win.Invalidate() })
		})
		var historyErr error
		if err == nil {
			historyErr = pathErr
			if historyErr == nil {
				historyErr = recordHistory(paths, time.Now())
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
				w.status = "已取消比较。"
			case err != nil:
				w.status = err.Error()
			default:
				w.reportID = id
				report, resultErr := w.session.result(id)
				if resultErr != nil {
					w.status = resultErr.Error()
					break
				}
				w.review.setReport(report, preserve)
				w.status = "比较完成，可导出当前报告。"
				if historyErr != nil {
					w.status += " 保存历史记录失败：" + historyErr.Error()
				}
			}
			if id == 0 && previous {
				w.status += "　当前显示上次成功的报告。"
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
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: w.win, Title: "导出离线 HTML 报告", DefaultPath: "PageDiff.html", Filters: []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html"}}}})
		if err == nil && path != "" {
			err = w.session.save(id, path)
		}
		mygo.RunOnMain(func() {
			w.dialog = false
			if err != nil {
				w.status = err.Error()
			} else if path != "" {
				w.status = "报告已保存至 " + path
			}
			w.win.Invalidate()
		})
	}()
}
