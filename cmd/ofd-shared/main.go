//go:build cgo

// Command ofd-shared 将 OFD 能力通过 C ABI 提供给 Rust 等语言。
// 使用 go build -buildmode=c-shared 构建，不作为命令行工具运行。
//
//nolint:nonamedreturns // panic 收尾需修改返回结果；cgo 生成的包装函数也使用具名返回值。
package main

/*
#include <stdlib.h>
#include <string.h>
#include "ofd.h"

// 使用 C 分配器管理跨语言结果，分配失败时保留可返回的错误状态。
static inline ofd_result ofd_copy_result(int32_t status, void *data, size_t len) {
    ofd_result result = {0};
    result.status = status;
    if (status == OFD_OK && len == 0) {
        return result;
    }
    unsigned char *copy = (unsigned char *)malloc(len + 1);
    if (copy == NULL) {
        result.status = OFD_INTERNAL_ERROR;
        return result;
    }
    if (len != 0) {
        memcpy(copy, data, len);
    }
    copy[len] = 0;
    if (status == OFD_OK) {
        result.data = copy;
        result.len = len;
    } else {
        result.message = (char *)copy;
    }
    return result;
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"github.com/zc310/ofd/internal/version"
)

func main() {}

func readCallOptions(value *C.ofd_call_options) (callOptions, error) {
	if value == nil {
		return callOptions{}, nil
	}
	if value.struct_size < C.sizeof_ofd_call_options {
		return callOptions{}, fmt.Errorf("%w：通用调用选项结构过短", errArgument)
	}
	if value.abi_version != C.OFD_ABI_VERSION {
		return callOptions{}, fmt.Errorf("%w：不支持 ABI 版本 %d", errArgument, value.abi_version)
	}
	return callOptions{
		timeoutMS:   uint64(value.timeout_ms),
		cancelToken: uint64(value.cancel_token),
	}, nil
}

func errorResult(err error) C.ofd_result {
	code := C.int32_t(C.OFD_PROCESSING_FAILED)
	var pathError *os.PathError
	switch {
	case errors.Is(err, errArgument):
		code = C.OFD_INVALID_ARGUMENT
	case errors.Is(err, errUnsupported):
		code = C.OFD_UNSUPPORTED
	case errors.Is(err, context.Canceled):
		code = C.OFD_CANCELLED
	case errors.Is(err, context.DeadlineExceeded):
		code = C.OFD_DEADLINE_EXCEEDED
	case errors.As(err, &pathError):
		code = C.OFD_IO_ERROR
	}
	return copyResult(code, []byte(err.Error()))
}

// 捕获同步调用中的 panic，避免其越过 FFI 边界终止宿主。
func protect(result *C.ofd_result) {
	if value := recover(); value != nil {
		*result = copyResult(C.OFD_INTERNAL_ERROR, []byte(fmt.Sprintf("处理发生内部错误：%v", value)))
	}
}

func copyResult(status C.int32_t, data []byte) C.ofd_result {
	return C.ofd_copy_result(status, unsafe.Pointer(unsafe.SliceData(data)), C.size_t(len(data)))
}

// ofd_abi_version 返回 C 接口版本，与发行版本分别管理。
//
//export ofd_abi_version
func ofd_abi_version() C.uint32_t { return C.OFD_ABI_VERSION }

// ofd_capabilities 返回当前共享库实际提供的能力位。
//
//export ofd_capabilities
func ofd_capabilities() C.uint64_t { return C.OFD_CAP_CONVERTER }

// ofd_version 返回当前发行版本。
//
//export ofd_version
func ofd_version() (result C.ofd_result) {
	defer protect(&result)
	return copyResult(C.OFD_OK, []byte(version.Version))
}

// ofd_result_free 释放结果拥有的 C 内存，不保留任何指针。
//
//export ofd_result_free
func ofd_result_free(result C.ofd_result) {
	C.free(unsafe.Pointer(result.data))
	C.free(unsafe.Pointer(result.message))
}

// ofd_cancel_new 创建不可复位的取消令牌。
//
//export ofd_cancel_new
func ofd_cancel_new() C.uint64_t { return C.uint64_t(newToken()) }

// ofd_cancel 取消使用此令牌的所有转换。
//
//export ofd_cancel
func ofd_cancel(token C.uint64_t) { cancelToken(uint64(token), false) }

// ofd_cancel_free 取消任务并释放令牌注册项。
//
//export ofd_cancel_free
func ofd_cancel_free(token C.uint64_t) { cancelToken(uint64(token), true) }
