//go:build linux && !android

package main

import (
	"fmt"
	"os"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

const applicationID = "io.github.zc310.pagediff"

// runDesktop 在 GTK 初始化前设置程序名，并在窗口系统就绪后设置 X11 窗口类。
// MyGo 1.0 在 Linux 上使用 GTK 4，同一进程不能再加载 GTK 3。
func runDesktop(ready func()) error {
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadGTK"), err)
	}
	var setProgramName func(string)
	address, err := purego.Dlsym(glib, "g_set_prgname")
	if err != nil {
		return fmt.Errorf("%s: %w", tr("setDesktopIdentity", "name", "g_set_prgname"), err)
	}
	purego.RegisterFunc(&setProgramName, address)
	setProgramName(applicationID)
	mygo.App.WhenReady(func() {
		if err := setProgramClass(); err != nil {
			// 窗口系统身份是尽力而为，不阻止界面打开。
			fmt.Fprintln(os.Stderr, err)
		}
		ready()
	})
	return mygo.App.Run()
}

// setProgramClass 在 X11 上把窗口类设为应用 ID，与桌面入口的 StartupWMClass 对应。
// GTK 4 只在 X11 后端提供该设置，Wayland 使用程序名作为应用 ID。
func setProgramClass() error {
	gtk, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadGTK"), err)
	}
	defer func() { _ = purego.Dlclose(gtk) }()
	gobject, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadGTK"), err)
	}
	defer func() { _ = purego.Dlclose(gobject) }()
	var displayGetDefault, x11DisplayGetType func() uintptr
	var typeCheckInstanceIsA func(uintptr, uintptr) int32
	var setClass func(uintptr, string)
	for _, binding := range []struct {
		library uintptr
		name    string
		fn      any
	}{
		{gtk, "gdk_display_get_default", &displayGetDefault},
		{gtk, "gdk_x11_display_get_type", &x11DisplayGetType},
		{gobject, "g_type_check_instance_is_a", &typeCheckInstanceIsA},
		{gtk, "gdk_x11_display_set_program_class", &setClass},
	} {
		address, err := purego.Dlsym(binding.library, binding.name)
		if err != nil {
			return fmt.Errorf("%s: %w", tr("setDesktopIdentity", "name", binding.name), err)
		}
		purego.RegisterFunc(binding.fn, address)
	}
	display := displayGetDefault()
	if display == 0 || typeCheckInstanceIsA(display, x11DisplayGetType()) == 0 {
		return nil
	}
	setClass(display, applicationID)
	return nil
}
