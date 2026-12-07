package main

import (
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/windows"
)

func nativeWindowMenu(win *mygo.Window, bounds ui.Rect) bool {
	user32 := windows.NewLazySystemDLL("user32.dll")
	hwnd := win.NativeHandle()
	menu, _, _ := user32.NewProc("GetSystemMenu").Call(hwnd, 0)
	if menu == 0 {
		return false
	}
	// GetClientRect 返回物理像素，MyGo 的内容尺寸和控件坐标使用 DIP。
	var client struct{ Left, Top, Right, Bottom int32 }
	if ok, _, _ := user32.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client))); ok == 0 {
		return false
	}
	scale := float64(client.Right) / float64(max(win.ContentBounds().Width, 1))
	at := struct{ X, Y int32 }{int32(float64(bounds.X) * scale), int32(float64(bounds.Y+bounds.H) * scale)}
	if ok, _, _ := user32.NewProc("ClientToScreen").Call(hwnd, uintptr(unsafe.Pointer(&at))); ok == 0 {
		return false
	}
	maximized, _, _ := user32.NewProc("IsZoomed").Call(hwnd)
	for _, item := range []struct {
		command  uintptr
		disabled bool
	}{
		{0xf120, maximized == 0}, // SC_RESTORE
		{0xf010, maximized != 0}, // SC_MOVE
		{0xf000, maximized != 0}, // SC_SIZE
		{0xf030, maximized != 0}, // SC_MAXIMIZE
	} {
		flags := uintptr(0)
		if item.disabled {
			flags = 1 // MF_GRAYED，按命令 ID 更新。
		}
		_, _, _ = user32.NewProc("EnableMenuItem").Call(menu, item.command, flags)
	}
	// TPM_RETURNCMD | TPM_RIGHTBUTTON：由窗口自身处理系统命令，关闭仍经过 OnClose。
	command, _, _ := user32.NewProc("TrackPopupMenuEx").Call(menu, 0x0102, uintptr(at.X), uintptr(at.Y), hwnd, 0)
	if command != 0 {
		_, _, _ = user32.NewProc("PostMessageW").Call(hwnd, 0x0112, command, 0) // WM_SYSCOMMAND
	}
	return true
}

// initWindowMenu 在 Windows 上不需要：nativeWindowMenu 直接使用系统菜单。
func initWindowMenu(*mygo.Window) {}
