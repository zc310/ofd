package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/merge"
	documentmerge "github.com/zc310/ofd/pkg/merge"
	"github.com/zc310/ofd/pkg/sign"
	"github.com/zc310/ofd/pkg/validator"
)

var (
	errComposeAndPages     = errors.New("--pages 与 --compose 不能同时使用")
	errComposeEmptyGroup   = errors.New("--compose 包含空页面组")
	errComposeRefFormat    = errors.New("--compose 页面引用格式无效，要求 s来源:页码")
	errComposeRefNumber    = errors.New("--compose 页面引用无效，来源和页码必须是正整数")
	errModelSignatureFlags = errors.New("模型级合并不支持 --signatures")
	errModelOrphanFlags    = errors.New("模型级合并不支持 --orphans")
	errModelLimitFlags     = errors.New("模型级合并不支持 --max-entries/--max-entry-mb/--max-total-mb")
	errModelOptionsOnly    = errors.New("--document-id/--title/--author/--workers 仅在设置 --pages 或 --compose 时可用")
	errMergeNoInput        = errors.New("至少需要一个 OFD/PDF 输入文件")
	errMergeNoOutput       = errors.New("缺少合并后的 OFD/PDF 输出文件")
	errMergeOverwrite      = errors.New("输出文件不能覆盖输入文件")
	errMergeFormat         = errors.New("合并输出格式必须是 auto、ofd 或 pdf")
	errUnifiedMergeOption  = errors.New("选页、叠页、压缩及包级策略仅用于纯 OFD 合并，签名仅用于 OFD 输出")
)

func runMerge(args []string, stdout, stderr io.Writer) int {
	opts, err := parseMergeArgs(args, stdout)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitUsage
	}
	if opts.help {
		return exitOK
	}
	if err := validateMergeOptions(opts); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitUsage
	}
	if err := detectUnifiedMerge(opts); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitResource
	}
	if opts.unified {
		if err := validateUnifiedMergeOptions(opts); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitUsage
		}
	}
	collector := &signatureCollector{}
	mergeOptions := merge.Options{
		Compression:      creator.CompressionMode(strings.ToLower(strings.TrimSpace(opts.compression))),
		CompressionLevel: opts.compressionLevel,
		Deterministic:    opts.deterministic,
		Signatures:       creator.SignatureMode(strings.ToLower(strings.TrimSpace(opts.signatures))),
		Orphans:          merge.OrphanMode(strings.ToLower(strings.TrimSpace(opts.orphans))),
		Limits: merge.Limits{
			MaxEntries:    opts.maxEntries,
			MaxEntryBytes: int64(opts.maxEntryMB) << 20,
			MaxTotalBytes: int64(opts.maxTotalMB) << 20,
		},
		OnWarning: func(message string) {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge: 警告:", message)
		},
		OnSignature: collector.add,
	}
	run := func(w io.Writer) error {
		if opts.unified {
			return documentmerge.Files(context.Background(), opts.inputs, w, documentmerge.Options{
				Format:      opts.format,
				OnSignature: collector.add,
				PDFImport: converter.PDFImportOptions{
					OnDiagnostic: func(d converter.PDFImportDiagnostic) {
						_, _ = fmt.Fprintf(stderr, "ofd-creator merge: PDF 转换提示 [%s] 第 %d 页: %s\n", d.Code, d.Page, d.Message)
					},
				},
			})
		}
		if strings.TrimSpace(opts.pages) == "" && strings.TrimSpace(opts.compose) == "" {
			return merge.Files(opts.inputs, w, mergeOptions)
		}
		var pages []merge.PageSelector
		var compositions []merge.PageComposition
		if strings.TrimSpace(opts.pages) != "" {
			var err error
			pages, err = merge.ParsePageSelection(opts.pages)
			if err != nil {
				return err
			}
		}
		if strings.TrimSpace(opts.compose) != "" {
			var err error
			compositions, err = parsePageCompositions(opts.compose)
			if err != nil {
				return err
			}
		}
		sources := make([]merge.Source, 0, len(opts.inputs))
		for _, input := range opts.inputs {
			sources = append(sources, merge.Source{Path: input})
		}
		return merge.Pages(sources, w, merge.PageOptions{
			Compression:      mergeOptions.Compression,
			CompressionLevel: mergeOptions.CompressionLevel,
			Deterministic:    mergeOptions.Deterministic,
			Selectors:        pages,
			Compositions:     compositions,
			ID:               opts.documentID,
			Title:            opts.title,
			Author:           opts.author,
			Concurrency:      opts.workers,
			OnSignature:      collector.add,
		})
	}
	if strings.TrimSpace(opts.signCmd) != "" {
		var raw bytes.Buffer
		if err := run(&raw); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitResource
		}
		reportSignatureEvents(stderr, collector.snapshot())
		var signed bytes.Buffer
		if err := sign.Sign(context.Background(), raw.Bytes(), &signed, buildSignOptions(&opts.signFlags, opts.deterministic)); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitResource
		}
		data := signed.Bytes()
		if opts.verifySignatures {
			statuses, verifyErr := merge.VerifySignatures(data)
			if verifyErr != nil {
				_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", verifyErr)
				return exitResource
			}
			reportSignatureVerification(stderr, "ofd-creator merge", statuses)
		}
		if opts.validate {
			if err := validateMergeResult(bytes.NewReader(data), opts.format, stderr); err != nil {
				return exitValidate
			}
		}
		if err := writeOutput(opts.output, data, stdout); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitOutput
		}
		return exitOK
	}
	if opts.output == "-" {
		var buffer bytes.Buffer
		if err := run(&buffer); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitResource
		}
		reportSignatureEvents(stderr, collector.snapshot())
		if opts.verifySignatures {
			statuses, verifyErr := merge.VerifySignatures(buffer.Bytes())
			if verifyErr != nil {
				_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", verifyErr)
				return exitResource
			}
			reportSignatureVerification(stderr, "ofd-creator merge", statuses)
		}
		if opts.validate {
			if err := validateMergeResult(bytes.NewReader(buffer.Bytes()), opts.format, stderr); err != nil {
				return exitValidate
			}
		}
		if _, err := stdout.Write(buffer.Bytes()); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
			return exitOutput
		}
		return exitOK
	}
	dir := filepath.Dir(opts.output)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitOutput
	}
	temporary, err := os.CreateTemp(dir, ".ofd-creator-merge-*")
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitOutput
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()
	if err := run(temporary); err != nil {
		_ = temporary.Close()
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitResource
	}
	if err := temporary.Close(); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitOutput
	}
	reportSignatureEvents(stderr, collector.snapshot())
	if opts.verifySignatures {
		statuses, verifyErr := merge.VerifySignatures(temporaryName)
		if verifyErr != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", verifyErr)
			return exitResource
		}
		reportSignatureVerification(stderr, "ofd-creator merge", statuses)
	}
	if opts.validate {
		file, openErr := os.Open(temporaryName)
		if openErr != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", openErr)
			return exitOutput
		}
		validateErr := validateMergeResult(file, opts.format, stderr)
		_ = file.Close()
		if validateErr != nil {
			return exitValidate
		}
	}
	if err := os.Rename(temporaryName, opts.output); err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return exitOutput
	}
	return exitOK
}

