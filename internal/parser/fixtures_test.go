package parser

import (
	"bytes"
	"testing"

	"github.com/klauspost/compress/zip"
)

func parserTestArchive(tb testing.TB, files map[string]string) []byte {
	tb.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for name, content := range files {
		entry, err := archive.Create(name)
		if err != nil {
			tb.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			tb.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		tb.Fatal(err)
	}
	return data.Bytes()
}
