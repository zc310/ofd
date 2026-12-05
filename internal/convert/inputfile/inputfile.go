// Package inputfile 为外部转换工具准备可取消、可限量的临时输入文件。
package inputfile

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/zc310/ofd/internal/contextio"
)

var (
	errEmptyInput = errors.New("输入文件名为空")
	errInputType  = errors.New("不支持的输入类型")
	errInputLimit = errors.New("临时输入超过大小上限")
)

// Options 配置临时输入；Limit 为正时限制非路径输入的字节数，0 或负值不限制。
type Options struct {
	TempDir   string
	Extension string
	Limit     int64
}

// Prepare 保留路径输入，将 []byte 或 io.Reader 流式写入带格式后缀的临时文件。
// 成功后调用方负责调用 cleanup；失败时自动清理。取消错误原样返回 ctx.Err()。
func Prepare(ctx context.Context, input any, options Options) (string, func(), error) {
	cleanup := func() {}
	if err := ctx.Err(); err != nil {
		return "", cleanup, err
	}
	var reader io.Reader
	switch value := input.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return "", cleanup, errEmptyInput
		}
		return value, cleanup, nil
	case []byte:
		reader = bytes.NewReader(value)
	case io.Reader:
		reader = value
	default:
		return "", cleanup, fmt.Errorf("%w %T", errInputType, input)
	}
	file, err := os.CreateTemp(options.TempDir, "ofd-input-*"+options.Extension)
	if err != nil {
		return "", cleanup, fmt.Errorf("创建临时输入失败: %w", err)
	}
	path := file.Name()
	remove := func() { _ = os.Remove(path) }
	err = copyInput(file, contextio.Reader(ctx, reader), options.Limit)
	closeErr := file.Close()
	if canceled := ctx.Err(); canceled != nil {
		err = canceled
	} else if err != nil {
		err = fmt.Errorf("写入临时输入失败: %w", err)
	} else if closeErr != nil {
		err = fmt.Errorf("关闭临时输入失败: %w", closeErr)
	}
	if err != nil {
		remove()
		return "", cleanup, err
	}
	return path, remove, nil
}

func copyInput(output io.Writer, reader io.Reader, limit int64) error {
	var err error
	if limit > 0 {
		var written int64
		written, err = io.Copy(output, io.LimitReader(reader, limit))
		if err == nil && written == limit {
			// 最多多读一个字节确认超限，避免 Limit+1 溢出或把超限数据写入磁盘。
			var extra [1]byte
			n, readErr := io.ReadFull(reader, extra[:])
			if n > 0 {
				err = fmt.Errorf("%w %d 字节", errInputLimit, limit)
			} else if readErr != io.EOF {
				err = readErr
			}
		}
	} else {
		_, err = io.Copy(output, reader)
	}
	return err
}
