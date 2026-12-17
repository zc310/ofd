package converter

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zip"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

// datedPDFSource 为每个文档体创建一页，日期直接使用 OFD.xml 声明。
func datedPDFSource(t *testing.T, infos ...string) []byte {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	var bodies strings.Builder
	for index, info := range infos {
		fmt.Fprintf(&bodies, `<DocBody><DocInfo><DocID>doc%d</DocID>%s</DocInfo><DocRoot>Doc_%d/Document.xml</DocRoot></DocBody>`, index, info, index)
		document := `<Document><CommonData><MaxUnitID>3</MaxUnitID><PageArea><PhysicalBox>0 0 20 20</PhysicalBox></PageArea></CommonData><Pages><Page ID="1" BaseLoc="Page.xml"/></Pages></Document>`
		page := `<Page><Content><Layer ID="2"><PathObject ID="3" Boundary="0 0 10 10"><AbbreviatedData>M 0 0 L 10 10</AbbreviatedData></PathObject></Layer></Content></Page>`
		for _, entry := range []struct{ name, content string }{
			{fmt.Sprintf("Doc_%d/Document.xml", index), document},
			{fmt.Sprintf("Doc_%d/Page.xml", index), page},
		} {
			writer, err := archive.Create(entry.name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writer.Write([]byte(entry.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	writer, err := archive.Create("OFD.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(`<OFD Version="1.0" DocType="OFD">` + bodies.String() + `</OFD>`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func pdfInfoDates(t *testing.T, data []byte) (string, string) {
	t.Helper()
	ctx, err := api.ReadContext(t.Context(), bytes.NewReader(data), model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	if ctx.Info == nil {
		return "", ""
	}
	info, err := ctx.DereferenceDict(*ctx.Info)
	if err != nil {
		t.Fatal(err)
	}
	var creation, modification string
	if value := info.StringEntry("CreationDate"); value != nil {
		if *value == "" {
			t.Fatal("创建日期应省略，不能写为空字符串")
		}
		creation = *value
	}
	if value := info.StringEntry("ModDate"); value != nil {
		if *value == "" {
			t.Fatal("修改日期应省略，不能写为空字符串")
		}
		modification = *value
	}
	if err := api.ValidateContext(t.Context(), ctx); err != nil {
		t.Fatalf("PDF 校验失败: %v", err)
	}
	return creation, modification
}

func TestPDFDatesFollowSelectedDocumentAndRemainDeterministic(t *testing.T) {
	first := `<CreationDate>2026-01-02</CreationDate><ModDate>2026-02-03+08:00</ModDate>`
	second := `<CreationDate>2025-12-31Z</CreationDate><ModDate>2026-01-01-05:30</ModDate>`
	for _, tc := range []struct {
		name          string
		infos         []string
		page          int
		creation, mod string
	}{
		{"日期和时区", []string{first}, 0, "D:20260102", "D:20260203000000+08'00"},
		{"缺省日期", []string{""}, 0, "", ""},
		{"多个文档体", []string{first, second}, 0, "", ""},
		{"选中第二个文档体", []string{first, second}, 2, "D:20251231000000Z", "D:20260101000000-05'30"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := datedPDFSource(t, tc.infos...)
			var baseline []byte
			for _, parallel := range []bool{false, true} {
				for range 3 {
					var output bytes.Buffer
					if err := PDF(t.Context(), data, &output, Page(tc.page), ParallelRendering(parallel)); err != nil {
						t.Fatal(err)
					}
					creation, modification := pdfInfoDates(t, output.Bytes())
					if creation != tc.creation || modification != tc.mod {
						t.Fatalf("日期=(%q, %q)，期望 (%q, %q)", creation, modification, tc.creation, tc.mod)
					}
					if baseline == nil {
						baseline = bytes.Clone(output.Bytes())
					} else if !bytes.Equal(baseline, output.Bytes()) {
						t.Fatalf("相同源文档的 PDF 输出不一致，parallel=%v", parallel)
					}
				}
			}
		})
	}
}

func TestPDFOutputIgnoresInputFileSystemTimes(t *testing.T) {
	data := datedPDFSource(t, "")
	path := filepath.Join(t.TempDir(), "source.ofd")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var baseline bytes.Buffer
	if err := PDF(t.Context(), data, &baseline); err != nil {
		t.Fatal(err)
	}
	for _, modified := range []time.Time{time.Date(2018, 1, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)} {
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if err := PDF(t.Context(), path, &output); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(baseline.Bytes(), output.Bytes()) {
			t.Fatal("文件路径或修改时间改变了 PDF 输出")
		}
	}
}
