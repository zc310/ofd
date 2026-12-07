//go:build !windows && !linux && !darwin

package compare

// osVersion 在未知平台上不提供系统版本。
func osVersion() string { return "" }
