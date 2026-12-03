//go:build linux && !android

package main

import (
	"fmt"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

const applicationID = "io.github.zc310.pagediff"

// MyGo 使用 GTK 的程序名作为桌面标识，X11 类名在 GTK 初始化后、创建窗口前设置。
func runDesktop(ready func()) error {
	library, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("%s: %w", tr("loadGTK"), err)
	}
	defer func() { _ = purego.Dlclose(library) }()
	var setProgramName, setProgramClass func(string)
	for _, binding := range []struct {
		name string
		fn   *func(string)
	}{{"g_set_prgname", &setProgramName}, {"gdk_set_program_class", &setProgramClass}} {
		address, err := purego.Dlsym(library, binding.name)
		if err != nil {
			return fmt.Errorf("%s: %w", tr("setDesktopIdentity", "name", binding.name), err)
		}
		purego.RegisterFunc(binding.fn, address)
	}
	setProgramName(applicationID)
	mygo.App.WhenReady(func() {
		setProgramClass(applicationID)
		ready()
	})
	return mygo.App.Run()
}
