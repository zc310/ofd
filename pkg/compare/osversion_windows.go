//go:build windows

package compare

import "golang.org/x/sys/windows"

// osVersion 返回 Windows 产品名和内部版本号。
func osVersion() string {
	v := windows.RtlGetVersion()
	if v == nil {
		return ""
	}
	return windowsVersionLabel(v.MajorVersion, v.MinorVersion, v.BuildNumber)
}
