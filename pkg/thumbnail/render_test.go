package thumbnail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/crypt"
)

func TestRenderOFDUsesFirstPageAndScalesBeforeRasterizing(t *testing.T) {
	for _, dimensions := range [][2]float64{{200, 100}, {1e12, 1e12}} {
		t.Run(fmt.Sprint(dimensions), func(t *testing.T) {
			data := testutil.MinimalOFD(dimensions[0], dimensions[1])
			for name, input := range map[string]any{
				"path":   writeTemp(t, "input.ofd", data),
				"bytes":  data,
				"reader": bytes.NewReader(data),
			} {
				t.Run(name, func(t *testing.T) {
					img, err := Render(t.Context(), input, Options{LongEdge: 64})
					if err != nil {
						t.Fatal(err)
					}
					wantHeight := int(64 * dimensions[1] / dimensions[0])
					if img.Bounds().Dx() != 64 || img.Bounds().Dy() != wantHeight {
						t.Fatalf("thumbnail bounds = %v; want 64x%d", img.Bounds(), wantHeight)
					}
					red, green, blue, alpha := img.At(32, wantHeight/2).RGBA()
					if red < 0xff00 || green != 0 || blue != 0 || alpha != 0xffff {
						t.Fatalf("first page center = %d,%d,%d,%d; want opaque red", red, green, blue, alpha)
					}
				})
			}
		})
	}
}

func TestResolutionEnforcesPixelBudget(t *testing.T) {
	for _, dimensions := range [][2]float64{{210, 297}, {1e19, 1e19}, {math.MaxFloat64, math.MaxFloat64}} {
		resolution, err := resolution(dimensions[0], dimensions[1], MaxLongEdge)
		if err != nil {
			t.Fatal(err)
		}
		width := math.Ceil(dimensions[0] * resolution.DPMM())
		height := math.Ceil(dimensions[1] * resolution.DPMM())
		if width < 1 || height < 1 || width > MaxLongEdge || height > MaxLongEdge || int64(width)*int64(height) > maxRasterPixels {
			t.Fatalf("raster dimensions outside budget: %gx%g", width, height)
		}
	}
	for _, dimensions := range [][2]float64{{0, 10}, {-1, 10}, {math.NaN(), 10}, {10, math.Inf(1)}, {1e19, 10}, {math.SmallestNonzeroFloat64, math.SmallestNonzeroFloat64}} {
		if _, err := resolution(dimensions[0], dimensions[1], 128); !errors.Is(err, ErrUnsafePage) {
			t.Errorf("unsafe dimensions %v error = %v; want ErrUnsafePage", dimensions, err)
		}
	}
}

func TestRenderRejectsUnsafePage(t *testing.T) {
	data := testutil.MinimalOFD(1e19, 10)
	_, err := Render(t.Context(), data, Options{LongEdge: 128})
	if !errors.Is(err, ErrUnsafePage) {
		t.Fatalf("Render error = %v; want ErrUnsafePage", err)
	}
}

func TestRenderZIPUsesFirstDecodableImage(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	data := testutil.ZIP(
		testutil.ZIPEntry{Name: "notes.txt", Data: []byte("not an image")},
		testutil.ZIPEntry{Name: "broken.png", Data: []byte("not a PNG")},
		testutil.ZIPEntry{Name: "first.png", Data: testutil.PNG(red)},
		testutil.ZIPEntry{Name: "second.png", Data: testutil.PNG(color.RGBA{B: 255, A: 255})},
	)
	for name, input := range map[string]any{
		"path":   writeTemp(t, "images.zip", data),
		"bytes":  data,
		"reader": bytes.NewReader(data),
	} {
		t.Run(name, func(t *testing.T) {
			img, err := Render(t.Context(), input, Options{LongEdge: 16})
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
			if pixel := color.RGBAModel.Convert(img.At(8, 4)); pixel != red {
				t.Fatalf("thumbnail pixel = %v; want first decodable image", pixel)
			}
		})
	}
}

func TestRenderStandalonePNG(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	data := testutil.PNG(red)
	for name, input := range map[string]any{
		"path":              writeTemp(t, "image.png", data),
		"bytes":             data,
		"reader":            bytes.NewReader(data),
		"no-extension":      writeTemp(t, "image", data),
		"unknown-extension": writeTemp(t, "image.dat", data),
	} {
		t.Run(name, func(t *testing.T) {
			img, err := Render(t.Context(), input, Options{LongEdge: 16})
			if err != nil {
				t.Fatal(err)
			}
			if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
				t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
			}
			if pixel := color.RGBAModel.Convert(img.At(8, 4)); pixel != red {
				t.Fatalf("thumbnail pixel = %v; want red", pixel)
			}
		})
	}
}

