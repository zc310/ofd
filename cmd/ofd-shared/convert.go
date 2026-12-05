//go:build cgo

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/pkg/converter"

	// 与转换 CLI 保持一致，注册现有导入器及直接转换器。
	_ "github.com/zc310/ofd/pkg/converter/import/csv"
	_ "github.com/zc310/ofd/pkg/converter/import/eml"
	_ "github.com/zc310/ofd/pkg/converter/import/html"
	_ "github.com/zc310/ofd/pkg/converter/import/image"
	_ "github.com/zc310/ofd/pkg/converter/import/markdown"
	_ "github.com/zc310/ofd/pkg/converter/import/office"
	_ "github.com/zc310/ofd/pkg/converter/import/pdf"
	_ "github.com/zc310/ofd/pkg/converter/import/svg"
	_ "github.com/zc310/ofd/pkg/converter/import/xps"
)

type convertOptions struct {
	page int32
	dpi  float64
}

func validate(from, to string, o convertOptions) (string, string, error) {
	if o.page < 0 || o.dpi < 0 || math.IsNaN(o.dpi) || math.IsInf(o.dpi, 0) {
		return "", "", fmt.Errorf("%w：页码或 DPI 无效", errArgument)
	}
	from = strings.ToLower(strings.TrimSpace(from))
	if from != "" && from != "ofd" {
		importer, ok := converter.ImporterByName(from)
		if !ok {
			return "", "", fmt.Errorf("%w：输入格式 %q", errUnsupported, from)
		}
		from = importer.Name()
	}
	to = strings.ToLower(strings.TrimSpace(to))
	if to == "" {
		return "", "", fmt.Errorf("%w：未指定输出格式", errArgument)
	}
	if to == "ofd" {
		if from == "ofd" {
			return "", "", fmt.Errorf("%w：输入和输出不能都是 OFD", errArgument)
		}
		return from, to, nil
	}
	format, ok := converter.FormatByName(to)
	if !ok {
		return "", "", fmt.Errorf("%w：输出格式 %q", errUnsupported, to)
	}
	if converter.IsImageFormat(format.Name) && format.Name != "tiff" && o.page == 0 {
		return "", "", fmt.Errorf("%w：逐页图片输出必须指定 page；多页输出可使用 TIFF", errArgument)
	}
	return from, format.Name, nil
}

func convert(input any, from, to string, o convertOptions, call callOptions) ([]byte, error) {
	ctx, cancel, err := call.context()
	if err != nil {
		return nil, err
	}
	defer cancel()
	return convertContext(ctx, input, from, to, o)
}

func convertContext(ctx context.Context, input any, from, to string, o convertOptions) ([]byte, error) {
	from, to, err := validate(from, to, o)
	if err != nil {
		return nil, err
	}
	opts := []converter.Option{converter.Page(int(o.page))}
	if o.dpi != 0 {
		opts = append(opts, converter.DPI(o.dpi))
	}
	var output bytes.Buffer
	if err := converter.Convert(ctx, from, to, input, &output, opts...); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func convertFile(input, output, from, to string, o convertOptions, call callOptions) error {
	if input == "" || output == "" {
		return fmt.Errorf("%w：输入和输出路径不能为空", errArgument)
	}
	// 提前报告目标冲突；真正写入时仍通过 O_EXCL 防止检查后的竞争。
	if _, err := os.Lstat(output); err == nil {
		return &os.PathError{Op: "create", Path: output, Err: os.ErrExist}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ctx, cancel, err := call.context()
	if err != nil {
		return err
	}
	defer cancel()
	data, err := convertContext(ctx, input, from, to, o)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := contextio.Writer(ctx, file).Write(data)
	closeErr := file.Close()
	if err := errors.Join(ctx.Err(), writeErr, closeErr); err != nil {
		return errors.Join(err, os.Remove(output))
	}
	return nil
}
