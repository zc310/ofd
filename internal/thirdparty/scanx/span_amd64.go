//go:build !purego

package scanx

import "golang.org/x/sys/cpu"

func tryFillSpan(pix []byte, rgba uint32) bool {
	if !cpu.X86.HasAVX2 || len(pix) < 32 {
		return false
	}
	fillSpan(pix, rgba)
	return true
}

func blendSpanPrefix(pix []byte, a uint32, fg [4]uint32) int {
	if !cpu.X86.HasAVX2 || len(pix) < 16 {
		return 0
	}
	n := len(pix) &^ 15
	blendSpan(pix[:n], a, fg)
	return n
}

// fillSpan 要求至少 32 字节，长度为像素大小的整数倍。
//
//go:noescape
func fillSpan(pix []byte, rgba uint32)

// blendSpan 每次处理四个像素，尾部不足四个的部分由调用者处理。
//
//go:noescape
func blendSpan(pix []byte, a uint32, fg [4]uint32)
