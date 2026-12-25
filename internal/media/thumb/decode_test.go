package thumb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/kovidgoyal/jxl"

	"github.com/zc310/ofd/internal/testutil"
)

func TestDecodeImageAcceptsPathBytesAndReader(t *testing.T) {
	data := testutil.PNG(color.RGBA{R: 255, A: 255})
	filename := writeTestFile(t, "image.png", data)
	for name, input := range map[string]any{
		"path":   filename,
		"bytes":  data,
		"reader": bytes.NewReader(data),
	} {
		t.Run(name, func(t *testing.T) {
			img, err := DecodeImage(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
				t.Fatalf("bounds = %v; want 2x1", img.Bounds())
			}
		})
	}
}

func TestDecodeImageJPEG(t *testing.T) {
	img, err := DecodeImage(t.Context(), testutil.JPEG(color.RGBA{G: 255, A: 255}))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
		t.Fatalf("bounds = %v; want 2x1", img.Bounds())
	}
}

func TestDecodeImageJXL(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 2, 1))
	source.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	source.SetRGBA(1, 0, color.RGBA{B: 255, A: 255})
	var encoded bytes.Buffer
	if err := jxl.Encode(&encoded, source, jxl.EncodeOptions{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	img, err := DecodeImage(t.Context(), encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 2 || img.Bounds().Dy() != 1 {
		t.Fatalf("bounds = %v; want 2x1", img.Bounds())
	}
}

func TestDecodeImageEnforcesPixelBudget(t *testing.T) {
	if _, err := DecodeImage(t.Context(), testutil.HugePNG(100000, 100000)); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("DecodeImage error = %v; want ErrImageTooLarge", err)
	}
	data := testutil.PNG(color.RGBA{A: 255})
	if _, err := DecodeImage(t.Context(), data, DecodeOptions{MaxPixels: 1}); !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("DecodeImage with MaxPixels=1 error = %v; want ErrImageTooLarge", err)
	}
	if _, err := DecodeImage(t.Context(), data, DecodeOptions{MaxPixels: 2}); err != nil {
		t.Fatalf("DecodeImage with MaxPixels=2: %v", err)
	}
}

func TestDecodeImageRejectsInvalidInput(t *testing.T) {
	for name, input := range map[string]any{
		"nil":           nil,
		"empty-path":    "",
		"empty-bytes":   []byte{},
		"empty-reader":  bytes.NewReader(nil),
		"unsupported":   42,
		"invalid-image": []byte("not an image"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeImage(t.Context(), input); err == nil {
				t.Fatal("DecodeImage accepted invalid input")
			}
		})
	}
}

func TestDecodeImageMissingFile(t *testing.T) {
	_, err := DecodeImage(t.Context(), filepath.Join(t.TempDir(), "missing.png"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("DecodeImage error = %v; want os.ErrNotExist", err)
	}
}

func TestDecodeImageCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DecodeImage(ctx, testutil.PNG(color.RGBA{A: 255})); !errors.Is(err, context.Canceled) {
		t.Fatalf("DecodeImage error = %v; want context.Canceled", err)
	}
}

func writeTestFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(filename, data, 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}
