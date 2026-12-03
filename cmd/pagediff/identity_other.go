//go:build darwin || windows

package main

import (
	"os"
	"runtime"

	"github.com/egoist/mygo"
)

func runDesktop(ready func()) error {
	if runtime.GOOS == "darwin" {
		// Finder 启动的应用通常没有 Homebrew 的 PATH。
		path := os.Getenv("PATH")
		_ = os.Setenv("PATH", path+string(os.PathListSeparator)+"/opt/homebrew/bin:/usr/local/bin")
	}
	mygo.App.WhenReady(ready)
	return mygo.App.Run()
}
