package thumbnail_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/zc310/ofd/pkg/thumbnail"
)

func ExampleRender() {
	img, err := thumbnail.Render(context.Background(), minimalImageZIP(), thumbnail.Options{LongEdge: 16})
	if err != nil {
		panic(err)
	}
	fmt.Println(img.Bounds().Dx(), img.Bounds().Dy())
	// Output: 16 8
}

func ExampleGenerate() {
	dir, err := os.MkdirTemp("", "ofd-thumbnail-example-")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	output := filepath.Join(dir, "thumbnail.png")
	if err := thumbnail.Generate(context.Background(), minimalImageZIP(), output, thumbnail.Options{LongEdge: 16}); err != nil {
		panic(err)
	}
	_, err = os.Stat(output)
	fmt.Println(err == nil)
	// Output: true
}

func minimalImageZIP() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	img.SetRGBA(1, 0, color.RGBA{B: 255, A: 255})
	var pngBuffer bytes.Buffer
	if err := png.Encode(&pngBuffer, img); err != nil {
		panic(err)
	}
	var zipBuffer bytes.Buffer
	archive := zip.NewWriter(&zipBuffer)
	writer, err := archive.Create("cover.png")
	if err != nil {
		panic(err)
	}
	if _, err := writer.Write(pngBuffer.Bytes()); err != nil {
		panic(err)
	}
	if err := archive.Close(); err != nil {
		panic(err)
	}
	return zipBuffer.Bytes()
}
