package converter_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"

	"github.com/zc310/ofd/pkg/converter"
	_ "github.com/zc310/ofd/pkg/converter/import/csv"
	_ "github.com/zc310/ofd/pkg/converter/import/eml"
	"github.com/zc310/ofd/pkg/converter/import/external"
	_ "github.com/zc310/ofd/pkg/converter/import/html"
	_ "github.com/zc310/ofd/pkg/converter/import/markdown"
	pdfimport "github.com/zc310/ofd/pkg/converter/import/pdf"
	_ "github.com/zc310/ofd/pkg/converter/import/svg"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/highlight/chroma"
	"github.com/zc310/ofd/pkg/crypt"
	"github.com/zc310/ofd/pkg/permission"
)

func ExampleWithPermissionPolicy() {
	data, err := creator.Marshal(creator.Document{ID: "policy-example", Pages: []creator.Page{{}}})
	if err != nil {
		panic(err)
	}
	var output bytes.Buffer
	err = converter.Text(context.Background(), data, &output,
		converter.WithPermissionPolicy(permission.Policy{}))
	fmt.Println(err == nil)
	// Output: true
}

func ExampleWithTempInputLimit() {
	// 超限会在调用 Chrome 前失败；也适用于 Office 和 XPS 的非路径输入。
	err := converter.Convert(context.Background(), "mhtml", "pdf",
		[]byte("input exceeds limit"), io.Discard, converter.WithTempInputLimit(4))
	fmt.Println(err != nil)
	// Output: true
}

//nolint:testableexamples // 示例需要调用方提供配置和安装实际外部工具，仅编译检查。
func ExampleWithExternalPDFRoutes() {
	config, err := external.LoadConfig("converters.yaml")
	if err != nil {
		panic(err)
	}
	// 假设配置将 .epub 映射到 Calibre。在内存中接收生成的 OFD。
	var output bytes.Buffer
	err = converter.Convert(context.Background(), "", "ofd", "book.epub", &output,
		converter.WithExternalPDFRoutes(config.Route))
	if err != nil {
		panic(err)
	}
	fmt.Println(bytes.HasPrefix(output.Bytes(), []byte("PK")))
}

type exampleBufferWriteCloser struct {
	*bytes.Buffer
}

func ExampleConvert_csv() {
	var output bytes.Buffer
	err := converter.Convert(context.Background(), "csv", "ofd",
		[]byte("Code,Description,Amount\n0001,Paper,12.30\n"), &output,
		converter.WithCSVImportOptions(converter.CSVImportOptions{Title: "Inventory"}),
		converter.WithLandscape(true))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))
	// Output: true
}

func ExampleImporterByName_eml() {
	// EML 与 SVG 按需空白导入；实际转换时需要本机 Chrome/Chromium。
	for _, name := range []string{"eml", "svg"} {
		importer, ok := converter.ImporterByName(name)
		if ok {
			fmt.Println(importer.Name(), importer.MIME())
		}
	}
	// Output:
	// eml message/rfc822
	// svg image/svg+xml
}

func ExampleConvert_decryptedView() {
	ctx := context.Background()
	var encrypted, output bytes.Buffer
	_, err := crypt.Encrypt(ctx, "../../testdata/ofd-creator/helloworld.ofd", &encrypted, crypt.EncryptOptions{Recipients: []crypt.EncryptRecipient{{UserName: "reader", Password: []byte("示例口令")}}})
	if err != nil {
		panic(err)
	}
	view, err := crypt.Open(ctx, encrypted.Bytes(), crypt.OpenOptions{DecryptOptions: crypt.DecryptOptions{Password: []byte("示例口令")}})
	if err != nil {
		panic(err)
	}
	defer view.Close()
	// The converter borrows the view directly; no plaintext ZIP is created.
	err = converter.Convert(ctx, "", "text", view, &output)
	fmt.Println(err == nil && output.Len() > 0)
	fmt.Println(view.EncryptionInfo().State)
	// Output:
	// true
	// unlocked
}

func (exampleBufferWriteCloser) Close() error { return nil }

func ExamplePDF() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	output, err := os.CreateTemp("", "ofd-example-*.pdf")
	if err == nil {
		defer os.Remove(output.Name())
		err = converter.PDF(ctx, "../../testdata/ofdrw/intro.ofd", output)
		if closeErr := output.Close(); err == nil {
			err = closeErr
		}
	}
	fmt.Println(err == nil)
	// Output: true
}

