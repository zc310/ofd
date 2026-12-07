//go:build linux && !android

package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// GDK/GTK 4 常量。
const (
	gdkButtonPress   = 2 // GdkEventType 中 GDK_MOTION_NOTIFY 之后
	gtkPhaseCapture  = 1
	gtkPrimaryButton = 1
)

// windowMenuPress 保存最近一次主键按下事件，供 gdk_toplevel_show_window_menu 使用。
// GTK 4 没有公开构造 GdkEvent 的接口，只能记录真实输入事件。
//
//nolint:gochecknoglobals // GTK 回调与菜单处理之间共享最近一次事件。
var windowMenuPress struct {
	mu    sync.Mutex
	event uintptr
}

// initWindowMenu 安装只观察、不消费事件的 GTK 4 控制器，记录按下事件。
// 左上角图标再用它请求窗口管理器的系统菜单。
func initWindowMenu(win *mygo.Window) {
	if win == nil {
		return
	}
	gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return
	}
	var controllerNew func() uintptr
	var setPhase func(uintptr, int32)
	var addController func(uintptr, uintptr)
	var connectData func(uintptr, string, uintptr, uintptr, uintptr, int32) uint64
	var eventType func(uintptr) int32
	var button func(uintptr) uint32
	var eventRef func(uintptr) uintptr
	var eventUnref func(uintptr)
	for _, binding := range []struct {
		library uintptr
		name    string
		fn      any
	}{
		{gtk, "gtk_event_controller_legacy_new", &controllerNew},
		{gtk, "gtk_event_controller_set_propagation_phase", &setPhase},
		{gtk, "gtk_widget_add_controller", &addController},
		{gobject, "g_signal_connect_data", &connectData},
		{gtk, "gdk_event_get_event_type", &eventType},
		{gtk, "gdk_button_event_get_button", &button},
		{gtk, "gdk_event_ref", &eventRef},
		{gtk, "gdk_event_unref", &eventUnref},
	} {
		address, err := purego.Dlsym(binding.library, binding.name)
		if err != nil {
			return
		}
		purego.RegisterFunc(binding.fn, address)
	}
	observe := purego.NewCallback(func(_ uintptr, event uintptr, _ uintptr) int32 {
		if event != 0 && eventType(event) == gdkButtonPress && button(event) == gtkPrimaryButton {
			windowMenuPress.mu.Lock()
			if windowMenuPress.event != 0 {
				eventUnref(windowMenuPress.event)
			}
			windowMenuPress.event = eventRef(event)
			windowMenuPress.mu.Unlock()
		}
		return 0 // 不消费事件，界面照常处理。
	})
	controller := controllerNew()
	if controller == 0 {
		return
	}
	setPhase(controller, gtkPhaseCapture)
	connectData(controller, "event", observe, 0, 0, 0)
	addController(win.NativeHandle(), controller)
}

// nativeWindowMenu 使用最近一次按下事件请求窗口管理器显示系统窗口菜单。
// 事件不可用、窗口不是顶层或窗口管理器不支持时返回 false，由调用方回退到窗口内菜单。
func nativeWindowMenu(win *mygo.Window, _ ui.Rect) bool {
	if win == nil {
		return false
	}
	windowMenuPress.mu.Lock()
	event := windowMenuPress.event
	windowMenuPress.event = 0
	windowMenuPress.mu.Unlock()
	if event == 0 {
		return false
	}
	gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return false
	}
	gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return false
	}
	var widgetGetNative func(uintptr) uintptr
	var nativeGetSurface func(uintptr) uintptr
	var toplevelGetType func() uintptr
	var instanceCast func(uintptr, uintptr) uintptr
	var showWindowMenu func(uintptr, uintptr) int32
	var eventUnref func(uintptr)
	for _, binding := range []struct {
		library uintptr
		name    string
		fn      any
	}{
		{gtk, "gtk_widget_get_native", &widgetGetNative},
		{gtk, "gtk_native_get_surface", &nativeGetSurface},
		{gtk, "gdk_toplevel_get_type", &toplevelGetType},
		{gobject, "g_type_check_instance_cast", &instanceCast},
		{gtk, "gdk_toplevel_show_window_menu", &showWindowMenu},
		{gtk, "gdk_event_unref", &eventUnref},
	} {
		address, err := purego.Dlsym(binding.library, binding.name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(binding.fn, address)
	}
	defer eventUnref(event)
	native := widgetGetNative(win.NativeHandle())
	if native == 0 {
		return false
	}
	surface := nativeGetSurface(native)
	if surface == 0 {
		return false
	}
	toplevel := instanceCast(surface, toplevelGetType())
	if toplevel == 0 {
		return false
	}
	return showWindowMenu(toplevel, event) != 0
}
