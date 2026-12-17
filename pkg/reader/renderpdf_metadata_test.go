package reader

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/klauspost/compress/zip"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func readerDatedDocuments(t *testing.T) []byte {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	entries := make([]struct{ name, content string }, 0, 5)
	entries = append(entries, struct{ name, content string }{
		"OFD.xml", `<OFD Version="1.0"><DocBody><DocInfo><DocID>a</DocID><CreationDate>2025-01-02</CreationDate></DocInfo><DocRoot>A/Document.xml</DocRoot></DocBody><DocBody><DocInfo><DocID>b</DocID><CreationDate>2026-02-03</CreationDate><ModDate>2026-03-04</ModDate></DocInfo><DocRoot>B/Document.xml</DocRoot></DocBody></OFD>`,
	})
	for _, dir := range []string{"A", "B"} {
		entries = append(entries,
			struct{ name, content string }{dir + "/Document.xml", `<Document><CommonData><PageArea><PhysicalBox>0 0 20 20</PhysicalBox></PageArea></CommonData><Pages><Page ID="1" BaseLoc="Page.xml"/></Pages></Document>`},
			struct{ name, content string }{dir + "/Page.xml", `<Page><Content><Layer/></Content></Page>`})
	}
	for _, entry := range entries {
		writer, err := archive.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestRenderPDFPreservesOnlySelectedDocumentDates(t *testing.T) {
	reader, err := Open(readerDatedDocuments(t))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for _, tc := range []struct {
		pages         []int
		creation, mod string
	}{
		{[]int{0}, "D:20250102", ""},
		{[]int{1}, "D:20260203", "D:20260304"},
		{[]int{0, 1}, "", ""},
	} {
		t.Run(fmt.Sprint(tc.pages), func(t *testing.T) {
			first, err := renderPDFBytes(t.Context(), reader, tc.pages, RenderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			second, err := renderPDFBytes(t.Context(), reader, tc.pages, RenderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(first, second) {
				t.Fatal("相同页面的 PDF 输出不一致")
			}
			ctx, err := api.ReadContext(t.Context(), bytes.NewReader(first), model.NewStatelessConfiguration())
			if err != nil {
				t.Fatal(err)
			}
			if ctx.Info == nil {
				t.Fatal("PDF 缺少信息字典")
			}
			info, err := ctx.DereferenceDict(*ctx.Info)
			if err != nil {
				t.Fatal(err)
			}
			for _, date := range []struct{ key, want string }{{"CreationDate", tc.creation}, {"ModDate", tc.mod}} {
				value := info.StringEntry(date.key)
				if date.want == "" && value != nil || date.want != "" && (value == nil || *value != date.want) {
					t.Fatalf("%s = %v，期望 %q", date.key, value, date.want)
				}
			}
		})
	}
}