func validateMergeResult(reader io.ReadSeeker, format string, stderr io.Writer) error {
	if format == "pdf" {
		if err := api.Validate(context.Background(), reader, model.NewStatelessConfiguration(), nil); err != nil {
			_, _ = fmt.Fprintln(stderr, "ofd-creator merge: PDF 校验失败:", err)
			return err
		}
		return nil
	}
	return validateMerged(reader, "merged.ofd", stderr)
}

func validateMerged(reader io.Reader, name string, stderr io.Writer) error {
	instance, err := validator.New(validator.WithCustomTagTypeID(true))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "ofd-creator merge:", err)
		return err
	}
	report := instance.ValidateReader(context.Background(), reader, name)
	if report.HasErrors() {
		_ = validator.RenderText(stderr, report)
		return errOFDInvalid
	}
	return nil
}

type mergeOptions struct {
	signFlags

	inputs           []string
	output           string
	format           string
	unified          bool
	changed          []string
	compression      string
	compressionLevel int
	signatures       string
	orphans          string
	pages            string
	compose          string
	documentID       string
	title            string
	author           string
	workers          int
	maxEntries       int
	maxEntryMB       int
	maxTotalMB       int
	deterministic    bool
	verifySignatures bool
	validate         bool
	help             bool
}

func parseMergeArgs(args []string, output io.Writer) (*mergeOptions, error) {
	opts := &mergeOptions{format: "auto", compression: string(creator.CompressionAuto), signatures: string(creator.SignaturePreserve), orphans: string(merge.OrphanError)}
	root := &cobra.Command{
		Use:           "ofd-creator merge",
		Short:         "合并 OFD/PDF，输出 OFD 或 PDF",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, positional []string) error {
			if opts.help {
				return nil
			}
			opts.inputs = append(opts.inputs, positional...)
			return nil
		},
	}
	root.SetArgs(args)
	root.SetOut(output)
	root.SetErr(output)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		opts.help = true
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "ofd-creator merge - 合并 OFD/PDF")
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "用法：ofd-creator merge -o merged.pdf input1.ofd input2.pdf")
		_, _ = fmt.Fprintln(cmd.OutOrStdout())
		flags := cmd.Flags()
		flags.SetOutput(cmd.OutOrStdout())
		flags.PrintDefaults()
	})
	flags := root.Flags()
	flags.StringArrayVarP(&opts.inputs, "input", "i", nil, "OFD/PDF 输入文件，可重复指定；也可作为位置参数")
	flags.StringVarP(&opts.output, "output", "o", "", "合并后的 OFD/PDF 路径；使用 - 写入标准输出")
	flags.StringVar(&opts.format, "format", "auto", "输出格式：auto、ofd 或 pdf；auto 按 .pdf 后缀输出 PDF，其他路径及标准输出默认 OFD")
	flags.StringVar(&opts.compression, "compression", opts.compression, "ZIP 压缩策略：auto、deflate 或 store")
	flags.IntVar(&opts.compressionLevel, "compression-level", 0, "DEFLATE 压缩级别：0 使用默认级别 5，1（最快）到 9（最紧凑）")
	flags.StringVar(&opts.signatures, "signatures", opts.signatures, "签名处理方式：preserve、rewrite 或 drop")
	flags.StringVar(&opts.orphans, "orphans", opts.orphans, "文档目录外条目处理方式：error、ignore 或 preserve")
	flags.StringVar(&opts.pages, "pages", "", "选页并重排：全局 1,3-5 或按源 s1:1,3-5;s2:2；设置后使用模型级合并")
	flags.StringVar(&opts.compose, "compose", "", "页面叠加：输出页用分号分组，组内用 + 连接来源页，如 s1:1+s2:1;s1:2+s2:2")
	flags.StringVar(&opts.documentID, "document-id", "", "模型级合并输出文档 ID，默认沿用首源")
	flags.StringVar(&opts.title, "title", "", "模型级合并输出文档标题，默认沿用首源")
	flags.StringVar(&opts.author, "author", "", "模型级合并输出文档作者，默认沿用首源")
	flags.IntVar(&opts.workers, "workers", defaultMergeWorkers, "模型级合并并行解析输入的并发数，默认 4")
	flags.IntVar(&opts.maxEntries, "max-entries", 0, "最多搬运的条目数，0 表示使用默认值 10000")
	flags.IntVar(&opts.maxEntryMB, "max-entry-mb", 0, "单个条目解压后的最大 MB，0 表示使用默认值 64")
	flags.IntVar(&opts.maxTotalMB, "max-total-mb", 0, "所有条目解压后的总 MB 上限，0 表示使用默认值 512")
	flags.BoolVar(&opts.deterministic, "deterministic", false, "使用固定 ZIP 时间，生成可复现的 OFD")
	flags.BoolVar(&opts.validate, "validate", false, "合并后校验目标格式：严格 OFD 校验或 PDF 结构校验")
	flags.BoolVar(&opts.verifySignatures, "verify-signatures", false, "合并后校验输出文档的签名摘要与密码学签名")
	registerSignFlags(flags, &opts.signFlags)
	if err := root.Execute(); err != nil {
		return nil, err
	}
	flags.Visit(func(flag *pflag.Flag) {
		opts.changed = append(opts.changed, flag.Name)
	})
	if opts.help {
		return opts, nil
	}
	return opts, nil
}

