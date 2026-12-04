//go:build linux && !android

package main

import (
	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// windowMenuButtonEvent 对应 GTK 3 公开的 GdkEventButton 布局。
type windowMenuButtonEvent struct {
	Type         int32
	Window       uintptr
	SendEvent    int8
	Time         uint32
	X, Y         float64
	Axes         uintptr
	State        uint32
	Button       uint32
	Device       uintptr
	RootX, RootY float64
}

func nativeWindowMenu(win *mygo.Window, bounds ui.Rect) bool {
	library, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return false
	}
	defer func() { _ = purego.Dlclose(library) }()
	var widgetWindow, widgetDisplay, defaultSeat, seatPointer, objectRef, binChild func(uintptr) uintptr
	var translate func(uintptr, uintptr, int32, int32, *int32, *int32) int32
	var rootCoords func(uintptr, int32, int32, *int32, *int32)
	var eventNew func(int32) *windowMenuButtonEvent
	var eventFree func(*windowMenuButtonEvent)
	var eventDevice func(*windowMenuButtonEvent, uintptr)
	var showMenu func(uintptr, *windowMenuButtonEvent) int32
	for _, binding := range []struct {
		name string
		fn   any
	}{
		{"gtk_widget_get_window", &widgetWindow},
		{"gtk_widget_get_display", &widgetDisplay},
		{"gdk_display_get_default_seat", &defaultSeat},
		{"gdk_seat_get_pointer", &seatPointer},
		{"g_object_ref", &objectRef},
		{"gtk_bin_get_child", &binChild},
		{"gtk_widget_translate_coordinates", &translate},
		{"gdk_window_get_root_coords", &rootCoords},
		{"gdk_event_new", &eventNew},
		{"gdk_event_free", &eventFree},
		{"gdk_event_set_device", &eventDevice},
		{"gdk_window_show_window_menu", &showMenu},
	} {
		address, err := purego.Dlsym(library, binding.name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(binding.fn, address)
	}
	handle := win.NativeHandle()
	gdkWindow := widgetWindow(handle)
	seat := defaultSeat(widgetDisplay(handle))
	if gdkWindow == 0 || seat == 0 {
		return false
	}
	device := seatPointer(seat)
	if device == 0 {
		return false
	}
	x, y := int32(bounds.X), int32(bounds.Y+bounds.H)
	if child := binChild(handle); child != 0 {
		translate(child, handle, x, y, &x, &y)
	}
	var rootX, rootY int32
	rootCoords(gdkWindow, x, y, &rootX, &rootY)
	// MyGo 在下一帧报告点击，此时 GTK 当前事件已释放；GDK 从设备读取最近的交互序号。
	event := eventNew(4) // GDK_BUTTON_PRESS
	if event == nil {
		return false
	}
	defer eventFree(event)
	event.Window = objectRef(gdkWindow)
	event.Button = 1
	event.X, event.Y = float64(x), float64(y)
	event.RootX, event.RootY = float64(rootX), float64(rootY)
	eventDevice(event, device)
	return showMenu(gdkWindow, event) != 0
}
