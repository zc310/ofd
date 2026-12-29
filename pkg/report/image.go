package report

import (
	"bytes"
	"errors"

	"github.com/zc310/ofd/pkg/creator/flow"
)

var errEmptyImage = errors.New("报告图片数据不能为空")

// Image 添加内存中的 PNG、JPEG 或 GIF，添加时复制 Data。
// 尺寸以毫米计，默认居中并按比例容纳于给定尺寸及版心内；显式 stretch 可拉伸。
// 图注与图片整体分页。Numbered 为 true 时默认以“图”编号。
func (b *Builder) Image(img flow.Image) {
	if b.err != nil {
		return
	}
	if b.err = b.ctx.Err(); b.err != nil {
		return
	}
	if len(img.Data) == 0 {
		b.err = errEmptyImage
		return
	}
	if img.Fit == "" {
		img.Fit = "contain"
	}
	if img.Numbered && img.CaptionPrefix == "" {
		img.CaptionPrefix = "图"
	}
	if b.err = b.cleanCaption(&img.Caption, &img.CaptionPrefix); b.err != nil {
		return
	}
	img.Data = bytes.Clone(img.Data)
	b.Document.AddImage(img)
}
