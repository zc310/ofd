//go:build ofd_libwebp && cgo && linux

package webpcodec

/*
#cgo LDFLAGS: -lwebp
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <webp/encode.h>

static size_t encode_webp(const uint8_t* rgba, int width, int height, int stride,
                          float quality, uint8_t** output) {
	WebPConfig config;
	WebPPicture picture;
	WebPMemoryWriter writer;
	if (!WebPConfigInit(&config) || !WebPPictureInit(&picture)) {
		return 0;
	}
	config.quality = quality;
	config.method = 0;
	picture.width = width;
	picture.height = height;
	picture.use_argb = 1;
	WebPMemoryWriterInit(&writer);
	picture.writer = WebPMemoryWrite;
	picture.custom_ptr = &writer;
	int ok = WebPPictureImportRGBA(&picture, rgba, stride) && WebPEncode(&config, &picture);
	WebPPictureFree(&picture);
	if (!ok) {
		WebPMemoryWriterClear(&writer);
		return 0;
	}
	*output = writer.mem;
	return writer.size;
}
*/
import "C"

import (
	"errors"
	"image"
	"runtime"
	"unsafe"
)

var (
	errNativeWebPEncode = errors.New("libwebp 编码失败")
	errNativeWebPSize   = errors.New("WebP 编码结果过大")
)

func encodeWebPPixels(img *image.NRGBA) ([]byte, error) {
	var encoded *C.uint8_t
	size := C.encode_webp(
		(*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(img.Pix))),
		C.int(img.Bounds().Dx()), C.int(img.Bounds().Dy()), C.int(img.Stride),
		C.float(webpQuality), &encoded, //nolint:gocritic // cgo 生成的指针检查会触发重复表达式误报。
	)
	runtime.KeepAlive(img)
	if size == 0 || encoded == nil {
		return nil, errNativeWebPEncode
	}
	defer C.WebPFree(unsafe.Pointer(encoded))
	if uint64(size) > uint64(^uint32(0)>>1) {
		return nil, errNativeWebPSize
	}
	return C.GoBytes(unsafe.Pointer(encoded), C.int(size)), nil
}