func ExampleEncode_ps() {
	var output bytes.Buffer
	err := converter.Encode(context.Background(), "ps",
		"../../testdata/ofd-creator/helloworld.ofd", &output,
		converter.Page(1), converter.DPI(300))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("%!PS-Adobe-3.0")))
	// Output: true
}

func ExampleEncode_tex() {
	data, err := creator.Marshal(creator.Document{ID: "tex-example", Pages: []creator.Page{{}}})
	if err != nil {
		panic(err)
	}
	var output bytes.Buffer
	err = converter.Encode(context.Background(), "tex", data, &output, converter.DPI(300))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("\\documentclass{article}")))
	// Output: true
}

func ExampleMarkdown() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.Markdown(ctx, "../../testdata/ofd-creator/helloworld.ofd", &output, converter.Page(1))
	// 标题使用 OFD 文档的 DocInfo.Title，没有标题时回退为 “OFD 文档”。
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("# Hello World")))
	// Output: true
}

func ExamplePNG() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	dir, err := os.MkdirTemp("", "ofd-example-")
	if err == nil {
		defer os.RemoveAll(dir)
		err = converter.Image(ctx, "../../testdata/ofdrw/ano.ofd",
			converter.Writer(func(page int) (io.WriteCloser, error) {
				return os.Create(filepath.Join(dir, fmt.Sprintf("ano_%d.png", page)))
			}),
			converter.BgColor(color.White),
			converter.PNG(),
			converter.ParallelRendering(true),
		)
	}
	fmt.Println(err == nil)
	// Output: true
}

func ExampleJPG() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	dir, err := os.MkdirTemp("", "ofd-example-")
	if err == nil {
		defer os.RemoveAll(dir)
		err = converter.Image(ctx, "../../testdata/ofdrw/intro.ofd",
			converter.Writer(func(page int) (io.WriteCloser, error) {
				return os.Create(filepath.Join(dir, fmt.Sprintf("intro_%d.jpg", page)))
			}),
			converter.BgColor(color.White),
			converter.JPG(),
			converter.Page(40),
			converter.DPI(300),
		)
	}
	fmt.Println(err == nil)
	// Output: true
}

func ExampleWEBP() {
	var output bytes.Buffer
	err := converter.Image(context.Background(), "../../testdata/ofd-creator/helloworld.ofd",
		converter.WEBP(), converter.Page(1), converter.DPI(48),
		converter.Writer(func(int) (io.WriteCloser, error) {
			return exampleBufferWriteCloser{Buffer: &output}, nil
		}))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("RIFF")) &&
		bytes.Contains(output.Bytes()[:min(output.Len(), 16)], []byte("WEBP")))
	// Output: true
}

func ExampleSVG() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.Image(ctx, "../../testdata/ofd-creator/helloworld.ofd",
		converter.Writer(func(int) (io.WriteCloser, error) {
			return exampleBufferWriteCloser{Buffer: &output}, nil
		}),
		converter.SVG(),
		converter.Page(1),
	)
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("<svg")))
	// Output: true
}

func ExamplePNGCompressionLevel() {
	var output bytes.Buffer
	err := converter.Convert(context.Background(), "ofd", "png",
		"../../testdata/ofd-creator/helloworld.ofd", &output,
		converter.Page(1), converter.DPI(96), converter.PNGCompressionLevel(1))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("\x89PNG\r\n\x1a\n")))
	// Output: true
}

func ExampleHTML() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.HTML(ctx, "../../testdata/ofd-creator/helloworld.ofd", &output, converter.Page(1), converter.DPI(72))
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("data:image/png;base64,")))
	// Output: true
}

func ExampleDOCX() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.DOCX(ctx, "../../testdata/ofd-creator/helloworld.ofd", &output, converter.Page(1))
	fmt.Println(err == nil && docxHasPart(output.Bytes(), "word/document.xml"))
	// Output: true
}

// docxHasPart 报告产物里是否存在指定部件。DOCX 是 ZIP 容器，光判断签名不足以
// 确认包结构正确。
func docxHasPart(data []byte, name string) bool {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, file := range reader.File {
		if file.Name == name {
			return true
		}
	}
	return false
}

func ExampleHTMLSVG() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.HTML(ctx, "../../testdata/ofd-creator/helloworld.ofd", &output, converter.HTMLSVG(), converter.Page(1))
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("<svg")))
	// Output: true
}

