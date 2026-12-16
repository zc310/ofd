//go:build !windows

package main

import "gioui.org/app"

type viewerWindowIcon struct{}

func (*viewerWindowIcon) set(app.ViewEvent) {}
func (*viewerWindowIcon) close()            {}
