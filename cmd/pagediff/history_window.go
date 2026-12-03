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
	w.historyStatus = ""
	if err != nil {
		w.historyStatus = "读取历史记录失败：" + err.Error()
	}
	w.showHistory = true
}

func (w *window) drawHistory(c *ui.Context) {
	if c.Shortcut(0, ui.KeyEscape) {
		w.showHistory = false
	}
	theme := c.Theme()
	ui.Column(c).Fill().Padding(18, 24).Gap(12).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			if iconButton(c, ui.Button(c, ""), kubai.ArrowLeft(), "返回对比", false).Clicked() {
				w.showHistory = false
			}
			ui.Text(c, "对比历史").FontSize(22).Bold()
			ui.Row(c).Grow(1)
			ui.Text(c, fmt.Sprintf("共 %d 条", len(w.historyEntries))).TextColor(theme.TextMuted)
		})
		ui.Text(c, "选择一组文件，重新比较当前内容。历史记录不保存报告。").Wrap().TextColor(theme.TextMuted)
		ui.Divider(c)
		if w.historyStatus != "" {
			ui.Text(c, w.historyStatus).Wrap()
		}
		if len(w.historyEntries) == 0 && w.historyStatus == "" {
			ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
				ui.Text(c, "暂无对比记录").FontSize(18).Bold()
				ui.Text(c, "成功完成对比后，文件会自动出现在这里。").TextColor(theme.TextMuted)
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
						if ui.PrimaryButton(c, "重新比较").Disabled(w.cancel != nil || w.dialog).Clicked() {
							if err := w.session.setFiles(0, entry.Paths[:]); err != nil {
								w.historyStatus = "无法打开记录中的文件：" + err.Error()
							} else {
								w.reportID = 0
								w.showHistory = false
								w.start()
							}
						}
						if ui.Button(c, "删除").Clicked() {
							entries, err := removeHistory(entry.Paths)
							if err != nil {
								w.historyStatus = "删除记录失败：" + err.Error()
							} else {
								w.historyEntries = entries
								w.historyStatus = ""
							}
						}
					})
					for i, role := range []string{"基准版", "对比版"} {
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Text(c, role).Width(54).Shrink(0).TextColor(theme.TextMuted)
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
