package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zip"
	"github.com/kovidgoyal/jxl"

	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/testutil"
)

func TestDecodePackageImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	filename := writeTestZip(t, map[string][]byte{"image.png": encoded.Bytes()})

	archive, err := container.OpenFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()

	decoded, err := Decode(archive, "image.png")
	if err != nil {
		t.Fatalf("Decode returned error: %v", err)
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("image bounds = %v, want %v", decoded.Bounds(), img.Bounds())
	}
}

func TestDecodeUsesOpenForStreamableReader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	reader := &streamableContentReader{data: encoded.Bytes()}

	decoded, err := Decode(reader, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	if !reader.opened {
		t.Fatal("Decode did not use Open")
	}
	if reader.read {
		t.Fatal("Decode used Read instead of Open")
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("image bounds = %v, want %v", decoded.Bounds(), img.Bounds())
	}
}

func TestDecodeUsesReadForNonStreamableReader(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}

	decoded, err := Decode(readOnlyContentReader{data: encoded.Bytes()}, "image.png")
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("image bounds = %v, want %v", decoded.Bounds(), img.Bounds())
	}
}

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

func TestDecodeRejectsClosedPackage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	filename := writeTestZip(t, map[string][]byte{"image.png": encoded.Bytes()})
	archive, err := container.OpenFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	entry := archive.Entries()[0]
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(archive, entry.Path); err == nil {
		t.Fatal("Decode succeeded for a closed package")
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

type streamableContentReader struct {
	data   []byte
	opened bool
	read   bool
}

func (r *streamableContentReader) Open(string) (io.ReadCloser, error) {
	r.opened = true
	return io.NopCloser(bytes.NewReader(r.data)), nil
}

func (r *streamableContentReader) Read(string) ([]byte, error) {
	r.read = true
	return nil, errors.New("Read should not be called")
}

type readOnlyContentReader struct {
	data []byte
}

func (r readOnlyContentReader) Read(string) ([]byte, error) {
	return r.data, nil
}
