//go:build (linux && !android) || darwin || windows

package main

import (
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) drawWindowIcon() {
	if runtime.GOOS == "darwin" {
		ui.Image(w.icon).Style(s.Width(28), s.Height(28), s.NoShrink(true))
		return
	}
	// keyboard 记录菜单由键盘还是指针按下触发。
	keyboard := ui.NewSignal(true)
	button := ui.ButtonBase().Key("window-menu").Label(tr("windowMenu")).Tooltip(tr("windowMenu")).
		Style(s.Width(36), s.Height(36), s.NoShrink(true), s.Padding(4), s.Radius(6),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)))
	button.OnPointer(func(event ui.PointerEvent) {
		if event.Kind == ui.PointerPress {
			keyboard.Set(false)
		}
	})
	button.OnKey(func(event ui.KeyEvent) bool {
		if event.Key == ui.KeyEnter || event.Key == ui.KeySpace {
			keyboard.Set(true)
		}
		return false
	})
	button.OnClick(func() {
		if w.openWindowMenu != nil {
			w.openWindowMenu(button.Bounds(), keyboard.Peek())
		}
	})
	button.Children(func() { ui.Image(w.icon).Style(s.Width(28), s.Height(28)) })
}

// popupWindowMenu 在主线程打开菜单；窗口关闭后排队的请求直接丢弃。
func popupWindowMenu(win *mygo.Window, bounds ui.Rect, keyboard bool) {
	if win.IsDestroyed() || win.NativeHandle() == 0 {
		return
	}
	// GDK 的窗口菜单接口需要指针交互序号；键盘激活时直接使用原生控件菜单。
	if (runtime.GOOS != "linux" || !keyboard) && nativeWindowMenu(win, bounds) {
		return
	}
	// 部分 Linux 窗口管理器不支持 GDK 的窗口菜单协议，使用原生控件提供基本操作。
	maximizeLabel := tr("windowMaximize")
	if win.IsMaximized() {
		maximizeLabel = tr("windowRestore")
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: tr("windowMinimize"), Click: func(_ *mygo.MenuItem, win *mygo.Window) { win.Minimize() }},
		{Label: maximizeLabel, Click: func(_ *mygo.MenuItem, win *mygo.Window) { win.ToggleMaximize() }},
		mygo.Separator(),
		{Label: tr("close"), Click: func(_ *mygo.MenuItem, win *mygo.Window) { win.Close() }},
	})
	menu.PopupAt(win, int(bounds.X), int(bounds.Y+bounds.H))
}
