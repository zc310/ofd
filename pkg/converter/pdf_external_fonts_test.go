package converter

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/reader"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// pdfFontEmbedding 读取复合字体和简单字体的描述符。
func pdfFontEmbedding(t *testing.T, data []byte) map[string]bool {
	t.Helper()
	ctx := readPDFContext(t, data)
	fonts := make(map[string]bool)
	for _, entry := range ctx.Table {
		if entry == nil || entry.Object == nil {
			continue
		}
		dict, err := ctx.DereferenceDict(entry.Object)
		if err != nil || dict == nil {
			continue
		}
		subtype := dict.NameEntry("Subtype")
		if subtype == nil || (*subtype != "Type0" && *subtype != "TrueType") {
			continue
		}
		name := dict.NameEntry("BaseFont")
		if name == nil {
			t.Fatal("PDF 字体缺少名称")
		}
		fontDict := dict
		if *subtype == "Type0" {
			descendants, err := ctx.DereferenceArray(dict["DescendantFonts"])
			if err != nil || len(descendants) != 1 {
				t.Fatalf("无效的 PDF 字体字典: %v", err)
			}
			fontDict, err = ctx.DereferenceDict(descendants[0])
			if err != nil || fontDict == nil {
				t.Fatalf("读取 CID 字体失败: %v", err)
			}
		}
		descriptor, err := ctx.DereferenceDict(fontDict["FontDescriptor"])
		if err != nil || descriptor == nil {
			t.Fatalf("读取字体描述符失败: %v", err)
		}
		_, one := descriptor["FontFile"]
		_, two := descriptor["FontFile2"]
		_, three := descriptor["FontFile3"]
		fonts[*name] = one || two || three
	}
	return fonts
}

func registerMixedFontFallback(t *testing.T) string {
	t.Helper()
	const fallback = "PDFExternalFontsFixture"
	if err := render.RegisterFallbackFont(goregular.TTF, fallback, render.FontRegular); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = render.UnregisterFallbackFont(fallback) })
	return fallback
}

