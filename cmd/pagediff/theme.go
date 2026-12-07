//go:build (linux && !android) || darwin || windows

package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// compactReport 在较矮窗口收紧工具区，给页面画面和正文保留空间。
)

func compactReport() bool {
	c := ui.Current()
	return c.Size().Peek().Height < 700
}

// reportTheme 使用 Ayu 主题，让原生报告保持柔和的亮色和 mirage 暗色。
// dark 为 true 时采用 Ayu Mirage，否则采用 Ayu Light。
func reportTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = s.Hex("#1f2430")
		t.Surface = s.Hex("#242936")
		t.SurfaceHover = s.Hex("#2c3341")
		t.SurfacePressed = s.Hex("#33415e")
		t.Border = s.Hex("#373c48")
		t.Text = s.Hex("#cccac2")
		t.TextMuted = s.Hex("#d9d7ce")
		t.Accent = s.Hex("#ffad66")
		t.AccentHover = s.Hex("#ffd580")
		t.AccentPressed = s.Hex("#e09352")
		t.AccentText = s.Hex("#33230f")
		t.Danger = s.Hex("#f28779")
		t.Warning = s.Hex("#fad07b")
		t.Success = s.Hex("#bae67e")
		t.Selection = s.Hex("#274690")
		t.Focus = s.RGBA(255, 204, 102, 0.65)
		t.Scrollbar = s.RGBA(204, 202, 194, 0.24)
		t.Radius = 8
		t.FontSize = 15
		return t
	}
	t := ui.LightTheme()
	t.Background = s.Hex("#fafafa")
	t.Surface = s.Hex("#f0eee4")
	t.SurfaceHover = s.Hex("#e2e1dc")
	t.SurfacePressed = s.Hex("#d6d6d0")
	t.Border = s.Hex("#d2d1d0")
	t.Text = s.Hex("#5c6166")
	t.TextMuted = s.Hex("#686d72")
	t.Accent = s.Hex("#ff9940")
	t.AccentHover = s.Hex("#f0832a")
	t.AccentPressed = s.Hex("#d9731c")
	t.AccentText = s.Hex("#ffffff")
	t.Danger = s.Hex("#ea6c6d")
	t.Warning = s.Hex("#c68e38")
	t.Success = s.Hex("#62af3d")
	t.Selection = s.Hex("#035bd626")
	t.Focus = s.RGBA(255, 153, 64, 0.6)
	t.Scrollbar = s.RGBA(92, 97, 102, 0.28)
	t.Radius = 8
	t.FontSize = 15
	return t
}

// reportHeader 用主题表面色区分顶部工具区和报告主体。
func reportHeader(dark bool) s.Color {
	if dark {
		return s.Hex("#242936")
	}
	return s.Hex("#f0eee4")
}

func reportHeaderText(dark bool) s.Color {
	if dark {
		return s.Hex("#cccac2")
	}
	return s.Hex("#5c6166")
}

func reportHeaderMuted(dark bool) s.Color {
	if dark {
		return s.Hex("#d9d7ce")
	}
	return s.Hex("#686d72")
}

func reportHeaderSurface(dark bool) s.Color {
	if dark {
		return s.Hex("#2c3341")
	}
	return s.Hex("#e2e1dc")
}

func reportHeaderBorder(dark bool) s.Color {
	if dark {
		return s.Hex("#373c48")
	}
	return s.Hex("#d2d1d0")
}

// statusColors 返回状态徽章的前景和背景色，沿用主题的 git 状态色。
func statusColors(dark bool, status string) (s.Color, s.Color) {
	if dark {
		switch status {
		case "modified":
			return s.Hex("#ffd580"), s.Hex("#3a2c18")
		case "added":
			return s.Hex("#bae67e"), s.Hex("#24351b")
		case "removed":
			return s.Hex("#f28779"), s.Hex("#3d201f")
		case "moved":
			return s.Hex("#73d0ff"), s.Hex("#1b3240")
		default:
			return s.Hex("#d9d7ce"), s.Hex("#242936")
		}
	}
	switch status {
	case "modified":
		return s.Hex("#a86f24"), s.Hex("#f8ecd4")
	case "added":
		return s.Hex("#55802d"), s.Hex("#e7f2dc")
	case "removed":
		return s.Hex("#c34f50"), s.Hex("#fbe4e4")
	case "moved":
		return s.Hex("#2479b3"), s.Hex("#e2f1fa")
	default:
		return s.Hex("#686d72"), s.Hex("#f0eee4")
	}
}

// diffColors 返回文字删除和新增的高亮色，与状态红绿语义一致。
func diffColors(dark bool) (s.Color, s.Color, s.Color, s.Color) {
	if dark {
		return s.Hex("#f28779"), s.Hex("#3d201f"), s.Hex("#bae67e"), s.Hex("#24351b")
	}
	return s.Hex("#c34f50"), s.Hex("#fbe4e4"), s.Hex("#55802d"), s.Hex("#e7f2dc")
}

func reportAccentText(dark bool) s.Color {
	if dark {
		return s.Hex("#ffd580")
	}
	return s.Hex("#f0832a")
}

func reportSurfaceAlt(dark bool) s.Color {
	if dark {
		return s.Hex("#222733")
	}
	return s.Hex("#f3f2ec")
}

func reportShadow(dark bool) s.Color {
	if dark {
		return s.RGBA(0, 0, 0, 0.32)
	}
	return s.RGBA(92, 97, 102, 0.08)
}
