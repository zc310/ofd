//go:build !ofd_libwebp || !cgo || !linux

package webpcodec

import (
	"bytes"
	"fmt"
	"image"

	"github.com/kolesa-team/go-webp/v2/encoder"
)

func encodeWebPPixels(img *image.NRGBA) ([]byte, error) {
	options, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, webpQuality)
	if err != nil {
		return nil, fmt.Errorf("WebP 编码配置失败: %w", err)
	}
	options.Method = 0
	enc, err := encoder.NewEncoder(img, options)
	if err != nil {
		return nil, fmt.Errorf("初始化 WebP 编码器失败: %w", err)
	}
	defer enc.Release()
	var output bytes.Buffer
	if err := enc.Encode(&output); err != nil {
		return nil, fmt.Errorf("WebP 编码失败: %w", err)
	}
	return output.Bytes(), nil
}
