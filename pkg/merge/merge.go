// Package merge 按目标格式合并 OFD、PDF 文档，可混合输入并保持文件及页面顺序。
//
// 输出 PDF 时只把 OFD 转为 PDF，然后由 pdfcpu 合并；输出 OFD 时只把 PDF
// 转为 OFD，再执行模型级页面合并，生成一个单文档 OFD。转换和页面合并不保证
// 原数字签名继续有效；需要保留 OFD 包结构时使用 pkg/creator/merge。
package merge

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/contextio"
	permissionmodel "github.com/zc310/ofd/internal/permission"
	"github.com/zc310/ofd/pkg/converter"
	pdfimport "github.com/zc310/ofd/pkg/converter/import/pdf"
	ofdmerge "github.com/zc310/ofd/pkg/creator/merge"
	"github.com/zc310/ofd/pkg/permission"
	"github.com/zc310/ofd/pkg/spec"
)

var (
	// ErrLimitExceeded 表示原始输入或转换后输入超过合并预算。
	ErrLimitExceeded = errors.New("合并超过资源上限")
	errFormat        = errors.New("合并输出格式必须是 pdf 或 ofd")
	errInput         = errors.New("必须且只能设置 Path、Data 或 Reader 之一，Reader 需同时设置正数 Size")
	errInputFormat   = errors.New("输入不是 PDF 或 OFD 文档")
	errEmpty         = errors.New("至少需要一个输入文档")
	errWriter        = errors.New("输出写入器为空")
	errLimits        = errors.New("合并规模限制不能为负数")
)

// Source 描述一个输入，Path、Data、Reader 必须且只能设置一个。
// Reader 为随机访问输入，需同时设置正数 Size。Name 用于错误和签名事件；
// 格式根据内容识别，不依赖扩展名。调用期间不得修改输入数据。
type Source struct {
	Name   string
	Path   string
	Data   []byte
	Reader io.ReaderAt
	Size   int64
}

// Limits 限制原始输入与转换后的合并输入，零值字段使用默认值。
type Limits struct {
	// MaxInputBytes 限制每个原始输入及每个转换结果，默认 512 MiB。
	MaxInputBytes int64
	// MaxTotalBytes 分别限制原始输入总量与转换后合并输入总量，默认 1 GiB。
	MaxTotalBytes int64
	// MaxPages 限制输出总页数，默认 100000。
	MaxPages int
}

// Options 控制整份文档按顺序拼接的行为。
type Options struct {
	// Format 必填，为 pdf 或 ofd，不区分大小写。
	Format string
	// TempDir 是转换中间文件的父目录，空值使用系统临时目录。中间文件自动清理。
	TempDir string
	Limits  Limits
	// PermissionPolicy 默认检查 OFD 的 Export 声明及有效期。
	PermissionPolicy permission.Policy
	// PDFImport 控制 PDF→OFD 的兼容策略、预算和诊断，PDF→PDF 不使用此选项。
	PDFImport converter.PDFImportOptions
	// OnSignature 接收输出 OFD 时，原 OFD 签名被模型级合并丢弃的事件。
	// 此回调不报告 PDF 签名，也不保证转换或合并后原签名继续有效。
	OnSignature func(ofdmerge.SignatureEvent)
}

// Files 按 paths 顺序合并文件并写入 output，输出格式由 options.Format 指定。
// 失败时 output 可能含部分输出，调用方应丢弃；取消原样返回 ctx.Err()。
func Files(ctx context.Context, paths []string, output io.Writer, options Options) error {
	inputs := make([]Source, len(paths))
	for i, path := range paths {
		inputs[i] = Source{Path: path}
	}
	return Sources(ctx, inputs, output, options)
}

