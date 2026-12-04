// Command pdf-compare 比较 PDF 版本并生成离线审阅和自动回归报告。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/internal/version"
	"github.com/zc310/ofd/pkg/compare"
)

var errUsage = errors.New("参数错误")

func usageError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errUsage, fmt.Sprintf(format, args...))
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return runContext(ctx, args, stdout, stderr)
}

func runContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	options := compare.PDFOptions{Visual: true}
	var output, format, jsonOutput string
	var ignore []string
	var timeout time.Duration
	var progress bool
	baseline := 1
	failOnDifference, showVersion := false, false
	executed, usageErr, different := false, false, false
	cmd := &cobra.Command{
		Use:           "pdf-compare [flags] baseline.pdf other.pdf [more.pdf...]",
		Short:         "比较 PDF 文字、页面与画面，支持人工审阅和自动回归",
		SilenceErrors: true, SilenceUsage: true,
		Args: func(_ *cobra.Command, paths []string) error {
			if !showVersion && len(paths) < 2 {
				return usageError("至少需要两份 PDF 文件")
			}
			return nil
		},
	}
	cmd.SetOut(stdout)

	cmd.SetErr(stderr)
	cmd.SetArgs(args)
	flags := cmd.Flags()
	flags.StringVarP(&output, "output", "o", "", "报告文件；省略或 - 写标准输出")
	flags.StringVar(&format, "format", "", "text、markdown、json、html；默认按输出扩展名推断")
	flags.StringVar(&jsonOutput, "json-output", "", "额外写出 JSON 报告，复用同一次比较")
	flags.StringVar(&options.Profile, "profile", "review", "比较模式：review 或 regression")
	flags.StringVar(&options.Backend, "pdf-backend", "poppler", "PDF 文字与渲染后端：poppler 或 pdfium")
	flags.IntVar(&baseline, "baseline", 1, "基准在输入参数中的序号，从 1 开始")
	flags.StringVar(&options.PageMatch, "page-match", "", "auto 或 number；审阅默认 auto，回归默认 number")
	flags.StringVar(&options.PageMap, "page-map", "", "手工页映射，例如 2:3,4:5；需使用 auto 匹配")
	flags.StringVar(&options.Pages, "pages", "", "各输入参与比较的页码，例如 1-3,5")
	flags.BoolVar(&options.Visual, "visual", true, "同时比较画面；false 跳过画面渲染")
	flags.BoolVar(&options.Structure, "structure", false, "比较所选页面的 PDF 指令和引用资源")
	flags.Float64Var(&options.DPI, "dpi", 0, "渲染 DPI，10–300；审阅默认 96，回归默认 144")
	flags.IntVar(&options.PixelTolerance, "pixel-tolerance", 0, "RGB 每通道容差，0–255；独立保留文字差异")
	flags.IntVar(&options.MinRegionPixels, "min-region-pixels", 1, "视觉区域最小变化像素数；仅过滤展示")
	flags.StringArrayVar(&ignore, "ignore-region", nil, "忽略区域 页码:x,y,宽,高，单位毫米；页码 0 为全部页，可重复")
	flags.Int64Var(&options.MaxInputBytes, "max-input-bytes", 512<<20, "每份输入 PDF 的字节上限")
	flags.Int64Var(&options.MaxTextBytes, "max-text-bytes", 8<<20, "每页文字提取输出的字节上限")
	flags.IntVar(&options.MaxPages, "max-pages", 10000, "每份输入的页数上限，最多 10000")
	flags.Int64Var(&options.MaxPagePixels, "max-page-pixels", 10_000_000, "单页及配对范围的像素上限")
	flags.Int64Var(&options.MaxTotalPixels, "max-total-pixels", 1_000_000_000, "累计实际渲染像素上限")
	flags.Int64Var(&options.MaxPreviewBytes, "max-preview-bytes", 64<<20, "累计预览 PNG 字节上限")
	flags.Int64Var(&options.MaxReportBytes, "max-report-bytes", 256<<20, "报告数据和每份输出的字节上限")
	flags.Int64Var(&options.BaselineCacheBytes, "baseline-cache-bytes", 64<<20, "多目标基准页缓存字节数；-1 禁用")
	flags.BoolVar(&failOnDifference, "fail-on-difference", false, "存在差异时返回 1；回归模式默认启用，可显式设为 false")
	flags.BoolVar(&progress, "progress", false, "向标准错误显示当前文件、页码和处理阶段")
	flags.DurationVar(&timeout, "timeout", 0, "比较与报告写入的总超时，例如 30s、5m；0 不限制")
	flags.BoolVarP(&showVersion, "version", "v", false, "输出工具版本")
	cmd.RunE = func(_ *cobra.Command, paths []string) error {
		executed = true
		if showVersion {
			_, err := fmt.Fprintln(stdout, version.Version)
			return err
		}
		usageErr = true
		if timeout < 0 {
			return usageError("超时必须为非负时长")
		}
		if baseline < 1 || baseline > len(paths) {
			return usageError("基准文件序号超出范围")
		}
		options.Baseline = baseline - 1
		if format == "" {
			format = reportFormat(output)
		}
		format = strings.ToLower(strings.TrimSpace(format))
		switch format {
		case "text", "markdown", "json", "html":
		default:
			return usageError("不支持的报告格式 %q", format)
		}
		for _, spec := range ignore {
			region, err := parseIgnoreRegion(spec)
			if err != nil {
				return err
			}
			options.IgnoreRegions = append(options.IgnoreRegions, region)
		}
		var err error
		options, err = compare.NormalizePDFOptions(options)
		if err != nil {
			return err
		}
		if err := validateOutputs(paths, output, jsonOutput); err != nil {
			return err
		}
		if !flags.Changed("fail-on-difference") {
			failOnDifference = options.Profile == "regression"
		}
		usageErr = false
		taskCtx := ctx
		if timeout > 0 {
			var cancel context.CancelFunc
			taskCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		if progress {
			options.OnProgress = func(event compare.PDFProgress) { writeProgress(stderr, event, options.Backend) }
		}
		report, err := compare.PDFFiles(taskCtx, paths, options)
		if err != nil {
			return err
		}
		if jsonOutput != "" {
			if progress {
				writeProgress(stderr, compare.PDFProgress{Stage: "report", Path: jsonOutput}, options.Backend)
			}
			if err := writeReportFile(taskCtx, jsonOutput, report, "json"); err != nil {
				return err
			}
		}
		if progress {
			writeProgress(stderr, compare.PDFProgress{Stage: "report", Path: output}, options.Backend)
		}
		if output == "" || output == "-" {
			err = compare.WriteReport(reportContextWriter{w: stdout, err: taskCtx.Err}, report, format)
		} else {
			err = writeReportFile(taskCtx, output, report, format)
		}
		if err != nil {
			return err
		}
		if failOnDifference {
			for _, comparison := range report.Comparisons {
				different = different || !comparison.Equal || comparison.AllChecksEqual != nil && !*comparison.AllChecksEqual
			}
		}
		if err := taskCtx.Err(); err != nil {
			return err
		}
		if progress {
			writeProgress(stderr, compare.PDFProgress{Stage: "done"}, options.Backend)
		}
		return nil
	}
	if err := cmd.ExecuteContext(ctx); err != nil {
		if timeout > 0 && errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("处理超时（上限 %s）: %w", timeout, err)
		}
		_, _ = fmt.Fprintln(stderr, "pdf-compare:", err)
		if !executed || usageErr || errors.Is(err, errUsage) {
			return 2
		}
		return 3
	}
	if different {
		return 1
	}
	return 0
}

