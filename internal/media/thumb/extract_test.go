package thumb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"github.com/klauspost/compress/zip"

	"github.com/zc310/ofd/internal/testutil"
)

func TestExtractFirstImageUsesExactEntry(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{G: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}

	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, content := range [][]byte{encoded.Bytes(), []byte("not an image")} {
		entry, err := archive.Create("image.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	filename := t.TempDir() + "/document.ofd"
	if err := os.WriteFile(filename, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	decoded, err := ExtractFirstImage(t.Context(), filename)
	if err != nil {
		t.Fatalf("ExtractFirstImage returned error: %v", err)
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("image bounds = %v, want %v", decoded.Bounds(), img.Bounds())
	}
	got := decoded.At(0, 0)
	if _, g, _, _ := got.RGBA(); g == 0 {
		t.Fatalf("decoded pixel = %v, want green pixel", got)
	}
}

func TestExtractFirstImageReturnsErrorForInvalidImage(t *testing.T) {
	filename := writeTestZip(t, map[string][]byte{"page.png": []byte("not an image")})
	if _, err := ExtractFirstImage(t.Context(), filename); err == nil {
		t.Fatal("ExtractFirstImage returned nil error for invalid image")
	}
}

func TestExtractFirstImageAcceptsBytesAndReader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	filename := writeTestZip(t, map[string][]byte{"image.png": encoded.Bytes()})
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}

	for name, input := range map[string]any{
		"bytes":  data,
		"reader": bytes.NewReader(data),
	} {
		t.Run(name, func(t *testing.T) {
			decoded, err := ExtractFirstImage(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}
			if decoded.Bounds().Dx() != 2 || decoded.Bounds().Dy() != 1 {
				t.Fatalf("bounds = %v; want 2x1", decoded.Bounds())
			}
		})
	}
}

func TestExtractFirstImageEnforcesPixelBudget(t *testing.T) {
	filename := writeTestZip(t, map[string][]byte{"huge.png": testutil.HugePNG(100000, 100000)})
	if _, err := ExtractFirstImage(t.Context(), filename); err == nil {
		t.Fatal("ExtractFirstImage accepted an image above the pixel budget")
	}
}

func TestExtractFirstImageHonorsMaxEntryBytes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	filename := writeTestZip(t, map[string][]byte{"image.png": encoded.Bytes()})
	if _, err := ExtractFirstImage(t.Context(), filename, ExtractOptions{MaxEntryBytes: 1}); err == nil {
		t.Fatal("ExtractFirstImage accepted an entry above the byte budget")
	}
}

func TestExtractFirstImageCancellation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	filename := writeTestZip(t, map[string][]byte{"image.png": encoded.Bytes()})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ExtractFirstImage(ctx, filename); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled extraction = %v; want context.Canceled", err)
	}
}

func TestIsImageExtension(t *testing.T) {
	for _, extension := range []string{".png", ".JPG", ".tiff", ".jb2", ".jbig2", ".jxl"} {
		if !IsImageExtension(extension) {
			t.Fatalf("IsImageExtension(%q) = false", extension)
		}
	}
	if IsImageExtension(".txt") {
		t.Fatal("IsImageExtension(.txt) = true")
	}
}

func writeTestZip(t *testing.T, files map[string][]byte) string {
	t.Helper()
	filename := t.TempDir() + "/document.ofd"
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			file.Close()
			t.Fatal(err)
		}
		if _, err := entry.Write(content); err != nil {
			archive.Close()
			file.Close()
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return filename
}