// Sources 合并文件、字节数据或随机访问输入，保持输入顺序和每个来源内部页序。
// 失败时 output 可能含部分输出；取消原样返回 ctx.Err()。调用方负责输入 Reader
// 与输出写入器的关闭，本函数只关闭自己打开的文件。
func Sources(ctx context.Context, inputs []Source, output io.Writer, options Options) (err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	options, err = normalizeOptions(options)
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return errEmpty
	}
	if output == nil {
		return errWriter
	}
	prepared := make([]preparedSource, 0, len(inputs))
	var temporary string
	defer func() {
		for _, input := range prepared {
			if input.file != nil {
				_ = input.file.Close()
			}
		}
		if temporary != "" {
			_ = os.RemoveAll(temporary)
		}
	}()
	var total int64
	for i, input := range inputs {
		p, openErr := prepareSource(ctx, input, i, options.Limits)
		if openErr != nil {
			return openErr
		}
		prepared = append(prepared, p)
		if p.size > options.Limits.MaxTotalBytes-total {
			return fmt.Errorf("%w: 原始输入总字节数上限 %d", ErrLimitExceeded, options.Limits.MaxTotalBytes)
		}
		total += p.size
	}
	for i := range prepared {
		if err := prepared[i].readPermissions(options.PermissionPolicy); err != nil {
			return err
		}
	}
	check := func() error {
		for _, input := range prepared {
			for _, declaration := range input.permissions {
				if err := options.PermissionPolicy.Check(declaration.Value, permission.Export, declaration.Scope); err != nil {
					return fmt.Errorf("输入 %s: %w", input.name, err)
				}
			}
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	// 每次调用独占临时目录；仅在需要转换时创建。
	var convertedTotal int64
	for i := range prepared {
		p := &prepared[i]
		if p.format != options.Format {
			if temporary == "" {
				temporary, err = os.MkdirTemp(options.TempDir, "ofd-merge-*")
				if err != nil {
					return err
				}
			}
			if err := p.convert(ctx, temporary, options); err != nil {
				return fmt.Errorf("转换输入 %s: %w", p.name, err)
			}
		}
		if p.size > options.Limits.MaxTotalBytes-convertedTotal {
			return fmt.Errorf("%w: 合并输入总字节数上限 %d", ErrLimitExceeded, options.Limits.MaxTotalBytes)
		}
		convertedTotal += p.size
	}
	output = contextio.Writer(ctx, permissionWriter{output: output, check: check})
	if options.Format == "pdf" {
		return mergePDF(ctx, prepared, output, options.Limits.MaxPages)
	}
	sources := make([]ofdmerge.Source, len(prepared))
	for i, p := range prepared {
		sources[i] = ofdmerge.Source{Name: p.name, Reader: p.reader, Size: p.size}
	}
	return ofdmerge.Pages(sources, output, ofdmerge.PageOptions{
		PermissionPolicy: options.PermissionPolicy,
		Limits: ofdmerge.PageLimits{
			MaxInputBytes: options.Limits.MaxInputBytes,
			MaxTotalBytes: options.Limits.MaxTotalBytes,
			MaxPages:      options.Limits.MaxPages,
		},
		OnSignature: options.OnSignature,
	})
}

func normalizeOptions(options Options) (Options, error) {
	options.Format = strings.ToLower(strings.TrimSpace(options.Format))
	if options.Format != "pdf" && options.Format != "ofd" {
		return options, errFormat
	}
	if err := options.PermissionPolicy.Validate(); err != nil {
		return options, err
	}
	if options.Limits.MaxInputBytes < 0 || options.Limits.MaxTotalBytes < 0 || options.Limits.MaxPages < 0 {
		return options, errLimits
	}
	if options.Limits.MaxInputBytes == 0 {
		options.Limits.MaxInputBytes = 512 << 20
	}
	if options.Limits.MaxTotalBytes == 0 {
		options.Limits.MaxTotalBytes = 1 << 30
	}
	if options.Limits.MaxPages == 0 {
		options.Limits.MaxPages = 100000
	}
	if options.Format == "ofd" {
		var err error
		options.PDFImport, err = options.PDFImport.Normalize()
		if err != nil {
			return options, err
		}
		options.PDFImport.Limits.MaxInputBytes = min(options.PDFImport.Limits.MaxInputBytes, options.Limits.MaxInputBytes)
		options.PDFImport.Limits.MaxPages = min(options.PDFImport.Limits.MaxPages, int64(options.Limits.MaxPages))
	}
	return options, nil
}

func mergePDF(ctx context.Context, inputs []preparedSource, output io.Writer, maxPages int) error {
	streams := make([]io.ReadSeeker, len(inputs))
	total := 0
	for i, input := range inputs {
		count, err := api.PageCount(ctx, io.NewSectionReader(input.reader, 0, input.size), model.NewStatelessConfiguration())
		if err != nil {
			return fmt.Errorf("读取输入 %s 页数: %w", input.name, err)
		}
		if count > maxPages-total {
			return fmt.Errorf("%w: 输出页数上限 %d", ErrLimitExceeded, maxPages)
		}
		total += count
		streams[i] = io.NewSectionReader(input.reader, 0, input.size)
	}
	return api.MergeRaw(ctx, streams, output, false, model.NewStatelessConfiguration())
}

type preparedSource struct {
	name        string
	format      string
	reader      io.ReaderAt
	size        int64
	file        *os.File
	permissions []permissionmodel.ScopedDeclaration
}

func prepareSource(ctx context.Context, input Source, index int, limits Limits) (preparedSource, error) {
	name := input.Name
	if name == "" {
		name = input.Path
	}
	if name == "" {
		name = fmt.Sprintf("第 %d 个输入", index+1)
	}
	p := preparedSource{name: name}
	configured := 0
	if input.Path != "" {
		configured++
	}
	if input.Data != nil {
		configured++
	}
	if input.Reader != nil {
		configured++
	}
	if configured != 1 || (input.Reader != nil && input.Size <= 0) {
		return p, fmt.Errorf("输入 %s: %w", name, errInput)
	}
	switch {
	case input.Path != "":
		f, err := os.Open(input.Path)
		if err != nil {
			return p, fmt.Errorf("打开输入 %s: %w", name, err)
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = f.Close()
			if err == nil {
				err = errInput
			}
			return p, fmt.Errorf("读取输入 %s: %w", name, err)
		}
		p.file, p.reader, p.size = f, f, info.Size()
	case input.Data != nil:
		p.reader, p.size = bytes.NewReader(input.Data), int64(len(input.Data))
	default:
		p.reader, p.size = input.Reader, input.Size
	}
	p.reader = contextReaderAt{ctx: ctx, input: p.reader}
	err := checkSize(p.size, limits.MaxInputBytes, name)
	if err == nil {
		err = checkSize(p.size, limits.MaxTotalBytes, name)
	}
	if err == nil {
		p.format, err = detectFormat(p.reader, p.size)
	}
	if err != nil {
		if p.file != nil {
			_ = p.file.Close()
		}
		return preparedSource{}, fmt.Errorf("识别输入 %s: %w", name, err)
	}
	return p, nil
}

func detectFormat(input io.ReaderAt, size int64) (string, error) {
	header := make([]byte, 5)
	n, err := input.ReadAt(header, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if bytes.HasPrefix(header[:n], []byte("%PDF-")) {
		return "pdf", nil
	}
	if bytes.HasPrefix(header[:n], []byte("PK\x03\x04")) {
		pkg, err := container.OpenReaderAt(input, size)
		if err != nil {
			return "", err
		}
		defer func() { _ = pkg.Close() }()
		if pkg.Has(spec.RootDocument) {
			return "ofd", nil
		}
	}
	return "", errInputFormat
}

func (p *preparedSource) convert(ctx context.Context, directory string, options Options) (err error) {
	f, err := os.CreateTemp(directory, "input-*."+options.Format)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
		}
	}()
	writer := &limitedWriter{output: f, remaining: options.Limits.MaxInputBytes}
	switch p.format {
	case "pdf":
		err = pdfimport.Convert(ctx, io.NewSectionReader(p.reader, 0, p.size), writer, pdfimport.Options{PDFImportOptions: options.PDFImport})
	case "ofd":
		err = converter.Convert(ctx, "ofd", "pdf", packageSource{reader: p.reader, size: p.size}, writer,
			converter.WithPermissionPolicy(options.PermissionPolicy))
	}
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if p.file != nil {
		_ = p.file.Close()
	}
	p.file, p.reader, p.size, p.format = f, contextReaderAt{ctx: ctx, input: f}, info.Size(), options.Format
	return nil
}

