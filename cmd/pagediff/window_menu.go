//go:build (linux && !android) || darwin || windows

package main

import (
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (w *window) drawWindowIcon(c *ui.Context) {
	if runtime.GOOS == "darwin" {
		ui.Image(c, w.icon).Size(28, 28).Shrink(0)
		return
	}
	button := ui.ButtonBase(c.Key("window-menu")).Label(tr("windowMenu")).Tooltip(tr("windowMenu")).
		Size(36, 36).Shrink(0).Padding(4).Radius(6)
	keyboard := ui.Local(button, "keyboard", func() bool { return true })
	button.ObserveInput(func(event ui.InputEvent) {
		switch event.Kind { //nolint:exhaustive // 仅记录菜单由键盘还是指针按下触发。
		case ui.InputKeyDown:
			*keyboard = true
		case ui.InputPointerDown:
			*keyboard = false
		}
	})
	switch {
	case button.PressedInside():
		button.Background(c.Theme().SurfacePressed)
	case button.Hovered():
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { ui.Image(c, w.icon).Size(28, 28) })
	if button.Clicked() && w.openWindowMenu != nil {
		w.openWindowMenu(button.Bounds(), *keyboard)
	}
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
