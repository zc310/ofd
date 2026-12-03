// Command ofd-validator 校验 OFD 文件结构、资源和签名等内容。
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/zc310/ofd/internal/fileutil"
	reporting "github.com/zc310/ofd/pkg/report"
	"github.com/zc310/ofd/pkg/validator"
	validatorreport "github.com/zc310/ofd/pkg/validator/report"
)

const (
	exitOK    = 0
	exitUsage = 2
)

var errThemeFormat = errors.New("--theme 只能与 --format ofd 或 pdf 一起使用")

type options struct {
	input               string
	output              string
	format              string
	formatSet           bool
	mode                string
	font                string
	theme               string
	maxErrors           int
	maxInputSize        int64
	maxFileSize         int64
	maxTotalSize        int64
	maxEntries          int
	maxXMLBytes         int64
	maxXMLNodes         int
	maxXMLDepth         int
	pretty              bool
	skipXSD             bool
	noDigest            bool
	checkSignatures     bool
	gmt0099             bool
	customTagTypeID     bool
	certificateMetadata bool
	docType             string
	noScanXML           bool
	failOnWarning       bool
	version             bool
	help                bool
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	opts, err := parseArgs(args, stderr)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-validator:", err)
		return exitUsage
	}
	if opts.help {
		return exitOK
	}
	if opts.version {
		_, _ = fmt.Fprintln(stdout, validator.ToolVersion)
		return exitOK
	}
	if err := validateOptions(opts); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-validator:", err)
		return exitUsage
	}

	validatorOptions := []validator.Option{
		validator.WithMode(validator.Mode(opts.mode)),
		validator.WithGMT0099(opts.gmt0099),
		validator.WithCustomTagTypeID(opts.customTagTypeID),
		validator.WithCertificateMetadata(opts.certificateMetadata),
		validator.WithMaxErrors(opts.maxErrors),
		validator.WithMaxInputSize(opts.maxInputSize),
		validator.WithMaxFileSize(opts.maxFileSize),
		validator.WithMaxTotalSize(opts.maxTotalSize),
		validator.WithMaxEntries(opts.maxEntries),
		validator.WithMaxXMLBytes(opts.maxXMLBytes),
		validator.WithMaxXMLNodes(opts.maxXMLNodes),
		validator.WithMaxXMLDepth(opts.maxXMLDepth),
		validator.WithSkipXSD(opts.skipXSD),
		validator.WithCheckDigest(!opts.noDigest),
		validator.WithDocType(opts.docType),
		validator.WithScanXML(!opts.noScanXML),
		validator.WithFailOnWarning(opts.failOnWarning),
	}
	if opts.checkSignatures {
		validatorOptions = append(validatorOptions, validator.WithSignatureVerification(&validator.SignatureVerificationOptions{}))
	}
	instance, err := validator.New(validatorOptions...)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-validator:", err)
		return exitUsage
	}
	report := instance.ValidatePath(context.Background(), opts.input)
	if err := writeReport(opts, report, stdout); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-validator:", err)
		return exitUsage
	}
	return report.ExitCode(opts.failOnWarning)
}

