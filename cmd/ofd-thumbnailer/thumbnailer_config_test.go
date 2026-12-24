package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestThumbnailerConfigRegistersSupportedMimeTypes(t *testing.T) {
	data, err := os.ReadFile("zc310-ofd.thumbnailer")
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "[Thumbnailer Entry]") {
		t.Fatal("thumbnailer config missing [Thumbnailer Entry]")
	}
	mimeTypeLine := ""
	for line := range strings.Lines(content) {
		if value, ok := strings.CutPrefix(line, "MimeType="); ok {
			mimeTypeLine = value
			break
		}
	}
	if mimeTypeLine == "" {
		t.Fatal("thumbnailer config missing MimeType")
	}
	mimeTypes := strings.Split(strings.TrimSuffix(mimeTypeLine, ";"), ";")
	for _, want := range []string{
		"application/ofd",
		"application/zip",
		"image/png",
		"image/jpeg",
		"image/gif",
		"image/bmp",
		"image/webp",
		"image/tiff",
		"image/x-jbig2",
		"image/jbig2",
		"image/jxl",
	} {
		if !slices.Contains(mimeTypes, want) {
			t.Errorf("MimeType missing %q in %v", want, mimeTypes)
		}
	}
}
