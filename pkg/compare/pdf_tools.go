package compare

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type pdfTools struct {
	info, text, render string
}

func discoverPDFTools(ctx context.Context, visual bool, settings *PDFSettings) (pdfTools, error) {
	var tools pdfTools
	required := []struct {
		name string
		path *string
	}{{"pdfinfo", &tools.info}, {"pdftotext", &tools.text}}
	if visual {
		required = append(required, struct {
			name string
			path *string
		}{"pdftoppm", &tools.render})
	}
	for _, tool := range required {
		filename, err := exec.LookPath(tool.name)
		if err != nil {
			return tools, fmt.Errorf("缺少 %s，请安装 Poppler 并加入 PATH: %w", tool.name, err)
		}
		*tool.path = filename
		data, log, err := runPDFTool(ctx, filename, 64<<10, "-v")
		if err != nil {
			return tools, err
		}
		settings.Tools[tool.name] = strings.SplitN(strings.TrimSpace(string(data)+"\n"+log), "\n", 2)[0]
	}
	settings.FontNote = "未获取系统字体目录；复现比较时请固定字体环境"
	if fontList, err := exec.LookPath("fc-list"); err == nil {
		data, _, err := runPDFTool(ctx, fontList, 8<<20, "--format", "%{family}\t%{style}\n")
		if ctx.Err() != nil {
			return tools, ctx.Err()
		}
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			sort.Strings(lines)
			settings.FontCatalogSHA256 = digest([]byte(strings.Join(lines, "\n")))
			settings.FontNote = "字体摘要覆盖 Fontconfig 的字体家族与样式列表，不包含字体文件字节"
		}
	}
	return tools, ctx.Err()
}

// 外部工具的标准输出设硬上限；诊断只保留前 64 KiB，避免损坏输入造成无界积累。
func runPDFTool(ctx context.Context, tool string, limit int64, args ...string) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	var output bytes.Buffer
	log := pdfDiagnosticWriter{}
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = 2 * time.Second
	cmd.Stdout = budgetWriter{&output, &byteBudget{remaining: limit, label: "PDF 工具输出"}}
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		return nil, log.String(), fmt.Errorf("%s 执行失败: %w: %s", tool, err, log.String())
	}
	return output.Bytes(), log.String(), ctx.Err()
}

type pdfDiagnosticWriter struct{ bytes.Buffer }

func (w *pdfDiagnosticWriter) Write(data []byte) (int, error) {
	size := min(len(data), max(0, 64<<10-w.Len()))
	_, _ = w.Buffer.Write(data[:size])
	return len(data), nil
}