func parseArgs(args []string, output io.Writer) (*options, error) {
	opts := &options{
		format:       "text",
		mode:         string(validator.ModeStrict),
		maxErrors:    100,
		maxInputSize: 512 << 20,
		maxFileSize:  64 << 20,
		maxTotalSize: 512 << 20,
		maxEntries:   10000,
		maxXMLBytes:  64 << 20,
		maxXMLNodes:  2_000_000,
		maxXMLDepth:  1000,
	}
	root := &cobra.Command{
		Use:           "ofd-validator [flags] input.ofd",
		Short:         "OFD 文件校验工具",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, positional []string) error {
			if opts.version || opts.help {
				return nil
			}
			if len(positional) == 0 {
				return errors.New("缺少输入 OFD 文件")
			}
			if len(positional) != 1 {
				return errors.New("必须且只能指定一个输入 OFD 文件")
			}
			opts.input = positional[0]
			return nil
		},
	}
	root.SetArgs(args)
	root.SetOut(output)
	root.SetErr(output)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		opts.help = true
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "ofd-validator - OFD 文件校验工具")
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "用法：ofd-validator [选项] input.ofd")
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
		flags := cmd.Flags()
		flags.SetOutput(cmd.OutOrStdout())
		flags.PrintDefaults()
	})
	flags := root.Flags()
	flags.StringVarP(&opts.output, "output", "o", "", "报告输出路径；使用 - 输出到标准输出")
	flags.StringVar(&opts.format, "format", opts.format, "报告格式：text、markdown、json、ofd、pdf 或 xlsx")
	flags.StringVar(&opts.mode, "mode", opts.mode, "校验模式：strict、compat 或 structural")
	flags.StringVar(&opts.font, "font", "", "OFD/PDF 报告使用的中文字体文件（TTF、OTF 或 TTC）")
	flags.StringVar(&opts.theme, "theme", "", "OFD/PDF 报告主题：fluent2（默认）、material、material2、material3、carbon 或 bootstrap5")
	flags.IntVar(&opts.maxErrors, "max-errors", opts.maxErrors, "最多记录的校验错误数")
	flags.Int64Var(&opts.maxInputSize, "max-input-size", opts.maxInputSize, "ZIP 原始输入数据的最大字节数")
	flags.Int64Var(&opts.maxFileSize, "max-file-size", opts.maxFileSize, "ZIP 条目解压后的最大字节数")
	flags.Int64Var(&opts.maxTotalSize, "max-total-size", opts.maxTotalSize, "OFD 包解压后的最大总字节数")
	flags.IntVar(&opts.maxEntries, "max-entries", opts.maxEntries, "ZIP 条目的最大数量")
	flags.Int64Var(&opts.maxXMLBytes, "max-xml-bytes", opts.maxXMLBytes, "单个 XML 文件的最大字节数")
	flags.IntVar(&opts.maxXMLNodes, "max-xml-nodes", opts.maxXMLNodes, "单个 XML 文件的最大节点数")
	flags.IntVar(&opts.maxXMLDepth, "max-xml-depth", opts.maxXMLDepth, "单个 XML 文件的最大嵌套深度")
	flags.BoolVar(&opts.pretty, "pretty", false, "缩进 JSON 输出")
	flags.BoolVar(&opts.skipXSD, "skip-xsd", false, "跳过 XSD 校验；等价于 structural 模式的 XSD 阶段")
	flags.StringVar(&opts.docType, "doc-type", "", "额外校验的 OFD profile：OFD、OFD-A 或 OFD-H；留空时按文档声明的 DocType 自动判定。与 ofd-creator --doc-type 同义")
	flags.BoolVar(&opts.noDigest, "no-digest", false, "跳过签名摘要校验")
	flags.BoolVar(&opts.checkSignatures, "check-signatures", false, "执行 GB/T 38540 完整验签；缺少信任或状态证据时报告未完成")
	flags.BoolVar(&opts.gmt0099, "gmt0099", false, "使用 GM/T 0099 附录 B/D 扩展 XSD；完整性协议另用 ofd-crypt integrity verify")
	flags.BoolVar(&opts.customTagTypeID, "custom-tag-type-id", false, "支持 GB/T 36905 第6章的 TypeID 标引入口；不代表完整电子证照合规检查")
	flags.BoolVar(&opts.certificateMetadata, "certificate-metadata", false, "检查电子证照基础元数据及标识的本地格式（含 TypeID 标引）；不验证签名、授权或完整合规")
	flags.BoolVar(&opts.noScanXML, "no-scan-xml", false, "只解析由 OFD 引用到的 XML 文件")
	flags.BoolVar(&opts.failOnWarning, "fail-on-warning", false, "发现警告时返回退出码 1")
	flags.BoolVar(&opts.version, "version", false, "输出校验器版本")
	if err := root.Execute(); err != nil {
		return nil, err
	}
	if opts.help || opts.version {
		return opts, nil
	}
	if flag := root.Flags().Lookup("format"); flag != nil {
		opts.formatSet = flag.Changed
	}
	return opts, nil
}

