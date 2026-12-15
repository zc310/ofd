package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/zc310/ofd/pkg/converter"
)

var (
	errExternalConfigAsOutput = errors.New("输出文件不能覆盖外部转换配置")
	errExternalOutputType     = errors.New("输出路径必须指向普通文件")
)

func convertExternalPDF(opts *options, to string) error {
	convert := func(out io.Writer) error {
		return converter.Convert(opts.ctx, opts.from, to, opts.input, out,
			converter.WithExternalPDFRoutes(opts.externalPDF.Route),
			converter.WithPDFImportOptions(opts.pdfImportOptions()),
			converter.WithTempDir(opts.tempDir),
			converter.WithOfficeTimeout(time.Duration(opts.officeTimeout)*time.Second),
		)
	}
	if opts.output == "" || opts.output == "-" {
		return convert(os.Stdout)
	}

	target := ensureExtension(opts.output, to)
	if sameFilePath(opts.input, target) {
		return usageError(ErrInputOutputSame)
	}
	if opts.configFile != "" && sameFilePath(opts.configFile, target) {
		return usageError(errExternalConfigAsOutput)
	}
	info, err := os.Lstat(target)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("检查输出文件失败: %w", err)
	}
	if info != nil && !info.Mode().IsRegular() {
		return usageError(errExternalOutputType)
	}

	// 在目标目录内暂存，整个转换成功后再替换已有文件。
	staged, err := os.CreateTemp(filepath.Dir(target), ".ofd-converter-*")
	if err != nil {
		return fmt.Errorf("创建临时输出文件失败: %w", err)
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	if err := convert(staged); err != nil {
		return err
	}
	if info != nil {
		if err := staged.Chmod(info.Mode().Perm()); err != nil {
			return fmt.Errorf("设置输出文件权限失败: %w", err)
		}
	}
	if err := staged.Close(); err != nil {
		return fmt.Errorf("关闭临时输出文件失败: %w", err)
	}
	if opts.ctx != nil {
		if err := opts.ctx.Err(); err != nil {
			return err
		}
	}
	if err := os.Rename(staged.Name(), target); err != nil {
		return fmt.Errorf("替换输出文件失败: %w", err)
	}
	return nil
}
