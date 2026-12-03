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
			Parent: w.win, Title: "关于 PageDiff", Width: 520, Height: 440,
			Content: ui.View(func(c *ui.Context) {
				if c.Shortcut(0, ui.KeyEscape) {
					w.aboutWindow.Close()
					return
				}
				ui.Column(c).Fill().Padding(24).Gap(12).Children(func() {
					ui.Image(c, w.icon).Size(64, 64).AlignSelf(ui.Center)
					ui.Text(c, "PageDiff").FontSize(22).Bold()
					ui.Text(c, "版本 v"+version.Version).TextColor(c.Theme().TextMuted)
					ui.Text(c, "在本机比较 OFD 和 PDF 的文字与画面，导出可离线分享的 HTML 报告。").Wrap()
					ui.Divider(c)
					ui.Text(c, "项目地址")
					ui.Link(c, projectURL, projectURL)
					ui.Row(c).Gap(6).Children(func() {
						ui.Text(c, "桌面界面")
						ui.Link(c, "MyGo", "https://github.com/egoist/mygo")
					})
					ui.Text(c, "开源许可证 Apache License 2.0")
					ui.Spacer(c)
					ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
						if ui.Button(c, "关闭").Clicked() {
							w.aboutWindow.Close()
						}
					})
				})
			}),
		})
		if err := w.aboutWindow.SetIcon(w.iconPNG); err != nil {
			w.status = "设置窗口图标失败：" + err.Error()
			w.win.Invalidate()
		}
		w.aboutWindow.OnClosed(func() { w.aboutWindow = nil })
	}
	w.aboutWindow.Show()
	w.aboutWindow.Focus()
}
