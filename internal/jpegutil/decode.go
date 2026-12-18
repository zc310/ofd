// Package jpegutil 提供 JPEG 的有限兼容解码。
package jpegutil

import (
	"errors"
	"image"
	"image/jpeg"
	"io"
	"strings"
)

// Decode 在 JPEG 解码因数据结束而失败时尝试补充结束标记。
// 重试仍由解码器校验数据，不能保证恢复截断的图像。
func Decode(reader io.Reader) (image.Image, error) {
	seeker, seekable := reader.(io.Seeker)
	var start int64
	if seekable {
		var seekErr error
		start, seekErr = seeker.Seek(0, io.SeekCurrent)
		seekable = seekErr == nil
	}
	img, err := jpeg.Decode(reader)
	if !errors.Is(err, io.ErrUnexpectedEOF) || !seekable {
		return img, err
	}
	if _, seekErr := seeker.Seek(start, io.SeekStart); seekErr != nil {
		return nil, err
	}
	img, retryErr := jpeg.Decode(io.MultiReader(reader, strings.NewReader("\xff\xd9")))
	if retryErr != nil {
		return nil, err
	}
	return img, nil
}
