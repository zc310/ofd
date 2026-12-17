package pdf2ofd

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/klauspost/compress/zip"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/testutil"
)

func pdfWithDocumentInfo(info string) []byte {
	data := assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> >>",
		"<< " + info + " >>",
	})
	return bytes.Replace(data, []byte("/Root 1 0 R >>"), []byte("/Root 1 0 R /Info 4 0 R >>"), 1)
}

func pdfWithXMPDates(info string) []byte {
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/"><xmp:CreateDate>2026-01-02T00:30:00+08:00</xmp:CreateDate><xmp:ModifyDate>2026-02-03T23:30:00-05:00</xmp:ModifyDate></rdf:Description></rdf:RDF></x:xmpmeta>`
	objects := make([]string, 0, 5)
	objects = append(objects,
		"<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Resources << >> >>",
		fmt.Sprintf("<< /Type /Metadata /Subtype /XML /Length %d >>\nstream\n%s\nendstream", len(xmp), xmp),
	)
	if info == "" {
		return assemblePDF(objects)
	}
	objects = append(objects, "<< "+info+" >>")
	data := assemblePDF(objects)
	return bytes.Replace(data, []byte("/Root 1 0 R >>"), []byte("/Root 1 0 R /Info 5 0 R >>"), 1)
}

func TestPDFImportPreservesDatesAndProducesDeterministicOFD(t *testing.T) {
	for _, tc := range []struct {
		name          string
		input         []byte
		creation, mod string
	}{
		{"Info 日期", pdfWithDocumentInfo(`/CreationDate (D:20260102003000+08'00') /ModDate (D:20260203233000-05'00')`), "2026-01-02", "2026-02-03"},
		{"XMP 日期", pdfWithXMPDates(""), "2026-01-02", "2026-02-03"},
		{"XMP 日期较新", pdfWithXMPDates(`/CreationDate (D:20220101) /ModDate (D:20230101)`), "2026-01-02", "2026-02-03"},
		{"Info 日期较新", pdfWithXMPDates(`/CreationDate (D:20220101) /ModDate (D:20300101)`), "2022-01-01", "2030-01-01"},
		{"文字页面", testutil.MinimalPDF([]byte("BT /F1 12 Tf 10 20 Td (Hello) Tj ET"), 100, 100), "", ""},
		{"缺省日期", pdfWithDocumentInfo(""), "", ""},
		{"无效创建日期", pdfWithDocumentInfo(`/CreationDate (invalid) /ModDate (D:20260203)`), "", "2026-02-03"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var baseline []byte
			for range 3 {
				var output bytes.Buffer
				if err := Convert(t.Context(), tc.input, &output, ""); err != nil {
					t.Fatal(err)
				}
				if baseline == nil {
					baseline = bytes.Clone(output.Bytes())
				} else if !bytes.Equal(baseline, output.Bytes()) {
					t.Fatal("相同 PDF 转换为 OFD 的字节不一致")
				}
				ofd, err := parser.NewOFD(output.Bytes())
				if err != nil {
					t.Fatal(err)
				}
				info := ofd.DocBodies[0].DocInfo
				var creation, modification string
				if info.CreationDate != nil && !info.CreationDate.IsZero() {
					creation = info.CreationDate.Format("2006-01-02")
				}
				if info.ModDate != nil && !info.ModDate.IsZero() {
					modification = info.ModDate.Format("2006-01-02")
				}
				if err := ofd.Close(); err != nil {
					t.Fatal(err)
				}
				if creation != tc.creation || modification != tc.mod {
					t.Fatalf("日期=(%q, %q)，期望 (%q, %q)", creation, modification, tc.creation, tc.mod)
				}
				archive, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
				if err != nil {
					t.Fatal(err)
				}
				for _, entry := range archive.File {
					if !entry.Modified.Equal(time.Unix(0, 0).UTC()) {
						t.Fatalf("条目 %q 的 ZIP 时间不固定: %v", entry.Name, entry.Modified)
					}
				}
			}
		})
	}
}
