//go:build !amd64 || purego

package scanx

func tryFillSpan([]byte, uint32) bool { return false }

func blendSpanPrefix([]byte, uint32, [4]uint32) int { return 0 }
