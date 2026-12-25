// Package media 提供 OFD 包中图像资源的读取和解码能力。
package media

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"

	_ "github.com/dkrisman/gobig2"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
)

// ContentReader 提供读取文件解压后内容的能力。
type ContentReader interface {
	Read(string) ([]byte, error)
}

type contentOpener interface {
	Open(string) (io.ReadCloser, error)
}

// Decode 从包内容读取器中读取并解码栅格图像。
func Decode(reader ContentReader, filename string) (image.Image, error) {
	if reader == nil {
		return nil, fmt.Errorf("图像内容读取器为空")
	}
	if opener, ok := reader.(contentOpener); ok {
		content, err := opener.Open(filename)
		if err != nil {
			return nil, fmt.Errorf("读取图像失败: %w", err)
		}
		return decodeOpenedImage(content)
	}
	data, err := reader.Read(filename)
	if err != nil {
		return nil, fmt.Errorf("读取图像失败: %w", err)
	}
	return decodeImage(bytes.NewReader(data))
}

func decodeImage(reader io.Reader) (image.Image, error) {
	img, _, err := image.Decode(reader)
	return img, err
}

// DecodeBytes 从内存中的图像字节直接解码栅格图像。
func DecodeBytes(data []byte) (image.Image, error) {
	return decodeImage(bytes.NewReader(data))
}

func decodeOpenedImage(reader io.ReadCloser) (image.Image, error) {
	img, decodeErr := decodeImage(reader)
	closeErr := reader.Close()
	if decodeErr != nil {
		return nil, decodeErr
	}
	if closeErr != nil {
		return nil, fmt.Errorf("关闭图像失败: %w", closeErr)
	}
	return img, nil
}
