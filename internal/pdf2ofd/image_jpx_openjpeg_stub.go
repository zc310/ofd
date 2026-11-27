//go:build !openjpeg || !cgo || !linux

package pdf2ofd

import (
	"errors"

	"seehuhn.de/go/jpx"
)

func decodeJPXOpenJPEG([]byte) (*jpx.Image, error) {
	return nil, errors.New("OpenJPEG 后端未启用；Linux 需安装 libopenjp2 开发文件，并使用 CGO_ENABLED=1 和 -tags openjpeg 构建")
}
