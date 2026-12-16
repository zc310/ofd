package external

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/convert/inputfile"
	"github.com/zc310/ofd/internal/convert/process"
	"github.com/zc310/ofd/internal/pdf2ofd"
	"github.com/zc310/ofd/pkg/converter"
)

const (
	defaultTimeout = 2 * time.Minute
	maxCommandLog  = 64 << 10
)

var (
	errInputNotRegular = errors.New("外部转换输入必须是普通文件")
	errInvalidPDF      = errors.New("外部命令未生成有效的 PDF")
)

func (p *provider) convert(input any, output io.Writer, conv *converter.Converter, extension, to string) (err error) {
	ctx := conv.Context()
	defer func() {
		if canceled := ctx.Err(); canceled != nil {
			err = canceled
		} else if err != nil {
			err = fmt.Errorf("外部转换后端 %q: %w", p.name, err)
		}
	}()

	options, err := conv.PDFImportOptions().Normalize()
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp(conv.TempDir(), "ofd-external-")
	if err != nil {
		return fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(workDir)
	workDir, err = filepath.Abs(workDir)
	if err != nil {
		return err
	}
	inputPath, cleanup, err := inputfile.Prepare(ctx, input, inputfile.Options{
		TempDir: workDir, Extension: extension, Limit: conv.TempInputLimit(),
	})
	if err != nil {
		return err
	}
	defer cleanup()
	inputPath, err = filepath.Abs(inputPath)
	if err != nil {
		return err
	}
	info, err := os.Stat(inputPath)
	if err != nil {
		return fmt.Errorf("读取转换输入失败: %w", err)
	}
	if !info.Mode().IsRegular() {
		return errInputNotRegular
	}

	pdfPath := filepath.Join(workDir, "output.pdf")
	log, err := p.run(ctx, inputPath, pdfPath, conv.OfficeTimeout())
	if err != nil {
		return withCommandLog(err, log)
	}
	pdf, err := openPDF(pdfPath, options.Limits.MaxInputBytes)
	if err != nil {
		return withCommandLog(err, log)
	}
	defer pdf.Close()
	if to == "ofd" {
		return pdf2ofd.ConvertWithOptions(ctx, pdf, output, "", options)
	}
	return writePDF(ctx, pdf, output, options.Limits)
}

func (p *provider) run(ctx context.Context, inputPath, pdfPath string, timeout time.Duration) (string, error) {
	if p.slots != nil {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case p.slots <- struct{}{}:
			defer func() { <-p.slots }()
		}
	}
	if p.Timeout > 0 {
		timeout = p.Timeout
	}
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	replacer := strings.NewReplacer(inputPlaceholder, inputPath, outputPlaceholder, pdfPath)
	args := make([]string, len(p.Args))
	for i, arg := range p.Args {
		args[i] = replacer.Replace(arg)
	}
	commandPath := p.Command
	if filepath.Base(commandPath) != commandPath {
		absolute, err := filepath.Abs(commandPath)
		if err != nil {
			return "", err
		}
		commandPath = absolute
	}
	command := exec.CommandContext(runCtx, commandPath, args...)
	command.Dir = filepath.Dir(pdfPath)
	process.Configure(command)
	var log commandLog
	command.Stdout, command.Stderr = &log, &log
	err := command.Run()
	if canceled := ctx.Err(); canceled != nil {
		return "", canceled
	}
	if deadline := runCtx.Err(); deadline != nil {
		return log.String(), fmt.Errorf("外部命令 %q 超时（%s）: %w", p.Command, timeout, deadline)
	}
	if err != nil {
		return log.String(), fmt.Errorf("执行 %q 失败: %w", p.Command, err)
	}
	return log.String(), nil
}

type commandLog struct {
	buffer bytes.Buffer
}

func (w *commandLog) Write(data []byte) (int, error) {
	size := min(len(data), max(0, maxCommandLog-w.Len()))
	_, _ = w.buffer.Write(data[:size])
	return len(data), nil
}

func (w *commandLog) Len() int {
	return w.buffer.Len()
}

func (w *commandLog) String() string {
	return w.buffer.String()
}

func withCommandLog(err error, log string) error {
	if message := strings.TrimSpace(log); message != "" {
		return fmt.Errorf("%w: %s", err, message)
	}
	return err
}

func openPDF(path string, limit int64) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidPDF, err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, errInvalidPDF
	}
	if info.Size() > limit {
		return nil, &converter.PDFImportLimitError{Resource: "input_bytes", Limit: limit, Actual: info.Size()}
	}
	return os.Open(path)
}

func writePDF(ctx context.Context, pdf *os.File, output io.Writer, limits converter.PDFImportLimits) error {
	conf := model.NewStatelessConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	conf.Limits.MaxInputBytes = limits.MaxInputBytes
	conf.Limits.MaxStreamBytes = limits.MaxStreamBytes
	conf.Limits.MaxDecodeBytes = limits.MaxDecodedStreamBytes
	conf.Limits.MaxImagePixels = limits.MaxImagePixels
	conf.Limits.MaxObjectCount = int(limits.MaxObjects)
	conf.Limits.MaxXRefEntries = int(limits.MaxObjects)
	conf.Limits.MaxObjectStreamCount = int(limits.MaxObjects)
	conf.Limits.MaxRecursionDepth = int(limits.MaxDepth)

	document, err := api.ReadAndValidate(ctx, pdf, conf)
	if err != nil {
		return fmt.Errorf("%w: %w", errInvalidPDF, err)
	}
	if document.PageCount == 0 {
		return errInvalidPDF
	}
	if int64(document.PageCount) > limits.MaxPages {
		return &converter.PDFImportLimitError{Resource: "pages", Limit: limits.MaxPages, Actual: int64(document.PageCount)}
	}
	if _, err := pdf.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err = io.Copy(output, contextio.Reader(ctx, pdf))
	return err
}