func validateMergeOptions(opts *mergeOptions) error {
	if err := validateSignFlags(&opts.signFlags); err != nil {
		return err
	}
	if len(opts.inputs) == 0 {
		return errMergeNoInput
	}
	if strings.TrimSpace(opts.output) == "" {
		return errMergeNoOutput
	}
	if slices.Contains(opts.inputs, "-") {
		return errors.New("merge 不支持从标准输入读取")
	}
	if opts.output != "-" {
		for _, input := range opts.inputs {
			if fileutil.SamePath(input, opts.output) {
				return errMergeOverwrite
			}
		}
	}
	opts.format = strings.ToLower(strings.TrimSpace(opts.format))
	switch opts.format {
	case "", "auto":
		opts.format = "ofd"
		if strings.EqualFold(filepath.Ext(opts.output), ".pdf") {
			opts.format = "pdf"
		}
	case "ofd", "pdf":
	default:
		return fmt.Errorf("%q: %w", opts.format, errMergeFormat)
	}
	if opts.format == "pdf" {
		opts.unified = true
		return validateUnifiedMergeOptions(opts)
	}
	switch creator.CompressionMode(strings.ToLower(strings.TrimSpace(opts.compression))) {
	case creator.CompressionAuto, creator.CompressionDeflate, creator.CompressionStore:
	default:
		return fmt.Errorf("不支持的 ZIP 压缩策略 %q", opts.compression)
	}
	if _, err := creator.NormalizeCompressionLevel(opts.compressionLevel); err != nil {
		return err
	}
	switch creator.SignatureMode(strings.ToLower(strings.TrimSpace(opts.signatures))) {
	case "", creator.SignaturePreserve, creator.SignatureRewrite, creator.SignatureDrop:
	default:
		return fmt.Errorf("不支持的签名处理方式 %q", opts.signatures)
	}
	switch merge.OrphanMode(strings.ToLower(strings.TrimSpace(opts.orphans))) {
	case "", merge.OrphanError, merge.OrphanIgnore, merge.OrphanPreserve:
	default:
		return fmt.Errorf("不支持的目录外条目处理方式 %q", opts.orphans)
	}
	if opts.maxEntries < 0 || opts.maxEntryMB < 0 || opts.maxTotalMB < 0 {
		return errors.New("合并规模限制不能为负数")
	}
	modelMerge := strings.TrimSpace(opts.pages) != "" || strings.TrimSpace(opts.compose) != ""
	if strings.TrimSpace(opts.pages) != "" && strings.TrimSpace(opts.compose) != "" {
		return errComposeAndPages
	}
	if strings.TrimSpace(opts.compose) != "" {
		if _, err := parsePageCompositions(opts.compose); err != nil {
			return err
		}
	}
	if modelMerge {
		if _, err := merge.ParsePageSelection(opts.pages); err != nil {
			if strings.TrimSpace(opts.pages) != "" {
				return err
			}
		}
		signatures := creator.SignatureMode(strings.ToLower(strings.TrimSpace(opts.signatures)))
		if signatures != "" && signatures != creator.SignaturePreserve {
			return errModelSignatureFlags
		}
		orphans := merge.OrphanMode(strings.ToLower(strings.TrimSpace(opts.orphans)))
		if orphans != "" && orphans != merge.OrphanError {
			return errModelOrphanFlags
		}
		if opts.maxEntries != 0 || opts.maxEntryMB != 0 || opts.maxTotalMB != 0 {
			return errModelLimitFlags
		}
		if opts.workers < 1 {
			return errors.New("--workers 必须大于 0")
		}
	} else if opts.documentID != "" || opts.title != "" || opts.author != "" || opts.workers != defaultMergeWorkers {
		return errModelOptionsOnly
	}
	return nil
}

