package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// macOS 使用原生红黄绿按钮，页头图标仅用于展示。
func nativeWindowMenu(_ *mygo.Window, _ ui.Rect) bool { return false }
