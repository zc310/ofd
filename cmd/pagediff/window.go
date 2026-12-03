//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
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
	viewer          *mygo.WebView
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
	}
	if err := mygo.Protocol.HandleFunc("pagediff", w.session.serveReport); err != nil {
		return err
	}
	defer mygo.Protocol.Unhandle("pagediff")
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

func (w *window) draw(c *ui.Context) {
	names := w.session.Names()
	busy := w.cancel != nil || w.dialog
	if w.showHistory {
		w.drawHistory(c)
		return
	}
	ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, windowTitle).FontSize(22).Bold()
			ui.Row(c).Grow(1)
			if iconButton(c, ui.Button(c, ""), kubai.RotateCw(), "重新比较", busy || names[0] == "" || names[1] == "").Clicked() {
				w.start()
			}
			if w.cancel != nil && iconButton(c, ui.Button(c, ""), kubai.CircleX(), "取消比较", false).Clicked() {
				w.cancel()
			}
			if iconButton(c, ui.PrimaryButton(c, ""), kubai.FileDown(), "导出 HTML 报告", busy || w.reportID == 0).Clicked() {
				w.export()
			}
			if iconButton(c, ui.Button(c, ""), kubai.History(), "历史记录", busy).Clicked() {
				w.history()
			}
			if iconButton(c, ui.Button(c, ""), kubai.Info(), "关于", busy).Clicked() {
				w.about()
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			for i, role := range []string{"基准版", "对比版"} {
				if i == 1 && iconButton(c, ui.Button(c, ""), kubai.ArrowLeftRight(), "交换", busy || names == [2]string{}).Clicked() {
					if err := w.session.Swap(); err == nil {
						w.reportID = 0
						w.start()
					}
				}
				name := names[i]
				if name == "" {
					name = "选择文档"
				}
				if iconButton(c, ui.Button(c, "").Grow(1).MinWidth(0), kubai.FolderOpen(), role+" · "+name, busy).Clicked() {
					w.pick(i)
				}
			}
		})
		ui.Text(c, w.status).Wrap().TextColor(c.Theme().TextMuted)
		if w.viewer != nil && w.reportID != 0 {
			ui.WebView(c, w.viewer).Grow(1)
		}
	})
}

func (w *window) selectFiles(slot int, paths []string) {
	if err := w.session.setFiles(slot, paths); err != nil {
		w.status = err.Error()
		return
	}
	w.reportID = 0
	w.showHistory = false
	w.start()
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
				w.selectFiles(slot, []string{path}) //nolint:contextcheck // 选择框关闭后，比较使用可独立取消的上下文。
			} else if err != nil && !errors.Is(err, zenity.ErrCanceled) {
				w.status = "打开文件选择框失败：" + err.Error()
			}
			w.win.Invalidate()
		})
	}()
}

func (w *window) start() {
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
	var previous *mygo.Page
	if w.reportID != 0 && w.viewer != nil {
		previous = w.viewer.Page()
	}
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
		position := ""
		if err == nil && previous != nil {
			// 从旧预览读取最新位置，即使读取失败也应展示新报告。
			readCtx, stop := context.WithTimeout(ctx, time.Second)
			value, _ := previous.EvalContext(readCtx, "pdfReviewPosition()")
			position, _ = value.(string)
			stop()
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
				w.status = "比较完成，可导出当前报告。"
				if historyErr != nil {
					w.status += " 保存历史记录失败：" + historyErr.Error()
				}
				reportURL := fmt.Sprintf("pagediff://report/view?id=%d&position=%s", id, url.QueryEscape(position))
				if w.viewer == nil {
					w.viewer, err = w.win.NewWebView(mygo.WebViewOptions{URL: reportURL, Page: mygo.PageOptions{Untrusted: true}})
				} else {
					err = w.viewer.Page().LoadURL(reportURL)
				}
				if err != nil {
					w.status = "报告可导出，窗口预览失败：" + err.Error()
				}
			}
			if id == 0 && previous != nil {
				w.status += "　当前显示上次成功的报告。"
			}
			w.win.Invalidate()
		})
	}()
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
