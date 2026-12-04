package compare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/font/gofont/goregular"
)

func testTextDocumentOFD(t *testing.T, pages ...string) string {
	t.Helper()
	doc := creator.Document{ID: "text-document", PageSize: creator.PageSize{Width: 100, Height: 80},
		Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}}}
	for _, text := range pages {
		page := creator.Page{}
		for i, line := range strings.Split(text, "\n") {
			if line != "" {
				page.Items = append(page.Items, creator.Text{X: 5, Y: 5 + float64(i)*6, Width: 90, Height: 5,
					Font: "Go", Size: 3, Value: line})
			}
		}
		doc.Pages = append(doc.Pages, page)
	}
	data, err := creator.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "text.ofd")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTextDocumentOFDComparesWholeContentAndPreservesOriginalPagesBothDirections(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	document := testTextDocumentOFD(t, "The contract", "is valid.")
	text := testTextFile(t, "reference.txt", []byte("The contract is valid.\n"))
	for _, pair := range [][2]string{{text, document}, {document, text}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1], nil)
		if err != nil {
			t.Fatal(err)
		}
		i := report.Text.DocumentInput - 1
		source := report.Inputs[i].Text
		if !report.Comparisons[0].Equal || report.Text.Mode != "content" || !report.CrossFormat ||
			report.PDF != nil || report.Image != nil || report.HasPackageComparison() || !report.HasTextComparison() ||
			report.Options.Visual || report.Options.DPI != 0 || len(report.Inputs[i].Files) != 0 ||
			source.Lines[0].Page != 1 || source.Lines[1].Page != 2 || textSourceContent(source) != "The contract\nis valid." {
			t.Fatal("混合文字比较覆盖范围、原文或来源页码不正确")
		}
		location := source.Location(1)
		if len(location.Pages) != 2 || location.Pages[0] != 1 || location.Pages[1] != 2 {
			t.Fatalf("跨页正文丢失来源：%+v", location)
		}
		for _, format := range []string{"text", "markdown", "html", "json"} {
			var output bytes.Buffer
			if err := WriteReport(&output, report, format); err != nil {
				t.Fatal(err)
			}
		}
	}
	report, err := DocumentPair(t.Context(), text, document, &DocumentPairOptions{TextMode: "strict"})
	if err != nil || report.Comparisons[0].Equal {
		t.Fatalf("严格模式忽略了实际折行：%v", err)
	}
}

func TestTextDocumentSelectionKeepsOriginalNumbersAndDoesNotCompareUnselectedPages(t *testing.T) {
	document := testTextDocumentOFD(t, "not selected", "The contract", "is valid.", "not selected")
	text := testTextFile(t, "reference.txt", []byte("The contract is valid."))
	for _, pair := range [][2]string{{text, document}, {document, text}} {
		report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{TextPages: "2-3"})
		if err != nil {
			t.Fatal(err)
		}
		input := report.Inputs[report.Text.DocumentInput-1]
		if !report.Comparisons[0].Equal || report.Text.DocumentPages != "2-3" ||
			input.Pages[0].Selected || !input.Pages[1].Selected || input.Pages[3].Selected ||
			input.Text.Lines[0].Page != 2 || input.Text.Lines[1].Page != 3 {
			t.Fatal("文字选页丢失原始页号或比较了范围外页面")
		}
	}
	for _, pages := range []string{"0", "3-1", "unknown", "10000"} {
		if _, err := DocumentPair(t.Context(), text, document, &DocumentPairOptions{TextPages: pages}); err == nil {
			t.Fatalf("无效或不存在的页范围未拒绝：%s", pages)
		}
	}
}

func TestTextDocumentPDFNeedsOnlyTextToolAndPDFiumWorksWithoutExternalTools(t *testing.T) {
	document := writePDFTest(t, pdfTestPage{content: pdfTextContent("The contract")},
		pdfTestPage{content: pdfTextContent("is valid.")})
	text := testTextFile(t, "reference.txt", []byte("The contract is valid."))
	for _, backend := range []string{"poppler", "pdfium"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "poppler" {
				tool, err := exec.LookPath("pdftotext")
				if err != nil {
					t.Skip("未安装 pdftotext")
				}
				if runtime.GOOS != "windows" {
					dir := t.TempDir()
					if err := os.Symlink(tool, filepath.Join(dir, "pdftotext")); err != nil {
						t.Fatal(err)
					}
					t.Setenv("PATH", dir)
				}
			} else {
				t.Setenv("PATH", t.TempDir())
			}
			for _, pair := range [][2]string{{text, document}, {document, text}} {
				report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{PDFBackend: backend})
				if err != nil {
					t.Fatal(err)
				}
				if !report.Comparisons[0].Equal || report.PDF == nil || report.PDF.Backend != backend ||
					report.PDF.Structure || report.PDF.Tools["pdftoppm"] != "" || report.Options.Visual {
					t.Fatal("PDF 文字混比调用了渲染工具或丢失实际后端")
				}
			}
		})
	}
}