func TestRenderStandaloneJPEG(t *testing.T) {
	img, err := Render(t.Context(), writeTemp(t, "image.jpg", testutil.JPEG(color.RGBA{R: 255, A: 255})), Options{LongEdge: 16})
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
		t.Fatalf("thumbnail bounds = %v; want 16x8", img.Bounds())
	}
}

func TestRenderRejectsInvalidImage(t *testing.T) {
	broken := writeTemp(t, "broken.png", []byte("not an image"))
	if _, err := Render(t.Context(), broken, Options{LongEdge: 16}); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("Render broken image error = %v; want ErrInvalidImage", err)
	}
	if _, err := Render(t.Context(), []byte("not an image"), Options{LongEdge: 16}); err == nil {
		t.Fatal("Render accepted invalid image bytes")
	}
}

func TestRenderImageMissingFile(t *testing.T) {
	_, err := Render(t.Context(), filepath.Join(t.TempDir(), "missing.png"), Options{LongEdge: 16})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Render missing image error = %v; want os.ErrNotExist", err)
	}
}

func TestRenderRejectsZIPWithoutImages(t *testing.T) {
	data := testutil.ZIP(testutil.ZIPEntry{Name: "notes.txt", Data: []byte("not an image")})
	_, err := Render(t.Context(), data, Options{LongEdge: 16})
	if !errors.Is(err, ErrNoSupportedImage) {
		t.Fatalf("Render error = %v; want ErrNoSupportedImage", err)
	}
}

func TestRenderEnforcesSourcePixelBudget(t *testing.T) {
	zipData := testutil.ZIP(testutil.ZIPEntry{Name: "huge.png", Data: testutil.HugePNG(100000, 100000)})
	_, err := Render(t.Context(), zipData, Options{LongEdge: 16})
	if !errors.Is(err, ErrNoSupportedImage) {
		t.Fatalf("Render error = %v; want ErrNoSupportedImage", err)
	}

	hugePath := writeTemp(t, "huge.png", testutil.HugePNG(100000, 100000))
	if _, err := Render(t.Context(), hugePath, Options{LongEdge: 16}); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("Render huge image error = %v; want ErrInvalidImage", err)
	}

	small := testutil.ZIP(testutil.ZIPEntry{Name: "image.png", Data: testutil.PNG(color.RGBA{A: 255})})
	if _, err := Render(t.Context(), small, Options{LongEdge: 16, MaxSourcePixels: 1}); !errors.Is(err, ErrNoSupportedImage) {
		t.Fatalf("Render with MaxSourcePixels=1 error = %v; want ErrNoSupportedImage", err)
	}
	if _, err := Render(t.Context(), small, Options{LongEdge: 16, MaxSourcePixels: 2}); err != nil {
		t.Fatalf("Render with MaxSourcePixels=2: %v", err)
	}

	smallPath := writeTemp(t, "image.png", testutil.PNG(color.RGBA{A: 255}))
	if _, err := Render(t.Context(), smallPath, Options{LongEdge: 16, MaxSourcePixels: 1}); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("Render image with MaxSourcePixels=1 error = %v; want ErrInvalidImage", err)
	}
	if _, err := Render(t.Context(), smallPath, Options{LongEdge: 16, MaxSourcePixels: 2}); err != nil {
		t.Fatalf("Render image with MaxSourcePixels=2: %v", err)
	}
}

func TestRenderEncryptedOFDReturnsErrEncrypted(t *testing.T) {
	plain := testutil.MinimalOFD(200, 100)
	for _, test := range []struct {
		name    string
		options crypt.EncryptOptions
	}{
		{"whole-document", crypt.EncryptOptions{}},
		{"plaintext-root", crypt.EncryptOptions{KeepRoot: true}},
		{"second-page-only", crypt.EncryptOptions{Entries: []string{"Doc_0/Pages/Second.xml"}}},
		{"plaintext-map", crypt.EncryptOptions{PlaintextMap: true}},
		{"independent-keys", crypt.EncryptOptions{IndependentKeys: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			encrypted := encryptOFD(t, plain, test.options)
			for name, input := range map[string]any{
				"path":  writeTemp(t, "encrypted.ofd", encrypted),
				"bytes": encrypted,
			} {
				t.Run(name, func(t *testing.T) {
					_, err := Render(t.Context(), input, Options{LongEdge: 160})
					if !errors.Is(err, ErrEncrypted) {
						t.Fatalf("Render error = %v; want ErrEncrypted", err)
					}
					if !errors.Is(err, crypt.ErrLocked) {
						t.Fatalf("Render error = %v; want crypt.ErrLocked", err)
					}
				})
			}
		})
	}
}