func validateOptions(opts *options) error {
	if !opts.formatSet {
		if format, ok := reporting.FromOutput(opts.output); ok {
			opts.format = format
		}
	}
	switch strings.ToLower(strings.TrimSpace(opts.format)) {
	case "text", "markdown", "json", "ofd", "pdf", "xlsx":
	default:
		return fmt.Errorf("不支持的报告格式 %q", opts.format)
	}
	opts.format = strings.ToLower(strings.TrimSpace(opts.format))
	opts.mode = strings.ToLower(strings.TrimSpace(opts.mode))
	switch validator.Mode(opts.mode) {
	case validator.ModeStrict, validator.ModeCompat, validator.ModeStructural:
	default:
		return fmt.Errorf("不支持的校验模式 %q", opts.mode)
	}
	if opts.skipXSD && opts.mode == string(validator.ModeStrict) {
		opts.mode = string(validator.ModeStructural)
	}
	if opts.maxErrors < 0 || opts.maxInputSize < 0 || opts.maxFileSize < 0 || opts.maxTotalSize < 0 || opts.maxEntries < 0 || opts.maxXMLBytes < 0 || opts.maxXMLNodes < 0 || opts.maxXMLDepth < 0 {
		return errors.New("大小和错误数量限制不能为负数")
	}
	if opts.font != "" && opts.format != "pdf" && opts.format != "ofd" {
		return errors.New("--font 只能与 --format ofd 或 pdf 一起使用")
	}
	if opts.theme != "" {
		if opts.format != "pdf" && opts.format != "ofd" {
			return errThemeFormat
		}
		if _, err := reporting.ThemeByName(opts.theme); err != nil {
			return err
		}
	}
	if _, err := os.Stat(opts.input); err != nil {
		return fmt.Errorf("输入文件：%w", err)
	}
	if opts.output != "" && opts.output != "-" && fileutil.SamePath(opts.input, opts.output) {
		return errors.New("报告输出不能覆盖输入 OFD 文件")
	}
	return nil
}

func writeReport(opts *options, report validator.Report, stdout io.Writer) error {
	// 先在内存中完成渲染，避免字体加载或格式转换失败时留下空报告文件。
	var buffer bytes.Buffer
	var output io.Writer = &buffer

	var err error
	switch opts.format {
	case "text":
		err = validator.RenderText(output, report)
	case "markdown":
		err = validator.RenderMarkdown(output, report)
	case "json":
		err = validator.RenderJSON(output, report, opts.pretty)
	case "pdf":
		err = validatorreport.RenderPDF(context.Background(), output, report, validatorreport.Options{Font: opts.font, Theme: opts.theme})
	case "ofd":
		err = validatorreport.RenderOFD(context.Background(), output, report, validatorreport.Options{Font: opts.font, Theme: opts.theme})
	case "xlsx":
		err = validator.RenderXLSX(output, report)
	}
	if err != nil {
		return err
	}
	if opts.output == "" || opts.output == "-" {
		_, err = stdout.Write(buffer.Bytes())
		return err
	}
	file, err := os.Create(opts.output)
	if err != nil {
		return fmt.Errorf("创建报告输出文件失败：%w", err)
	}
	if _, err = file.Write(buffer.Bytes()); err != nil {
		_ = file.Close()
		return fmt.Errorf("写入报告输出文件失败：%w", err)
	}
	if err = file.Close(); err != nil {
		return fmt.Errorf("关闭报告输出文件失败：%w", err)
	}
	return nil
}
