package thumbnail

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
)

func TestEncodeWritesPNG(t *testing.T) {
	data := testutil.ZIP(testutil.ZIPEntry{Name: "image.png", Data: testutil.PNG(color.RGBA{R: 255, A: 255})})
	var output bytes.Buffer
	if err := Encode(t.Context(), &output, data, Options{LongEdge: 16}); err != nil {
		t.Fatal(err)
	}
	img, format, err := image.Decode(bytes.NewReader(output.Bytes()))
	if err != nil || format != "png" {
		t.Fatalf("encoded format = %q, error = %v; want PNG", format, err)
	}
	if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
		t.Fatalf("encoded bounds = %v; want 16x8", img.Bounds())
	}
}

func TestEncodeImageRejectsNil(t *testing.T) {
	if err := EncodeImage(t.Context(), nil, image.NewRGBA(image.Rect(0, 0, 1, 1))); err == nil {
		t.Fatal("EncodeImage accepted a nil writer")
	}
	if err := EncodeImage(t.Context(), &bytes.Buffer{}, nil); err == nil {
		t.Fatal("EncodeImage accepted a nil image")
	}
}

type cancellingImage struct {
	image.Image

	cancel context.CancelFunc
}

func (img cancellingImage) At(x, y int) color.Color {
	img.cancel()
	return img.Image.At(x, y)
}

func TestEncodeImageCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	img := cancellingImage{Image: image.NewRGBA(image.Rect(0, 0, 2, 2)), cancel: cancel}
	var output bytes.Buffer
	if err := EncodeImage(ctx, &output, img); !errors.Is(err, context.Canceled) {
		t.Fatalf("EncodeImage error = %v; want context.Canceled", err)
	}
}

func TestGenerateWritesPNG(t *testing.T) {
	data := testutil.ZIP(testutil.ZIPEntry{Name: "image.png", Data: testutil.PNG(color.RGBA{R: 255, A: 255})})
	for name, input := range map[string]any{
		"bytes":  data,
		"reader": bytes.NewReader(data),
	} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "thumbnail")
			if err := Generate(t.Context(), input, output, Options{LongEdge: 16}); err != nil {
				t.Fatal(err)
			}
			img := readPNG(t, output)
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
			assertNoTemporaryThumbnails(t, filepath.Dir(output))
		})
	}
}

func TestGenerateStandaloneImage(t *testing.T) {
	for name, input := range map[string]any{
		"path":         writeTemp(t, "image.png", testutil.PNG(color.RGBA{R: 255, A: 255})),
		"bytes":        testutil.PNG(color.RGBA{R: 255, A: 255}),
		"no-extension": writeTemp(t, "image", testutil.PNG(color.RGBA{R: 255, A: 255})),
	} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), "thumbnail.png")
			if err := Generate(t.Context(), input, output, Options{LongEdge: 16}); err != nil {
				t.Fatal(err)
			}
			img := readPNG(t, output)
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
		})
	}
}

func TestGenerateOFDBytes(t *testing.T) {
	output := filepath.Join(t.TempDir(), "thumbnail.png")
	if err := Generate(t.Context(), testutil.MinimalOFD(200, 100), output, Options{LongEdge: 64}); err != nil {
		t.Fatal(err)
	}
	img := readPNG(t, output)
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 32 {
		t.Fatalf("thumbnail bounds = %v; want 64x32", img.Bounds())
	}
}

func TestGeneratePreservesExistingOutputOnFailure(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "thumbnail.png")
	if err := os.WriteFile(output, []byte("existing thumbnail"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Generate(t.Context(), testutil.ZIP(testutil.ZIPEntry{Name: "notes.txt", Data: []byte("not an image")}), output, Options{LongEdge: 16}); err == nil {
		t.Fatal("Generate accepted a ZIP without images")
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "existing thumbnail" {
		t.Fatalf("existing output changed: %q, %v", data, err)
	}
	assertNoTemporaryThumbnails(t, dir)
}

func TestGenerateRejectsOutputAlias(t *testing.T) {
	for _, kind := range []string{"same-path", "hardlink", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			input := writeTemp(t, "input.zip", testutil.ZIP(testutil.ZIPEntry{Name: "cover.png", Data: testutil.PNG(color.RGBA{A: 255})}))
			before, err := os.ReadFile(input)
			if err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(t.TempDir(), "thumbnail.png")
			switch kind {
			case "same-path":
				output = input
			case "hardlink":
				if err := os.Link(input, output); err != nil {
					t.Skipf("hardlinks unavailable: %v", err)
				}
			case "symlink":
				if err := os.Symlink(input, output); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			}
			if err := Generate(t.Context(), input, output, Options{LongEdge: 16}); !errors.Is(err, ErrOutputAlias) {
				t.Fatalf("alias output error = %v; want ErrOutputAlias", err)
			}
			after, err := os.ReadFile(input)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("input changed: error = %v", err)
			}
		})
	}
}

func TestGenerateRejectsEmptyOutput(t *testing.T) {
	if err := Generate(t.Context(), testutil.MinimalOFD(200, 100), "", Options{LongEdge: 16}); err == nil {
		t.Fatal("Generate accepted an empty output path")
	}
}

func TestGenerateCancellationPreservesExistingOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "thumbnail.png")
	if err := os.WriteFile(output, []byte("existing thumbnail"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Generate(ctx, testutil.MinimalOFD(200, 100), output, Options{LongEdge: 64}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Generate error = %v; want context.Canceled", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "existing thumbnail" {
		t.Fatalf("existing output changed: %q, %v", data, err)
	}
	assertNoTemporaryThumbnails(t, dir)
}

func assertNoTemporaryThumbnails(t *testing.T, dir string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, ".ofd-thumbnail-*.png"))
	if err != nil || len(paths) != 0 {
		t.Fatalf("temporary thumbnails = %v, error = %v", paths, err)
	}
}
