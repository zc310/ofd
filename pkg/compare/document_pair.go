package compare

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

var errDocumentFormat = errors.New("仅支持 OFD 和 PDF 文件")

// DocumentPair 按页序以 144 DPI 比较两份 OFD 或 PDF，并生成可离线审阅的预览。
// 同格式检查对应的内部结构，跨格式只比较可见页面和提取文字。
// 每份输入先复制为独立快照，后续源文件更新不影响已复制的输入。
func DocumentPair(ctx context.Context, baseline, target string, progress func(PDFProgress)) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paths := []string{baseline, target}
	ofd := [2]bool{}
	for i, path := range paths {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".ofd":
			ofd[i] = true
		case ".pdf":
		default:
			return nil, fmt.Errorf("%w: %q", errDocumentFormat, path)
		}
	}
	options := Options{Visual: true, PageMatch: "number", DPI: 144, previewUnchanged: true, progress: progress}
	if ofd[0] && ofd[1] {
		return Files(ctx, paths, options)
	}
	pdf := PDFOptions{Options: options, Profile: "regression", Structure: !ofd[0] && !ofd[1], OnProgress: progress}
	if pdf.Structure {
		return PDFFiles(ctx, paths, pdf)
	}
	pdf.pagesOnly = true
	pdf, err := NormalizePDFOptions(pdf)
	if err != nil {
		return nil, err
	}
	settings := &PDFSettings{Tools: map[string]string{}}
	pdf.progress("tools", "", 0, 0)
	tools, err := discoverPDFTools(ctx, true, settings)
	if err != nil {
		return nil, err
	}
	env, err := collectEnvironment(ctx, true, true, settings.Tools)
	if err != nil {
		return nil, err
	}
	if err := reserveData(pdf.Options, env); err != nil {
		return nil, err
	}
	applyPDFEnvironment(settings, env)
	var inputs [2]*snapshot
	for i, path := range paths {
		if ofd[i] {
			inputs[i], err = openSnapshot(ctx, path, pdf.Options)
		} else {
			inputs[i], err = openPDFSnapshot(ctx, path, pdf, tools, settings)
		}
		if err != nil {
			return nil, fmt.Errorf("读取 %q: %w", path, err)
		}
		defer inputs[i].close()
	}
	remaining := pdf.MaxTotalPixels
	c, err := compareSnapshots(ctx, inputs[0], inputs[1], pdf.Options, &remaining)
	if err != nil {
		return nil, err
	}
	c.Target = 2
	report := newReport(paths, pdf.Options)
	report.Environment = env
	report.CrossFormat = true
	report.Inputs[0], report.Inputs[1] = inputs[0].input, inputs[1].input
	report.Comparisons = []Comparison{c}
	return report, ctx.Err()
}