// detectUnifiedMerge 仅探测 PDF 文件头，OFD 的完整格式校验由实际合并入口完成。
func detectUnifiedMerge(opts *mergeOptions) error {
	if opts.unified {
		return nil
	}
	for _, path := range opts.inputs {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		var header [5]byte
		_, err = io.ReadFull(file, header[:])
		_ = file.Close()
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return fmt.Errorf("读取输入 %s: %w", path, err)
		}
		if string(header[:]) == "%PDF-" {
			opts.unified = true
			return nil
		}
	}
	return nil
}

func validateUnifiedMergeOptions(opts *mergeOptions) error {
	for _, name := range opts.changed {
		switch name {
		case "input", "output", "format", "validate":
			continue
		case "verify-signatures":
			if opts.format == "ofd" {
				continue
			}
		default:
			if opts.format == "ofd" && strings.HasPrefix(name, "sign-") {
				continue
			}
		}
		return fmt.Errorf("PDF 输出或含 PDF 输入的合并不支持 --%s: %w", name, errUnifiedMergeOption)
	}
	return nil
}

// parsePageCompositions 解析“每组一张输出页、组内顺序叠加”的命令行表达式。
// 例如 s1:1+s2:1;s1:2+s2:2 表示输出两页，分别叠加两个来源的对应页。
func parsePageCompositions(spec string) ([]merge.PageComposition, error) {
	var result []merge.PageComposition
	for groupText := range strings.SplitSeq(strings.TrimSpace(spec), ";") {
		groupText = strings.TrimSpace(groupText)
		if groupText == "" {
			return nil, errComposeEmptyGroup
		}
		group := merge.PageComposition{}
		for refText := range strings.SplitSeq(groupText, "+") {
			refText = strings.TrimSpace(refText)
			if len(refText) < 4 || (refText[0] != 's' && refText[0] != 'S') {
				return nil, fmt.Errorf("页面引用 %q: %w", refText, errComposeRefFormat)
			}
			separator := strings.IndexByte(refText, ':')
			if separator < 2 || separator == len(refText)-1 || strings.IndexByte(refText[separator+1:], ':') >= 0 {
				return nil, fmt.Errorf("页面引用 %q: %w", refText, errComposeRefFormat)
			}
			source, sourceErr := strconv.Atoi(refText[1:separator])
			page, pageErr := strconv.Atoi(refText[separator+1:])
			if sourceErr != nil || source < 1 || pageErr != nil || page < 1 {
				return nil, fmt.Errorf("页面引用 %q: %w", refText, errComposeRefNumber)
			}
			group.Pages = append(group.Pages, merge.PageRef{Source: source, Page: page})
		}
		result = append(result, group)
	}
	return result, nil
}
