//go:build (linux && !android) || darwin || windows

package main

import "github.com/egoist/mygo/ui"

// compactReport 在较矮窗口收紧工具区，给页面画面和正文保留空间。
func compactReport(c *ui.Context) bool {
	_, height := c.Size()
	return height < 700
}

// reportTheme 使用 Ayu 主题，让原生报告保持柔和的亮色和 mirage 暗色。
// dark 为 true 时采用 Ayu Mirage，否则采用 Ayu Light。
func reportTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#1f2430")
		t.Surface = ui.Hex("#242936")
		t.SurfaceHover = ui.Hex("#2c3341")
		t.SurfacePressed = ui.Hex("#33415e")
		t.Border = ui.Hex("#373c48")
		t.Text = ui.Hex("#cccac2")
		t.TextMuted = ui.Hex("#d9d7ce")
		t.Accent = ui.Hex("#ffad66")
		t.AccentHover = ui.Hex("#ffd580")
		t.AccentPressed = ui.Hex("#e09352")
		t.AccentText = ui.Hex("#33230f")
		t.Danger = ui.Hex("#f28779")
		t.Warning = ui.Hex("#fad07b")
		t.Success = ui.Hex("#bae67e")
		t.Selection = ui.Hex("#274690")
		t.Focus = ui.RGBA(255, 204, 102, 0.65)
		t.Scrollbar = ui.RGBA(204, 202, 194, 0.24)
		t.Radius = 8
		t.FontSize = 15
		return t
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#fafafa")
	t.Surface = ui.Hex("#f0eee4")
	t.SurfaceHover = ui.Hex("#e2e1dc")
	t.SurfacePressed = ui.Hex("#d6d6d0")
	t.Border = ui.Hex("#d2d1d0")
	t.Text = ui.Hex("#5c6166")
	t.TextMuted = ui.Hex("#686d72")
	t.Accent = ui.Hex("#ff9940")
	t.AccentHover = ui.Hex("#f0832a")
	t.AccentPressed = ui.Hex("#d9731c")
	t.AccentText = ui.Hex("#ffffff")
	t.Danger = ui.Hex("#ea6c6d")
	t.Warning = ui.Hex("#c68e38")
	t.Success = ui.Hex("#62af3d")
	t.Selection = ui.Hex("#035bd626")
	t.Focus = ui.RGBA(255, 153, 64, 0.6)
	t.Scrollbar = ui.RGBA(92, 97, 102, 0.28)
	t.Radius = 8
	t.FontSize = 15
	return t
}

// reportHeader 用主题表面色区分顶部工具区和报告主体。
func reportHeader(dark bool) ui.Color {
	if dark {
		return ui.Hex("#242936")
	}
	return ui.Hex("#f0eee4")
}

func reportHeaderText(dark bool) ui.Color {
	if dark {
		return ui.Hex("#cccac2")
	}
	return ui.Hex("#5c6166")
}

func reportHeaderMuted(dark bool) ui.Color {
	if dark {
		return ui.Hex("#d9d7ce")
	}
	return ui.Hex("#686d72")
}

func reportHeaderSurface(dark bool) ui.Color {
	if dark {
		return ui.Hex("#2c3341")
	}
	return ui.Hex("#e2e1dc")
}

func reportHeaderBorder(dark bool) ui.Color {
	if dark {
		return ui.Hex("#373c48")
	}
	return ui.Hex("#d2d1d0")
}

// statusColors 返回状态徽章的前景和背景色，沿用主题的 git 状态色。
func statusColors(dark bool, status string) (ui.Color, ui.Color) {
	if dark {
		switch status {
		case "modified":
			return ui.Hex("#ffd580"), ui.Hex("#3a2c18")
		case "added":
			return ui.Hex("#bae67e"), ui.Hex("#24351b")
		case "removed":
			return ui.Hex("#f28779"), ui.Hex("#3d201f")
		case "moved":
			return ui.Hex("#73d0ff"), ui.Hex("#1b3240")
		default:
			return ui.Hex("#d9d7ce"), ui.Hex("#242936")
		}
	}
	switch status {
	case "modified":
		return ui.Hex("#a86f24"), ui.Hex("#f8ecd4")
	case "added":
		return ui.Hex("#55802d"), ui.Hex("#e7f2dc")
	case "removed":
		return ui.Hex("#c34f50"), ui.Hex("#fbe4e4")
	case "moved":
		return ui.Hex("#2479b3"), ui.Hex("#e2f1fa")
	default:
		return ui.Hex("#686d72"), ui.Hex("#f0eee4")
	}
}

// diffColors 返回文字删除和新增的高亮色，与状态红绿语义一致。
func diffColors(dark bool) (ui.Color, ui.Color, ui.Color, ui.Color) {
	if dark {
		return ui.Hex("#f28779"), ui.Hex("#3d201f"), ui.Hex("#bae67e"), ui.Hex("#24351b")
	}
	return ui.Hex("#c34f50"), ui.Hex("#fbe4e4"), ui.Hex("#55802d"), ui.Hex("#e7f2dc")
}

func reportAccentText(dark bool) ui.Color {
	if dark {
		return ui.Hex("#ffd580")
	}
	return ui.Hex("#f0832a")
}

func reportSurfaceAlt(dark bool) ui.Color {
	if dark {
		return ui.Hex("#222733")
	}
	return ui.Hex("#f3f2ec")
}

func reportShadow(dark bool) ui.Color {
	if dark {
		return ui.RGBA(0, 0, 0, 0.32)
	}
	return ui.RGBA(92, 97, 102, 0.08)
}
