//go:build !purego

package canvas

import "golang.org/x/sys/cpu"

func useVectorRows() bool { return cpu.X86.HasAVX2 }

// 仅供 scaleNRGBAOver 使用；xs 由 bilinearAxis 生成，目标行与采样数相同。
//
//go:noescape
func scaleRowAVX2(row []linearPixel, src []byte, xs []axisSample)

//go:noescape
func blendRowAVX2(dst []byte, top, bottom []linearPixel, v float64)

//go:noescape
func blendOpaqueRowAVX2(dst []byte, top, bottom []linearPixel, v float64)
