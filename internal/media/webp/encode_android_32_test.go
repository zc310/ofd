//go:build android && (arm || 386) && (!ofd_libwebp || !cgo)

package webpcodec

import (
	"image"
	"io"
	"strings"
	"testing"
)

func TestAndroid32ReportsWebPEncodingUnavailable(t *testing.T) {
	err := Encode(io.Discard, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	if err == nil || !strings.Contains(err.Error(), "32 位 Android 暂不支持 WebP 编码") {
		t.Fatalf("WebP 编码错误 = %v", err)
	}
}
