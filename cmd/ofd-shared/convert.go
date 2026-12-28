//go:build cgo

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/klauspost/compress/zip"
	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/pkg/converter"
	chromahighlight "github.com/zc310/ofd/pkg/creator/highlight/chroma"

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
	if converter.IsImageFormat(to) && to != "tiff" && o.page == 0 {
		return convertPages(ctx, input, from, to, o)
	}
	opts := []converter.Option{converter.Page(int(o.page)), converter.WithCodeHighlighter(chromahighlight.New())}
	if o.dpi != 0 {
		opts = append(opts, converter.DPI(o.dpi))
	}
	var output bytes.Buffer
	if err := converter.Convert(ctx, from, to, input, &output, opts...); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// convertPages 一次解析并逐页编码，通过 ZIP 将多个独立产物交给宿主。
func convertPages(ctx context.Context, input any, from, to string, o convertOptions) ([]byte, error) {
	format, _ := converter.FormatByName(to) // 调用方已按注册表验证图片格式。
	var output bytes.Buffer
	archive := zip.NewWriter(contextio.Writer(ctx, &output))
	opts := []converter.Option{
		converter.Page(int(o.page)),
		converter.WithCodeHighlighter(chromahighlight.New()),
		converter.Writer(func(page int) (io.WriteCloser, error) {
			writer, err := archive.CreateHeader(&zip.FileHeader{
				Name:   fmt.Sprintf("page-%06d%s", page, format.Extensions[0]),
				Method: zip.Store,
			})
			if err != nil {
				return nil, err
			}
			return pageWriteCloser{writer}, nil
		}),
	}
	if o.dpi != 0 {
		opts = append(opts, converter.DPI(o.dpi))
	}
	convertErr := converter.Convert(ctx, from, to, input, nil, opts...)
	closeErr := archive.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := errors.Join(convertErr, closeErr); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

// 每页完成时不关闭整个 ZIP，归档在所有页面编码结束后统一关闭。
type pageWriteCloser struct {
	io.Writer
}

func (pageWriteCloser) Close() error { return nil }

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