func writeProgress(w io.Writer, event compare.PDFProgress, backend string) {
	tools := "检查 Poppler"
	if backend == "pdfium" {
		tools = "初始化 PDFium"
	}
	stage := map[string]string{
		"tools": tools, "snapshot": "读取输入", "inspect": "检查文档",
		"text": "提取文字", "compare": "比较页面", "render": "渲染页面",
		"structure": "读取 PDF 结构",
		"report":    "写入报告", "done": "完成",
	}[event.Stage]
	_, _ = fmt.Fprintf(w, "pdf-compare: %s", stage)
	if event.Path != "" {
		_, _ = fmt.Fprintf(w, " · %q", event.Path)
	}
	if event.Page > 0 {
		_, _ = fmt.Fprintf(w, " · 第 %d/%d 页", event.Page, event.Pages)
	}
	_, _ = fmt.Fprintln(w)
}

type reportContextWriter struct {
	w   io.Writer
	err func() error
}

func (w reportContextWriter) Write(data []byte) (int, error) {
	if err := w.err(); err != nil {
		return 0, err
	}
	return w.w.Write(data)
}

func reportFormat(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".html", ".htm":
		return "html"
	case ".json":
		return "json"
	case ".md", ".markdown":
		return "markdown"
	default:
		return "text"
	}
}

func parseIgnoreRegion(spec string) (compare.IgnoreRegion, error) {
	pageText, coordinates, ok := strings.Cut(spec, ":")
	page, err := strconv.Atoi(strings.TrimSpace(pageText))
	if !ok || err != nil || page < 0 {
		return compare.IgnoreRegion{}, usageError("忽略区域格式应为 页码:x,y,宽,高: %q", spec)
	}
	parts := strings.Split(coordinates, ",")
	if len(parts) != 4 {
		return compare.IgnoreRegion{}, usageError("忽略区域需要四个毫米数值: %q", spec)
	}
	var values [4]float64
	for i, part := range parts {
		values[i], err = strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil {
			return compare.IgnoreRegion{}, usageError("忽略区域数值无效: %q", spec)
		}
	}
	return compare.IgnoreRegion{Page: page, X: values[0], Y: values[1], Width: values[2], Height: values[3]}, nil
}

func sameFile(a, b string) bool {
	if fileutil.SamePath(a, b) {
		return true
	}
	// 新报告尚不存在时，先解析父目录中的符号链接，再比较实际写入路径。
	first, firstErr := filepath.EvalSymlinks(filepath.Dir(a))
	second, secondErr := filepath.EvalSymlinks(filepath.Dir(b))
	return firstErr == nil && secondErr == nil &&
		fileutil.SamePath(filepath.Join(first, filepath.Base(a)), filepath.Join(second, filepath.Base(b)))
}

func validateOutputs(inputs []string, output, jsonOutput string) error {
	if jsonOutput == "-" {
		return usageError("--json-output 必须指定文件")
	}
	if output != "" && output != "-" && jsonOutput != "" && sameFile(output, jsonOutput) {
		return usageError("主报告和额外 JSON 必须使用不同路径")
	}
	for _, filename := range []string{output, jsonOutput} {
		if filename == "" || filename == "-" {
			continue
		}
		for _, input := range inputs {
			if sameFile(input, filename) {
				return usageError("报告输出不能覆盖输入 PDF 或它的链接")
			}
		}
	}
	return nil
}

func writeReportFile(ctx context.Context, filename string, report *compare.Report, format string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	output, err := os.CreateTemp(filepath.Dir(filename), ".pdf-compare-*")
	if err != nil {
		return err
	}
	defer func() { _ = output.Close(); _ = os.Remove(output.Name()) }()
	if err := compare.WriteReport(reportContextWriter{w: output, err: ctx.Err}, report, format); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(output.Name(), filename)
}
