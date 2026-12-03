//go:build (linux && !android) || darwin || windows

package main

import "github.com/egoist/mygo/ui"

// compactReport 在较矮窗口收紧工具区，给页面画面和正文保留空间。
func compactReport(c *ui.Context) bool {
	_, height := c.Size()
	return height < 700
}

// reportTheme 沿用导出 HTML 的配色和密度，让原生报告与邮件里的离线报告保持一致。
func reportTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ui.Hex("#0f1a21")
		t.Surface = ui.Hex("#172731")
		t.SurfaceHover = ui.Hex("#203743")
		t.SurfacePressed = ui.Hex("#294b59")
		t.Border = ui.Hex("#2e4855")
		t.Text = ui.Hex("#e9f1f5")
		t.TextMuted = ui.Hex("#9fb4c0")
		t.Accent = ui.Hex("#57b6d4")
		t.AccentHover = ui.Hex("#6ac4df")
		t.AccentPressed = ui.Hex("#3a9fbe")
		t.AccentText = ui.Hex("#06171f")
		t.Danger = ui.Hex("#ff7b8a")
		t.Warning = ui.Hex("#f2b84b")
		t.Success = ui.Hex("#66d19a")
		t.Selection = ui.RGBA(87, 182, 212, 0.35)
		t.Focus = ui.RGBA(106, 196, 223, 0.65)
		t.Scrollbar = ui.RGBA(220, 236, 243, 0.24)
		t.Radius = 8
		t.FontSize = 15
		return t
	}
	t := ui.LightTheme()
	t.Background = ui.Hex("#f3f6f8")
	t.Surface = ui.Hex("#ffffff")
	t.SurfaceHover = ui.Hex("#edf4f7")
	t.SurfacePressed = ui.Hex("#e2f1f8")
	t.Border = ui.Hex("#dce4e9")
	t.Text = ui.Hex("#172c3c")
	t.TextMuted = ui.Hex("#526b7c")
	t.Accent = ui.Hex("#14607c")
	t.AccentHover = ui.Hex("#1b7494")
	t.AccentPressed = ui.Hex("#12526a")
	t.AccentText = ui.Hex("#ffffff")
	t.Danger = ui.Hex("#a61b2b")
	t.Warning = ui.Hex("#bc8215")
	t.Success = ui.Hex("#155b32")
	t.Selection = ui.RGBA(38, 134, 168, 0.24)
	t.Focus = ui.RGBA(38, 134, 168, 0.6)
	t.Scrollbar = ui.RGBA(23, 44, 60, 0.28)
	t.Radius = 8
	t.FontSize = 15
	return t
}

func reportHeader(dark bool) ui.Color {
	if dark {
		return ui.Hex("#0b2532")
	}
	return ui.Hex("#163c50")
}

func reportHeaderText(dark bool) ui.Color {
	if dark {
		return ui.Hex("#e9f1f5")
	}
	return ui.Hex("#ffffff")
}

func reportHeaderMuted(dark bool) ui.Color {
	if dark {
		return ui.Hex("#9fb4c0")
	}
	return ui.Hex("#c4d8e3")
}

func reportHeaderSurface(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.08)
	}
	return ui.RGBA(255, 255, 255, 0.12)
}

func reportHeaderBorder(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.18)
	}
	return ui.RGBA(255, 255, 255, 0.28)
}

// statusColors 返回状态徽章的前景和背景色，与 HTML 报告的状态底色对应。
func statusColors(dark bool, status string) (ui.Color, ui.Color) {
	if dark {
		switch status {
		case "modified":
			return ui.Hex("#ffd98a"), ui.Hex("#3b3016")
		case "added":
			return ui.Hex("#8ce6b4"), ui.Hex("#173626")
		case "removed":
			return ui.Hex("#ffadb5"), ui.Hex("#3d1c22")
		case "moved":
			return ui.Hex("#c9c4ff"), ui.Hex("#292547")
		default:
			return ui.Hex("#b8cbd5"), ui.Hex("#22333d")
		}
	}
	switch status {
	case "modified":
		return ui.Hex("#7a5000"), ui.Hex("#fff0cf")
	case "added":
		return ui.Hex("#155b32"), ui.Hex("#dcf5e7")
	case "removed":
		return ui.Hex("#a61b2b"), ui.Hex("#ffe1e3")
	case "moved":
		return ui.Hex("#4b3fa8"), ui.Hex("#e5e4ff")
	default:
		return ui.Hex("#526b7c"), ui.Hex("#eaf1f4")
	}
}

// diffColors 返回文字删除和新增的高亮色。
func diffColors(dark bool) (ui.Color, ui.Color, ui.Color, ui.Color) {
	if dark {
		return ui.Hex("#ffadb5"), ui.Hex("#4a2027"), ui.Hex("#9be8bd"), ui.Hex("#183a28")
	}
	return ui.Hex("#8b1824"), ui.Hex("#ffe1e3"), ui.Hex("#155b32"), ui.Hex("#d5f4df")
}

func reportAccentText(dark bool) ui.Color {
	if dark {
		return ui.Hex("#57b6d4")
	}
	return ui.Hex("#14607c")
}

func reportSurfaceAlt(dark bool) ui.Color {
	if dark {
		return ui.Hex("#13222b")
	}
	return ui.Hex("#f6f9fb")
}

func reportShadow(dark bool) ui.Color {
	if dark {
		return ui.RGBA(0, 0, 0, 0.28)
	}
	return ui.RGBA(22, 60, 80, 0.07)
}