func mixedFontInput(t *testing.T) []byte {
	t.Helper()
	data, err := creator.Marshal(creator.Document{
		ID: "mixed-fonts", PageSize: creator.PageSize{Width: 100, Height: 50},
		Fonts: []creator.Font{
			{Name: "嵌入", Format: "ttf", Data: gobold.TTF},
			{Name: "逻辑", FontName: "PDFMissingExternalFixture"},
		},
		Pages: []creator.Page{
			{Items: []creator.Item{
				creator.Text{X: 5, Y: 7, Width: 80, Height: 10, Font: "嵌入", Size: 5, Value: "Embedded"},
				creator.Text{X: 5, Y: 22, Width: 80, Height: 10, Font: "逻辑", Size: 5, Value: "Fallback"},
			}},
			{Items: []creator.Item{
				creator.Text{X: 5, Y: 7, Width: 80, Height: 10, Font: "逻辑", Size: 5, Value: "Fallback"},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mixedFontRenderDocument(t *testing.T) *render.Document {
	t.Helper()
	fallback := registerMixedFontFallback(t)
	data := mixedFontInput(t)
	ofd, err := parser.NewOFD(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ofd.Close() })
	doc := render.NewDocument(color.White, ofd.Documents[0], geom.DPI(144))
	t.Cleanup(doc.Close)
	if err := doc.UseFallbackFont(fallback); err != nil {
		t.Fatal(err)
	}
	return doc
}

// 损坏的内嵌文件必须按实际加载的外部字体处理。
func TestPDFDoesNotEmbedFallbackForBrokenDocumentFont(t *testing.T) {
	fallback := registerMixedFontFallback(t)
	input := mixedFontInput(t)
	archive, err := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	replaced := 0
	for _, file := range archive.File {
		output, err := writer.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(strings.ToLower(file.Name), ".ttf") {
			_, err = output.Write([]byte("损坏字体"))
			replaced++
		} else {
			var source io.ReadCloser
			source, err = file.Open()
			if err == nil {
				_, err = io.Copy(output, source)
				_ = source.Close()
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil || replaced != 1 {
		t.Fatalf("构造损坏字体失败: %v, 替换数=%d", err, replaced)
	}
	doc, err := reader.Open(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = doc.Close() })
	if err := doc.UseFallbackFont(fallback); err != nil {
		t.Fatal(err)
	}
	for _, embed := range []bool{false, true} {
		t.Run(strconv.FormatBool(embed), func(t *testing.T) {
			var output bytes.Buffer
			if err := doc.RenderPDF(t.Context(), &output, []int{0}, reader.RenderOptions{PDFEmbedExternalFonts: embed}); err != nil {
				t.Fatal(err)
			}
			fonts := pdfFontEmbedding(t, output.Bytes())
			if embed && len(fonts) != 1 || !embed && len(fonts) != 2 {
				t.Fatalf("回退字体引用数量错误: %v", fonts)
			}
			for _, isEmbedded := range fonts {
				if isEmbedded != embed {
					t.Fatalf("回退字体嵌入状态错误: %v", fonts)
				}
			}
		})
	}
}

func TestPDFEmbedsDocumentFontsButNotExternalFallbackByDefault(t *testing.T) {
	doc := mixedFontRenderDocument(t)
	for _, parallel := range []bool{false, true} {
		for _, embed := range []bool{false, true} {
			t.Run(fmt.Sprintf("parallel=%t/embed=%t", parallel, embed), func(t *testing.T) {
				var output bytes.Buffer
				opts := []Option{ParallelRendering(parallel)}
				if embed {
					opts = append(opts, PDFEmbedExternalFonts(true))
				}
				if err := PDF(t.Context(), []*render.Document{doc}, &output, opts...); err != nil {
					t.Fatal(err)
				}
				fonts := pdfFontEmbedding(t, output.Bytes())
				foundDocument, foundExternal := false, false
				for name, isEmbedded := range fonts {
					if strings.Contains(name, "嵌入-") {
						foundDocument = isEmbedded
					}
					if embed && strings.HasSuffix(name, "GoRegular") || !embed && name == "PDFMissingExternalFixture" {
						foundExternal = isEmbedded == embed
					}
				}
				if len(fonts) != 2 || !foundDocument || !foundExternal {
					t.Fatalf("文档字体与外部字体嵌入状态错误: %v", fonts)
				}
			})
		}
	}
}

// 两个 OFD 字体共享同一个本机回退字体时，PDF 仍分别引用各自的原始名称。
func TestPDFKeepsDeclaredFontNamesWhenConversionHostLacksFonts(t *testing.T) {
	const fallback = "SharedMissingFontFallback"
	if err := render.RegisterFallbackFont(goregular.TTF, fallback, render.FontRegular); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = render.UnregisterFallbackFont(fallback) })
	const latinName = "AbsentSharedFont"
	const chineseName = "缺失字体"
	const value = "Repeated"
	input, err := creator.Marshal(creator.Document{
		ID: "missing-fonts", PageSize: creator.PageSize{Width: 100, Height: 50},
		Fonts: []creator.Font{
			{Name: "first", FontName: latinName},
			{Name: "second", FontName: chineseName},
		},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Text{X: 5, Y: 7, Width: 80, Height: 10, Font: "first", Size: 5, Value: value},
			creator.Text{X: 5, Y: 22, Width: 80, Height: 10, Font: "second", Size: 5, Value: value},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := reader.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if err := doc.UseFallbackFont(fallback); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := doc.RenderPDF(t.Context(), &output, []int{0}, reader.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	fonts := pdfFontEmbedding(t, output.Bytes())
	for _, name := range []string{latinName, chineseName} {
		if embedded, ok := fonts[name]; !ok || embedded {
			t.Fatalf("原始字体 %q 的引用错误：%v", name, fonts)
		}
	}
	if len(fonts) != 2 {
		t.Fatalf("不同原始字体错误地合并或写入了回退字体名称：%v", fonts)
	}
	if tool, err := exec.LookPath("pdftotext"); err == nil {
		cmd := exec.CommandContext(t.Context(), tool, "-", "-")
		cmd.Stdin = bytes.NewReader(output.Bytes())
		text, err := cmd.Output()
		if err != nil || strings.Count(string(text), value) != 2 {
			t.Fatalf("共享回退字体的文字提取错误: %v, %q", err, text)
		}
	}
}

// 转换时注册不同字体作为回退；阅读端只安装声明的字体并验证其被选中。
func TestPDFMissingSourceFontCanBeFoundOnReadingHost(t *testing.T) {
	pdffonts, err := exec.LookPath("pdffonts")
	if err != nil {
		t.Skip("缺少 pdffonts")
	}
	if _, err := exec.LookPath("fc-match"); err != nil {
		t.Skip("缺少 fontconfig")
	}
	const fallback = "DifferentProducerFallback"
	if err := render.RegisterFallbackFont(gobold.TTF, fallback, render.FontRegular); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = render.UnregisterFallbackFont(fallback) })
	input, err := creator.Marshal(creator.Document{
		ID: "recipient-font", PageSize: creator.PageSize{Width: 100, Height: 50},
		Fonts: []creator.Font{{Name: "logical", FontName: "GoRegular", FamilyName: "Go"}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Text{X: 5, Y: 7, Width: 80, Height: 10, Font: "logical", Size: 5, Value: "Recipient 123"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := reader.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if err := doc.UseFallbackFont(fallback); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := doc.RenderPDF(t.Context(), &output, []int{0}, reader.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	fonts := pdfFontEmbedding(t, output.Bytes())
	if embedded, ok := fonts["GoRegular"]; !ok || embedded || len(fonts) != 1 {
		t.Fatalf("PDF 未引用目标机字体: %v", fonts)
	}
	root := t.TempDir()
	fontDir := filepath.Join(root, "fonts")
	if err := os.Mkdir(fontDir, 0700); err != nil {
		t.Fatal(err)
	}
	fontPath := filepath.Join(fontDir, "source.ttf")
	if err := os.WriteFile(fontPath, goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontDir, "other.ttf"), gobold.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "fonts.conf")
	content := fmt.Sprintf(`<?xml version="1.0"?><!DOCTYPE fontconfig SYSTEM "fonts.dtd"><fontconfig><dir>%s</dir><cachedir>%s</cachedir></fontconfig>`, fontDir, filepath.Join(root, "cache"))
	if err := os.WriteFile(config, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	pdfPath := filepath.Join(root, "input.pdf")
	if err := os.WriteFile(pdfPath, output.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), pdffonts, "-subst", pdfPath)
	cmd.Env = append(os.Environ(), "FONTCONFIG_FILE="+config, "FONTCONFIG_PATH="+root)
	found, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(found, []byte(fontPath)) {
		t.Fatalf("阅读端未加载已安装的源字体: %v\n%s", err, found)
	}
}

// 真实发票涵盖中文、等宽数字、模板及印章；检查可见内容、文字和字体程序。
func TestPDF999ExternalFontsRemainVisibleAndSearchable(t *testing.T) {
	const input = "../../testdata/ofdrw/999.ofd"
	requireRenderFixture(t, input)
	var pdfs [2][]byte
	for i, embed := range []bool{false, true} {
		var output bytes.Buffer
		if err := PDF(t.Context(), input, &output, PDFEmbedExternalFonts(embed)); err != nil {
			t.Fatal(err)
		}
		pdfs[i] = bytes.Clone(output.Bytes())
		fonts := pdfFontEmbedding(t, pdfs[i])
		if len(fonts) == 0 {
			t.Fatal("PDF 缺少可搜索字体资源")
		}
		for name, embedded := range fonts {
			if embedded != embed {
				t.Fatalf("字体 %s 的内嵌状态 = %t，期望 %t", name, embedded, embed)
			}
		}
	}
	if len(pdfs[0]) >= 2*len(pdfs[1]) {
		t.Fatalf("未嵌入字体的 PDF 异常膨胀：%d / %d 字节", len(pdfs[0]), len(pdfs[1]))
	}
	t.Run("文字提取", func(t *testing.T) {
		tool, err := exec.LookPath("pdftotext")
		if err != nil {
			t.Skip("缺少 pdftotext")
		}
		var texts [2]string
		for i, data := range pdfs {
			cmd := exec.CommandContext(t.Context(), tool, "-layout", "-", "-")
			cmd.Stdin = bytes.NewReader(data)
			text, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			texts[i] = string(text)
		}
		if texts[0] != texts[1] || !strings.Contains(texts[0], "财天下科技有限公司") {
			t.Fatal("字体选项改变了发票文字提取")
		}
	})
	for _, name := range []string{"pdftoppm", "mutool"} {
		t.Run(name+"页面内容", func(t *testing.T) {
			tool, err := exec.LookPath(name)
			if err != nil {
				t.Skipf("缺少 %s", name)
			}
			var pages [2]image.Image
			for i, data := range pdfs {
				dir := t.TempDir()
				pdfPath := filepath.Join(dir, "input.pdf")
				pngPath := filepath.Join(dir, "page.png")
				if err := os.WriteFile(pdfPath, data, 0600); err != nil {
					t.Fatal(err)
				}
				args := []string{"draw", "-q", "-r", "120", "-o", pngPath, pdfPath, "1"}
				if name == "pdftoppm" {
					args = []string{"-f", "1", "-l", "1", "-singlefile", "-r", "120", "-png", pdfPath, strings.TrimSuffix(pngPath, ".png")}
				}
				if out, err := exec.CommandContext(t.Context(), tool, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s 渲染失败: %v %s", name, err, out)
				}
				file, err := os.Open(pngPath)
				if err != nil {
					t.Fatal(err)
				}
				pages[i], err = png.Decode(file)
				_ = file.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			// 左半标题和右上密码分别覆盖中文及等宽西文；按相对坐标适配页面尺寸。
			for _, area := range [][4]float64{{0.33, 0.04, 0.42, 0.095}, {0.61, 0.23, 0.95, 0.36}} {
				ink := func(img image.Image) int {
					bounds := img.Bounds()
					count := 0
					for y := int(area[1] * float64(bounds.Dy())); y < int(area[3]*float64(bounds.Dy())); y++ {
						for x := int(area[0] * float64(bounds.Dx())); x < int(area[2]*float64(bounds.Dx())); x++ {
							r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
							if r < 60000 || g < 60000 || b < 60000 {
								count++
							}
						}
					}
					return count
				}
				got, reference := ink(pages[0]), ink(pages[1])
				if reference < 50 || got < reference/2 {
					t.Fatalf("替代字体缺少可见内容：区域 %v，像素 %d / %d", area, got, reference)
				}
			}
		})
	}
}
