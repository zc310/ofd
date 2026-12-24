// Command ofd-thumbnailer 从 OFD 首页或 ZIP 包中的图片生成 PNG 缩略图，
// 加密 OFD 使用固定的挂锁图案。
package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/pkg/thumbnail"
)

const timeoutDuration = 60 * time.Second

var (
	ErrInvalidArgs               = errors.New("invalid arguments")
	ErrInvalidSize               = errors.New("invalid size")
	ErrTimeout                   = errors.New("timeout after 60 seconds")
	ErrInvalidEncryptedThumbnail = errors.New("invalid encrypted thumbnail dimensions")
)

func main() {
	if err := runWithTimeout(); err != nil {
		slog.Error("failed to generate thumbnail", "error", err)
		os.Exit(1)
	}
}

func runWithTimeout() error {
	ctx, cancel := context.WithTimeout(context.Background(), timeoutDuration)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- realMain(ctx)
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ErrTimeout
	}
}

func realMain(ctx context.Context) error {
	return run(ctx, os.Args[1:])
}

func run(ctx context.Context, args []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) != 3 {
		return fmt.Errorf("%w: usage: %s <input> <output> <size>",
			ErrInvalidArgs, filepath.Base(os.Args[0]))
	}

	inputFile := args[0]
	outputFile := args[1]

	size, err := parseSize(args[2])
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidArgs, err)
	}
	if fileutil.SamePath(inputFile, outputFile) {
		return fmt.Errorf("%w: output must not overwrite input", ErrInvalidArgs)
	}

	err = thumbnail.Generate(ctx, inputFile, outputFile, thumbnail.Options{LongEdge: size})
	if errors.Is(err, thumbnail.ErrEncrypted) {
		return generateEncryptedThumbnail(ctx, inputFile, outputFile, size)
	}
	return err
}

func parseSize(sizeStr string) (int, error) {
	size, err := strconv.Atoi(sizeStr)
	if err != nil {
		return 0, err
	}
	if size < thumbnail.MinLongEdge || size > thumbnail.MaxLongEdge {
		return 0, fmt.Errorf("%w: must be between %d and %d pixels", ErrInvalidSize, thumbnail.MinLongEdge, thumbnail.MaxLongEdge)
	}
	return size, nil
}

// saveImage 将 img 以 PNG 原子写入 output；用于加密 OFD 的固定挂锁图案。
func saveImage(ctx context.Context, input, output string, img image.Image) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if fileutil.SamePath(input, output) {
		return fmt.Errorf("%w: output must not overwrite input", ErrInvalidArgs)
	}
	file, err := os.CreateTemp(filepath.Dir(output), ".ofd-thumbnail-*.png")
	if err != nil {
		return fmt.Errorf("create thumbnail: %w", err)
	}
	tempName := file.Name()
	defer func() { _ = os.Remove(tempName) }()
	encodeErr := thumbnail.EncodeImage(ctx, file, img)
	closeErr := file.Close()
	if encodeErr != nil {
		return fmt.Errorf("encode PNG: %w", encodeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close thumbnail: %w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if fileutil.SamePath(input, output) {
		return fmt.Errorf("%w: output must not overwrite input", ErrInvalidArgs)
	}
	if err := os.Rename(tempName, output); err != nil {
		return fmt.Errorf("publish thumbnail: %w", err)
	}
	return nil
}
