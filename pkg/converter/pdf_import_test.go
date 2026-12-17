package converter_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/converter"
	pdfimport "github.com/zc310/ofd/pkg/converter/import/pdf"
)

func TestPDFImportOptionsReachBothPublicEntrypoints(t *testing.T) {
	input := testutil.MinimalPDF([]byte("0 0 1 1 re f"), 200, 200)
	options := converter.PDFImportOptions{Limits: converter.PDFImportLimits{MaxInputBytes: 1}}
	for _, convert := range []func(*bytes.Buffer) error{
		func(out *bytes.Buffer) error {
			return converter.Convert(t.Context(), "pdf", "ofd", input, out, converter.WithPDFImportOptions(options))
		},
		func(out *bytes.Buffer) error {
			return pdfimport.Convert(t.Context(), input, out, pdfimport.Options{PDFImportOptions: options})
		},
	} {
		var output bytes.Buffer
		err := convert(&output)
		var limit *converter.PDFImportLimitError
		if !errors.Is(err, converter.ErrPDFImportLimitExceeded) || !errors.As(err, &limit) || limit.Resource != "input_bytes" || output.Len() != 0 {
			t.Fatalf("error=%v output=%d", err, output.Len())
		}
	}
}

func TestPDFImportIgnoresInputFileSystemTimes(t *testing.T) {
	input := testutil.MinimalPDF([]byte("BT /F1 12 Tf 10 20 Td (Hello) Tj ET"), 100, 100)
	path := filepath.Join(t.TempDir(), "source.pdf")
	if err := os.WriteFile(path, input, 0600); err != nil {
		t.Fatal(err)
	}
	var baseline bytes.Buffer
	if err := converter.Convert(t.Context(), "pdf", "ofd", input, &baseline); err != nil {
		t.Fatal(err)
	}
	for _, modified := range []time.Time{time.Date(2018, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)} {
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := pdfimport.Convert(t.Context(), path, &output, pdfimport.Options{}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(baseline.Bytes(), output.Bytes()) {
			t.Fatal("文件路径或修改时间改变了 OFD 输出")
		}
	}
}

func TestPDFStrictImportSupportsGlyphClipping(t *testing.T) {
	input := testutil.MinimalPDF([]byte("BT /F1 12 Tf 7 Tr (A) Tj ET"), 200, 200)
	var diagnostics []converter.PDFImportDiagnostic
	var output bytes.Buffer
	err := converter.Convert(t.Context(), "pdf", "ofd", input, &output, converter.WithPDFImportOptions(converter.PDFImportOptions{
		Strict: true, OnDiagnostic: func(d converter.PDFImportDiagnostic) { diagnostics = append(diagnostics, d) },
	}))
	if err != nil || output.Len() == 0 || len(diagnostics) != 0 {
		t.Fatalf("error=%v diagnostics=%+v output=%d", err, diagnostics, output.Len())
	}
}

func TestPDFStrictImportReportsMissingResourceAndStopsOutput(t *testing.T) {
	input := testutil.MinimalPDF([]byte("/Missing Do"), 200, 200)
	var diagnostics []converter.PDFImportDiagnostic
	var output bytes.Buffer
	err := converter.Convert(t.Context(), "pdf", "ofd", input, &output, converter.WithPDFImportOptions(converter.PDFImportOptions{Strict: true, OnDiagnostic: func(d converter.PDFImportDiagnostic) { diagnostics = append(diagnostics, d) }}))
	if !errors.Is(err, converter.ErrPDFImportUnsupported) || output.Len() != 0 || len(diagnostics) != 1 || diagnostics[0].Code != "resource.missing" || diagnostics[0].Page != 1 {
		t.Fatalf("error=%v diagnostics=%+v output=%d", err, diagnostics, output.Len())
	}
}
