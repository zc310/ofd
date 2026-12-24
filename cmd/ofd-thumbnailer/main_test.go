package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/thumbnail"
)

func TestParseSizeRejectsOutOfRangeAndOverflow(t *testing.T) {
	for _, text := range []string{"0", "-1", "4097", "not-a-size", strconv.Itoa(int(^uint(0) >> 1)), "999999999999999999999999"} {
		if size, err := parseSize(text); err == nil {
			t.Errorf("parseSize(%q) = %d, want error", text, size)
		}
	}
	for _, size := range []int{1, 128, thumbnail.MaxLongEdge} {
		if got, err := parseSize(strconv.Itoa(size)); err != nil || got != size {
			t.Errorf("parseSize(%d) = %d, %v", size, got, err)
		}
	}
}

func TestRunZIPUsesFirstDecodableImageAndAlwaysWritesPNG(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	input := writeTemp(t, "images.zip", testutil.ZIP(
		testutil.ZIPEntry{Name: "notes.txt", Data: []byte("not an image")},
		testutil.ZIPEntry{Name: "broken.png", Data: []byte("not a PNG")},
		testutil.ZIPEntry{Name: "first.png", Data: testutil.PNG(red)},
		testutil.ZIPEntry{Name: "second.png", Data: testutil.PNG(color.RGBA{B: 255, A: 255})},
	))
	for _, name := range []string{"thumbnail.png", "thumbnail", "thumbnail.jpg"} {
		t.Run(name, func(t *testing.T) {
			output := filepath.Join(t.TempDir(), name)
			if err := run(context.Background(), []string{input, output, "16"}); err != nil {
				t.Fatal(err)
			}
			img := readThumbnail(t, output)
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
			if pixel := color.RGBAModel.Convert(img.At(8, 4)); pixel != red {
				t.Fatalf("thumbnail pixel = %v; want first decodable image", pixel)
			}
			assertNoTemporaryThumbnails(t, filepath.Dir(output))
		})
	}
}

func TestRunStandaloneImage(t *testing.T) {
	for name, filename := range map[string]string{
		"png":          "image.png",
		"no-extension": "image",
	} {
		t.Run(name, func(t *testing.T) {
			input := writeTemp(t, filename, testutil.PNG(color.RGBA{R: 255, A: 255}))
			output := filepath.Join(t.TempDir(), "thumbnail.png")
			if err := run(context.Background(), []string{input, output, "16"}); err != nil {
				t.Fatal(err)
			}
			img := readThumbnail(t, output)
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
		})
	}
}

func TestRunRejectsOutputAliasesWithoutChangingInput(t *testing.T) {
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
			if err := run(context.Background(), []string{input, output, "16"}); !errors.Is(err, ErrInvalidArgs) {
				t.Fatalf("alias output error = %v; want ErrInvalidArgs", err)
			}
			after, err := os.ReadFile(input)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("input changed: error = %v", err)
			}
		})
	}
}

func TestRunRejectsInvalidArgumentsAndCancelledContext(t *testing.T) {
	for _, args := range [][]string{nil, {"input.zip", "output.png"}, {"input.zip", "output.png", "4097"}} {
		if err := run(context.Background(), args); !errors.Is(err, ErrInvalidArgs) {
			t.Errorf("run(%v) = %v; want ErrInvalidArgs", args, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, []string{"missing.zip", "output.png", "128"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run = %v; want context.Canceled", err)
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

func TestSaveImageCancellationPreservesExistingOutput(t *testing.T) {
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.zip"), filepath.Join(dir, "thumbnail.png")
	if err := os.WriteFile(input, testutil.ZIP(testutil.ZIPEntry{Name: "cover.png", Data: testutil.PNG(color.RGBA{A: 255})}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, []byte("existing thumbnail"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	img := cancellingImage{Image: image.NewRGBA(image.Rect(0, 0, 2, 2)), cancel: cancel}
	if err := saveImage(ctx, input, output, img); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled save = %v", err)
	}
	data, err := os.ReadFile(output)
	if err != nil || string(data) != "existing thumbnail" {
		t.Fatalf("existing output changed: %q, %v", data, err)
	}
	assertNoTemporaryThumbnails(t, dir)
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readThumbnail(t *testing.T, path string) image.Image {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	img, format, err := image.Decode(file)
	if err != nil || format != "png" {
		t.Fatalf("thumbnail format = %q, error = %v; want PNG", format, err)
	}
	return img
}

func assertNoTemporaryThumbnails(t *testing.T, dir string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, ".ofd-thumbnail-*.png"))
	if err != nil || len(paths) != 0 {
		t.Fatalf("temporary thumbnails = %v, error = %v", paths, err)
	}
}
