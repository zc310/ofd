package report

import (
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/flow"
)

func BenchmarkPrepareText(b *testing.B) {
	builder := calloutTestBuilder(b.Context(), b)
	f := builder.fonts[builder.Document.Options.Theme.Body.Font]
	for _, tc := range []struct{ name, text string }{
		{"Short", "page-1024.xml"},
		{"Paragraph", strings.Repeat("Document validation: 128 pages, 3 warnings. ", 100)},
		{"LongToken", strings.Repeat("0123456789abcdef", 256)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.text)))
			for b.Loop() {
				if _, err := f.PrepareText(b.Context(), tc.text, 10.5, Width); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchmarkRows() [][]flow.TableCell {
	rows := make([][]flow.TableCell, 10000)
	for i := range rows {
		rows[i] = []flow.TableCell{{Text: strconv.Itoa(i)}, {Text: "Doc_0/Pages/Page_" + strconv.Itoa(i) + "/Content.xml"}}
	}
	return rows
}

// 仅测内容准备，不包含分页、字体加载和文件写出。
func BenchmarkTable10000Rows(b *testing.B) {
	builder := calloutTestBuilder(b.Context(), b)
	rows := benchmarkRows()
	b.ReportAllocs()
	for b.Loop() {
		builder.Document.Blocks = nil
		builder.Table([]string{"ID", "Path"}, rows, []float64{24, 150})
		if builder.err != nil {
			b.Fatal(builder.err)
		}
	}
}

// 分别测量同一份万行表格的分页和输出。PDF 包含内存中生成 OFD 的开销。
func BenchmarkReport10000Rows(b *testing.B) {
	builder := calloutTestBuilder(b.Context(), b)
	builder.Table([]string{"ID", "Path"}, benchmarkRows(), []float64{24, 150})
	b.Run("Build", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			doc, err := builder.Build()
			if err != nil {
				b.Fatal(err)
			}
			b.ReportMetric(float64(len(doc.Pages)), "pages/op")
		}
	})
	b.Run("Write", func(b *testing.B) {
		doc, err := builder.Build()
		if err != nil {
			b.Fatal(err)
		}
		for _, format := range []string{"OFD", "PDF"} {
			b.Run(format, func(b *testing.B) {
				write := WriteOFD
				if format == "PDF" {
					write = WritePDF
				}
				b.ReportAllocs()
				for b.Loop() {
					if err := write(b.Context(), io.Discard, doc); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	})
}

func BenchmarkTreeDeep(b *testing.B) {
	builder := calloutTestBuilder(b.Context(), b)
	root := TreeNode{Text: "Content.xml"}
	for range 1000 {
		root = TreeNode{Text: "directory", Detail: "(1 item)", Children: []TreeNode{root}}
	}
	b.ReportAllocs()
	for b.Loop() {
		builder.Document.Blocks = nil
		builder.Tree(root)
		if builder.err != nil {
			b.Fatal(builder.err)
		}
	}
}
