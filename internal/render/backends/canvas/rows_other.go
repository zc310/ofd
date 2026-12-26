//go:build !amd64 || purego

package canvas

func useVectorRows() bool { return false }

func scaleRowAVX2(row []linearPixel, src []byte, xs []axisSample) {
	scaleNRGBARow(row, src, xs)
}

func blendRowAVX2(dst []byte, top, bottom []linearPixel, v float64) {
	blendNRGBARows(dst, top, bottom, v)
}

func blendOpaqueRowAVX2(dst []byte, top, bottom []linearPixel, v float64) {
	blendNRGBARows(dst, top, bottom, v)
}
