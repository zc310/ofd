package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// macOS 使用原生红黄绿按钮，页头图标仅用于展示。
func nativeWindowMenu(_ *mygo.Window, _ ui.Rect) bool { return false }

// initWindowMenu 在 macOS 上不需要：窗口按钮由系统提供。
func initWindowMenu(*mygo.Window) {}
