package main

import (
	"log/slog"
	"syscall"
	"unsafe"

	"gioui.org/app"
)

var (
	iconUser32             = syscall.NewLazyDLL("user32.dll")               //nolint:gochecknoglobals // 系统过程按进程缓存。
	createIconFromResource = iconUser32.NewProc("CreateIconFromResourceEx") //nolint:gochecknoglobals
	postIconMessage        = iconUser32.NewProc("PostMessageW")             //nolint:gochecknoglobals
	destroyWindowIcon      = iconUser32.NewProc("DestroyIcon")              //nolint:gochecknoglobals
)

type viewerWindowIcon struct {
	small, large uintptr
}

func (i *viewerWindowIcon) set(event app.ViewEvent) {
	view, ok := event.(app.Win32ViewEvent)
	if !ok || view.HWND == 0 || i.small != 0 || i.large != 0 {
		return
	}
	create := func(size uintptr) uintptr {
		handle, _, err := createIconFromResource.Call(
			uintptr(unsafe.Pointer(&viewerIconData[0])), uintptr(len(viewerIconData)),
			1, 0x00030000, size, size, 0,
		)
		if handle == 0 {
			slog.Warn("设置 Windows 窗口图标失败", "error", err)
		}
		return handle
	}
	i.small, i.large = create(16), create(32)
	const wmSetIcon = 0x0080
	// Gio 等待应用处理视图事件；同步发送消息会与窗口线程互相等待。
	if i.small != 0 {
		if ok, _, err := postIconMessage.Call(view.HWND, wmSetIcon, 0, i.small); ok == 0 {
			slog.Warn("投递 Windows 小图标失败", "error", err)
		}
	}
	if i.large != 0 {
		if ok, _, err := postIconMessage.Call(view.HWND, wmSetIcon, 1, i.large); ok == 0 {
			slog.Warn("投递 Windows 大图标失败", "error", err)
		}
	}
}

func (i *viewerWindowIcon) close() {
	if i.small != 0 {
		_, _, _ = destroyWindowIcon.Call(i.small)
	}
	if i.large != 0 {
		_, _, _ = destroyWindowIcon.Call(i.large)
	}
}
