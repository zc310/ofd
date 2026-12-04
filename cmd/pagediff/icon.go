//go:build (linux && !android) || darwin || windows

package main

import (
	"bytes"
	_ "embed"
	"image/color"
	"image/png"

	"github.com/egoist/mygo/ui"
)

//go:embed share/io.github.zc310.pagediff.svg
var appIconSVG []byte

// 同一份 SVG 用于页头、关于弹层和桌面图标，窗口管理器使用它的 PNG 版本。
func loadAppIcon() (*ui.SVG, []byte, error) {
	icon, err := ui.ParseSVG(appIconSVG)
	if err != nil {
		return nil, nil, err
	}
	var data bytes.Buffer
	if err := png.Encode(&data, icon.Image(256, 256, color.NRGBA{A: 255})); err != nil {
		return nil, nil, err
	}
	return icon, data.Bytes(), nil
}
