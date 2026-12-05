//go:build cgo

package main

/*
#include "ofd.h"
*/
import "C"

import (
	"bytes"
	"fmt"
	"unsafe"
)

func readConvertOptions(value *C.ofd_convert_options) (convertOptions, error) {
	if value == nil {
		return convertOptions{}, nil
	}
	if value.struct_size < C.sizeof_ofd_convert_options {
		return convertOptions{}, fmt.Errorf("%w：转换选项结构过短", errArgument)
	}
	if value.abi_version != C.OFD_ABI_VERSION {
		return convertOptions{}, fmt.Errorf("%w：不支持 ABI 版本 %d", errArgument, value.abi_version)
	}
	return convertOptions{page: int32(value.page), dpi: float64(value.dpi)}, nil
}

// ofd_convert 在同步调用期间复制输入并完成内存转换。
//
//export ofd_convert
func ofd_convert(input *C.uchar, length C.size_t, from, to *C.char, value *C.ofd_convert_options, callValue *C.ofd_call_options) (result C.ofd_result) { //nolint:nonamedreturns // panic 收尾需修改返回结果。
	defer protect(&result)
	if input == nil || length == 0 || uint64(length) > uint64(int(^uint(0)>>1)) {
		return errorResult(fmt.Errorf("%w：输入缓冲区为空或过大", errArgument))
	}
	o, err := readConvertOptions(value)
	if err != nil {
		return errorResult(err)
	}
	call, err := readCallOptions(callValue)
	if err != nil {
		return errorResult(err)
	}
	// 转换链只持有 Go 内存，不向后台任务传递宿主缓冲区。
	data := bytes.Clone(unsafe.Slice((*byte)(unsafe.Pointer(input)), int(length)))
	output, err := convert(data, C.GoString(from), C.GoString(to), o, call)
	if err != nil {
		return errorResult(err)
	}
	return copyResult(C.OFD_OK, output)
}

// ofd_convert_file 将转换结果写入新文件。
//
//export ofd_convert_file
func ofd_convert_file(input, output, from, to *C.char, value *C.ofd_convert_options, callValue *C.ofd_call_options) (result C.ofd_result) { //nolint:nonamedreturns // panic 收尾需修改返回结果。
	defer protect(&result)
	o, err := readConvertOptions(value)
	if err != nil {
		return errorResult(err)
	}
	call, err := readCallOptions(callValue)
	if err != nil {
		return errorResult(err)
	}
	if err := convertFile(C.GoString(input), C.GoString(output), C.GoString(from), C.GoString(to), o, call); err != nil {
		return errorResult(err)
	}
	return C.ofd_result{}
}
