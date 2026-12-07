//go:build (linux && !android) || darwin || windows

package main

import (
	"os/exec"
	"strings"
)

// detectPDFBackend 仅在启动时检查工具是否可发现，不执行外部程序或初始化 PDFium。
func (w *window) detectPDFBackend() {
	var missing []string
	for _, tool := range []string{"pdftotext", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			missing = append(missing, tool)
		}
	}
	if len(missing) == 0 {
		return
	}
	if err := w.session.setPDFBackend("pdfium"); err != nil {
		w.setStatus(errorMessage(err))
		return
	}
	w.backendNotice = msg("pdfBackendAutoSelected", "tools", strings.Join(missing, ", "))
	w.changed()
}