func TestRenderUnreadableEncryptionMarkerReturnsErrEncrypted(t *testing.T) {
	data := testutil.ZIP(testutil.ZIPEntry{Name: "Encryptions.xml", Data: []byte("unreadable metadata")})
	_, err := Render(t.Context(), writeTemp(t, "encrypted.ofd", data), Options{LongEdge: 128})
	if !errors.Is(err, ErrEncrypted) {
		t.Fatalf("Render error = %v; want ErrEncrypted", err)
	}
}

func TestRenderUnencryptedBrokenOFDDoesNotBecomeEncrypted(t *testing.T) {
	for _, test := range []struct {
		name    string
		entries []testutil.ZIPEntry
	}{
		{"invalid-root", []testutil.ZIPEntry{{Name: "OFD.xml", Data: []byte("not XML")}}},
		{"nested-encryption-marker", []testutil.ZIPEntry{{Name: "Other/Encryptions.xml", Data: []byte("not a root marker")}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := testutil.ZIP(test.entries...)
			_, err := Render(t.Context(), writeTemp(t, "broken.ofd", data), Options{LongEdge: 128})
			if err == nil {
				t.Fatal("unencrypted broken OFD should return an error")
			}
			if errors.Is(err, ErrEncrypted) {
				t.Fatalf("unencrypted broken OFD error = %v; want non-encryption error", err)
			}
		})
	}
}

func TestRenderOFDWithoutPages(t *testing.T) {
	root := `<ofd:OFD xmlns:ofd="http://www.ofdspec.org/2016" Version="1.0" DocType="OFD"><ofd:DocBody><ofd:DocInfo><ofd:DocID>thumbnail-test</ofd:DocID></ofd:DocInfo><ofd:DocRoot>Doc_0/Document.xml</ofd:DocRoot></ofd:DocBody></ofd:OFD>`
	document := `<ofd:Document xmlns:ofd="http://www.ofdspec.org/2016"><ofd:CommonData><ofd:MaxUnitID>1</ofd:MaxUnitID><ofd:PageArea><ofd:PhysicalBox>0 0 200 100</ofd:PhysicalBox></ofd:PageArea></ofd:CommonData><ofd:Pages></ofd:Pages></ofd:Document>`
	data := testutil.ZIP(
		testutil.ZIPEntry{Name: "OFD.xml", Data: []byte(root)},
		testutil.ZIPEntry{Name: "Doc_0/Document.xml", Data: []byte(document)},
	)
	_, err := Render(t.Context(), data, Options{LongEdge: 64})
	if !errors.Is(err, ErrNoPages) {
		t.Fatalf("Render error = %v; want ErrNoPages", err)
	}
}

func TestRenderInputValidation(t *testing.T) {
	for name, input := range map[string]any{
		"nil":         nil,
		"empty-path":  "",
		"empty-bytes": []byte{},
		"empty-reader": func() any {
			return bytes.NewReader(nil)
		}(),
		"unsupported": 42,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Render(t.Context(), input, Options{LongEdge: 16}); err == nil {
				t.Fatal("Render accepted invalid input")
			}
		})
	}
}

func TestRenderCancellation(t *testing.T) {
	data := testutil.MinimalOFD(200, 100)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Render(ctx, data, Options{LongEdge: 64}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Render error = %v; want context.Canceled", err)
	}
}

func TestOptionsValidation(t *testing.T) {
	for _, options := range []Options{
		{LongEdge: -1},
		{LongEdge: MaxLongEdge + 1},
		{MaxSourcePixels: -1},
	} {
		if _, err := Render(t.Context(), testutil.MinimalOFD(200, 100), options); err == nil {
			t.Errorf("Render(%+v) accepted invalid options", options)
		}
	}
	img, err := Render(t.Context(), testutil.MinimalOFD(200, 100), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != DefaultLongEdge {
		t.Fatalf("default long edge = %d; want %d", img.Bounds().Dx(), DefaultLongEdge)
	}
}

func encryptOFD(t *testing.T, plain []byte, options crypt.EncryptOptions) []byte {
	t.Helper()
	options.Recipients = []crypt.EncryptRecipient{{UserName: "User", Password: []byte("123456")}}
	var encrypted bytes.Buffer
	if _, err := crypt.Encrypt(t.Context(), plain, &encrypted, options); err != nil {
		t.Fatal(err)
	}
	return encrypted.Bytes()
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readPNG(t *testing.T, path string) image.Image {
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
