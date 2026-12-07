//go:build linux

package compare

import (
	"os"
	"strings"
)

// osVersion 返回发行版名称，例如 “Ubuntu 24.04.3 LTS”。
func osVersion() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(strings.TrimSpace(value), `"`)
		}
	}
	return ""
}