func TestTextDocumentRejectsNoTextAndReportsPartiallyUncoveredPages(t *testing.T) {
	text := testTextFile(t, "reference.txt", []byte("The contract is valid."))
	blank := testTextDocumentOFD(t, "", "")
	if _, err := DocumentPair(t.Context(), text, blank, nil); !errors.Is(err, errTextInput) {
		t.Fatal("无可提取文字的文档被当作普通空文本", err)
	}
	document := testTextDocumentOFD(t, "The contract", "", "is valid.")
	report, err := DocumentPair(t.Context(), text, document, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Comparisons[0].Equal || len(report.Text.EmptyPages) != 1 || report.Text.EmptyPages[0] != 2 {
		t.Fatal("部分无文字页面的比较结论或覆盖提示不正确")
	}
	report.Options.Language = "en"
	var html bytes.Buffer
	if err := WriteReport(&html, report, "html"); err != nil || !strings.Contains(html.String(), "Document pages 2 have no extractable text") {
		t.Fatal("离线报告缺少翻译后的覆盖范围提示", err)
	}
	pdf := writePDFTest(t, pdfTestPage{})
	if _, err := DocumentPair(t.Context(), text, pdf, &DocumentPairOptions{PDFBackend: "pdfium"}); !errors.Is(err, errTextInput) {
		t.Fatal("无文字 PDF 被当成普通空文本", err)
	}
}

func TestTextContentNormalizesWrapsWithoutChangingWordsNumbersOrPunctuation(t *testing.T) {
	for _, entry := range []struct {
		text  string
		pages []string
		equal bool
	}{
		{"本合同自双方签字盖章之日起生效。金额100.00元。", []string{"本合同自双方", "签字盖章之日起生效。\n金额100.00元。"}, true},
		{" A \t B\n\nC ", []string{"A B C"}, true},
		{"First sentence. Next sentence!", []string{"First sentence.\nNext", "sentence!"}, true},
		{"合同金额100元。", []string{"合同金额200元。"}, false},
		{"甲，乙。", []string{"甲,乙。"}, false},
		{"A B", []string{"AB"}, false},
		{"A", []string{"a"}, false},
		{"contract", []string{"con", "tract"}, false},
	} {
		txt, err := openTextSnapshot(t.Context(), testTextFile(t, "source.txt", []byte(entry.text)), "auto", Options{})
		if err != nil {
			t.Fatal(err)
		}
		input := Input{}
		for i, page := range entry.pages {
			input.Pages = append(input.Pages, Page{Number: i + 1, Text: page, Selected: true})
		}
		doc, _, err := documentTextSource(t.Context(), input)
		if err != nil {
			t.Fatal(err)
		}
		original := textSourceContent(doc)
		for _, source := range []*TextSource{txt.Text, doc} {
			if err := prepareTextContent(t.Context(), source); err != nil {
				t.Fatal(err)
			}
			checkTextOrigins(t, source)
		}
		result, err := compareTextSources(t.Context(), txt.Text, doc)
		if err != nil || (result.Changes == 0) != entry.equal || textSourceContent(doc) != original {
			t.Fatalf("内容比较规则或原文保留错误：%q，%+v，%v", entry.text, result, err)
		}
	}
}

func checkTextOrigins(t *testing.T, source *TextSource) {
	t.Helper()
	raw := []rune(textSourceContent(source))
	for _, line := range source.ReviewLines() {
		if line.End-line.Start != utf8.RuneCountInString(line.Text) {
			t.Fatal("比较单元 Unicode 偏移不正确")
		}
		for _, origin := range line.Origins {
			if origin.Start < line.Start || origin.End > line.End || origin.Start >= origin.End ||
				origin.SourceStart < 0 || origin.SourceStart >= origin.SourceEnd || origin.SourceEnd > len(raw) ||
				origin.Line < 1 || origin.Line > len(source.Lines) {
				t.Fatalf("来源映射越界：%+v", origin)
			}
		}
	}
}

func TestTextContentRetainsEmptyNormalizedViewInJSONAndHonorsCancellation(t *testing.T) {
	path := testTextFile(t, "empty.txt", []byte(" \n\t"))
	report, err := DocumentPair(t.Context(), path, path, &DocumentPairOptions{TextMode: "content"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var restored Report
	if err := json.Unmarshal(data, &restored); err != nil || len(restored.Inputs[0].Text.ReviewLines()) != 0 {
		t.Fatal("JSON 往返把已规范化的空正文恢复成原始空白", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := prepareTextContent(ctx, &TextSource{Lines: []TextLine{{Text: "文字"}}}); !errors.Is(err, context.Canceled) {
		t.Fatal("整理正文时取消错误不可识别", err)
	}
}

func TestTextDocumentKeepsSnapshotsAndCleansUpAfterCancellation(t *testing.T) {
	document := testTextDocumentOFD(t, "The contract", "is valid.")
	data, err := os.ReadFile(document)
	if err != nil {
		t.Fatal(err)
	}
	text := testTextFile(t, "reference.txt", []byte("The contract is valid."))
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	report, err := DocumentPair(t.Context(), text, document, &DocumentPairOptions{OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			if err := os.WriteFile(document, []byte("源文件已替换"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}})
	if err != nil || !report.Comparisons[0].Equal || report.Inputs[1].SHA256 != digest(data) {
		t.Fatal("混合文字比较重读了更新后的源文件", err)
	}
	if err := os.WriteFile(document, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = DocumentPair(ctx, text, document, &DocumentPairOptions{OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("混合文字取消错误不可识别", err)
	}
	entries, err := os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatal("混合文字成功或取消后遗留快照", err, entries)
	}
}