func ExampleHTMLJPG() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.HTML(ctx, "../../testdata/ofd-creator/helloworld.ofd", &output, converter.HTMLJPG(), converter.Page(1))
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("data:image/jpeg;base64,")))
	// Output: true
}

func ExampleHTMLWEBP() {
	var output bytes.Buffer
	err := converter.HTML(context.Background(), "../../testdata/ofd-creator/helloworld.ofd",
		&output, converter.HTMLWEBP(), converter.Page(1), converter.DPI(48))
	fmt.Println(err == nil && bytes.Contains(output.Bytes(), []byte("data:image/webp;base64,")))
	// Output: true
}

func ExampleConvert() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	// from 为空时按文件扩展名自动识别 OFD 输入。
	err := converter.Convert(ctx, "", "pdf", "../../testdata/ofd-creator/helloworld.ofd", &output)
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("%PDF-")))
	// Output: true
}

func ExampleConvert_reader() {
	data, err := creator.Marshal(creator.Document{ID: "reader-example", Pages: []creator.Page{{}}})
	if err != nil {
		panic(err)
	}
	// from 为空时也会识别 Reader；探测过程保留全部输入字节。
	var output bytes.Buffer
	err = converter.Convert(context.Background(), "", "pdf", bytes.NewReader(data), &output)
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("%PDF-")))
	// Output: true
}

func ExamplePDFLossyImages() {
	var output bytes.Buffer
	err := converter.PDF(context.Background(), "../../testdata/ofd-creator/helloworld.ofd", &output,
		converter.PDFLossyImages(true))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("%PDF-")))
	// Output: true
}

func ExamplePDFEmbedExternalFonts() {
	var output bytes.Buffer
	err := converter.PDF(context.Background(), "../../testdata/ofd-creator/helloworld.ofd", &output,
		converter.PDFEmbedExternalFonts(true))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("%PDF-")))
	// Output: true
}

func ExampleConvert_pdfToOFD() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.Convert(ctx, "pdf", "ofd", "../../testdata/libofd/sample0.pdf", &output)
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))
	// Output: true
}

func ExampleWithPDFImportOptions() {
	var output bytes.Buffer
	var diagnostics []converter.PDFImportDiagnostic
	err := converter.Convert(context.Background(), "pdf", "ofd", "../../testdata/libofd/sample0.pdf", &output,
		converter.WithPDFImportOptions(converter.PDFImportOptions{
			SaveRepairedFonts: true,
			Limits:            converter.PDFImportLimits{MaxInputBytes: 32 << 20, MaxImagePixels: 20_000_000},
			ImageMode:         converter.PDFImageModeCompact,
			JPEGQuality:       converter.PDFDefaultJPEGQuality,
			OnDiagnostic:      func(d converter.PDFImportDiagnostic) { diagnostics = append(diagnostics, d) },
		}))
	// Strict: true 可要求遇到已报告的内容缺失或近似转换时直接失败。
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))
	// Output: true
}

func ExampleConvert_pdfImportEntrypoints() {
	ctx := context.Background()
	options := pdfimport.Options{PDFImportOptions: converter.PDFImportOptions{Limits: pdfimport.Limits{MaxInputBytes: 32 << 20}}}
	var output bytes.Buffer
	err := pdfimport.Convert(ctx, "../../testdata/libofd/sample0.pdf", &output, options)
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))

	dir, err := os.MkdirTemp("", "pdf-import-example-*")
	if err == nil {
		defer os.RemoveAll(dir)
		err = pdfimport.ConvertFile(ctx, "../../testdata/libofd/sample0.pdf", filepath.Join(dir, "output.ofd"), options)
	}
	fmt.Println(err == nil)
	// Output:
	// true
	// true
}

func ExampleConvert_markdownToOFD() {
	// 转换入口的第一个参数是取消信号；命令行工具通常用 context.Background()，
	// 长任务应传入带超时的 context。
	ctx := context.Background()

	var output bytes.Buffer
	err := converter.Convert(ctx, "md", "ofd", "../../testdata/markdown/sample.md", &output)
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))
	// Output: true
}

func ExampleWithCodeHighlighter() {
	var output bytes.Buffer
	err := converter.Convert(context.Background(), "md", "ofd",
		[]byte("```go\nreturn 42\n```\n"), &output,
		converter.WithCodeHighlighter(chroma.New()))
	fmt.Println(err == nil && bytes.HasPrefix(output.Bytes(), []byte("PK")))
	// Output: true
}
