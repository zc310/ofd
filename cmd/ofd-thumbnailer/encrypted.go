package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"math"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/canvas/renderers/rasterizer"
)

// encryptedThumbnailSVG 仅使用矢量轮廓，不依赖系统字体或文档内的图片资源。
//
//go:embed encrypted.svg
var encryptedThumbnailSVG []byte

func generateEncryptedThumbnail(ctx context.Context, input, output string, size int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	scene, err := canvas.ParseSVG(bytes.NewReader(encryptedThumbnailSVG))
	if err != nil {
		return fmt.Errorf("parse encrypted thumbnail: %w", err)
	}
	if scene.W <= 0 || scene.H <= 0 || math.IsNaN(scene.W) || math.IsNaN(scene.H) || math.IsInf(scene.W, 0) || math.IsInf(scene.H, 0) {
		return ErrInvalidEncryptedThumbnail
	}
	resolution := canvas.DPMM(float64(size) / math.Max(scene.W, scene.H))
	if err := ctx.Err(); err != nil {
		return err
	}
	img := rasterizer.Draw(scene, resolution, canvas.DefaultColorSpace)
	return saveImage(ctx, input, output, img)
}