func checkSize(size, limit int64, name string) error {
	if size > limit {
		return fmt.Errorf("%w: 输入 %s 字节数 %d，上限 %d", ErrLimitExceeded, name, size, limit)
	}
	return nil
}

type limitedWriter struct {
	output    io.Writer
	remaining int64
}

func (w *limitedWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.remaining {
		return 0, ErrLimitExceeded
	}
	n, err := w.output.Write(data)
	w.remaining -= int64(n)
	return n, err
}

type contextReaderAt struct {
	ctx   context.Context //nolint:containedctx // 随机访问适配器在本次合并期间将取消信号传入底层读操作。
	input io.ReaderAt
}

func (r contextReaderAt) ReadAt(data []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.input.ReadAt(data, offset)
	if canceled := r.ctx.Err(); canceled != nil {
		return n, canceled
	}
	return n, err
}

type packageSource struct {
	reader io.ReaderAt
	size   int64
}

func (s packageSource) OFDPackage() (*container.Package, error) {
	return container.OpenReaderAt(s.reader, s.size)
}

func (p *preparedSource) readPermissions(policy permission.Policy) error {
	if p.format != "ofd" || policy.Mode == permission.IgnoreDeclarations {
		return nil
	}
	pkg, err := container.OpenReaderAt(p.reader, p.size)
	if err != nil {
		return err
	}
	defer func() { _ = pkg.Close() }()
	p.permissions, err = permissionmodel.ReadPackage(pkg, nil, 64<<20)
	if err != nil {
		return fmt.Errorf("读取输入 %s 权限: %w", p.name, err)
	}
	return nil
}

type permissionWriter struct {
	output io.Writer
	check  func() error
}

func (w permissionWriter) Write(data []byte) (int, error) {
	if err := w.check(); err != nil {
		return 0, err
	}
	n, err := w.output.Write(data)
	if err == nil {
		err = w.check()
	}
	return n, err
}
