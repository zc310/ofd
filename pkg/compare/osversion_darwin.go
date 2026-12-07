//go:build darwin

package compare

import (
	"os"
	"strings"
)

// osVersion 返回 macOS 产品版本，例如 “macOS 15.1”。
func osVersion() string {
	data, err := os.ReadFile("/System/Library/CoreServices/SystemVersion.plist")
	if err != nil {
		return ""
	}
	text := string(data)
	_, rest, ok := strings.Cut(text, "<key>ProductVersion</key>")
	if !ok {
		return ""
	}
	_, rest, ok = strings.Cut(rest, "<string>")
	if !ok {
		return ""
	}
	version, _, _ := strings.Cut(rest, "</string>")
	version = strings.TrimSpace(version)
	if version == "" {
		return ""
	}
	return "macOS " + version
}
