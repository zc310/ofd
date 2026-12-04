package compare

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/converter"
	"github.com/zc310/ofd/pkg/creator"
	"golang.org/x/image/font/gofont/goregular"
)

func TestOFDSnapshotOrdersTextByPositionInsteadOfObjectOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "positioned.ofd")
	items := []creator.Item{
		creator.Text{X: 2, Y: 15, Width: 10, Height: 4, Font: "Go", Size: 3, Value: "Hello"},
		creator.Text{X: 13, Y: 15, Width: 10, Height: 4, Font: "Go", Size: 3, Value: "world"},
		creator.Text{X: 2, Y: 2, Width: 20, Height: 4, Font: "Go", Size: 3, Value: "Title"},
	}
	data, err := creator.Marshal(creator.Document{
		ID: "text-order", PageSize: creator.PageSize{Width: 40, Height: 30},
		Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}},
		Pages: []creator.Page{{Items: items}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := openSnapshot(t.Context(), path, Options{pagesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.close()
	if got, want := snapshot.input.Pages[0].Text, "Title\nHello world"; got != want {
		t.Fatalf("比较快照没有按页面位置聚行：%q，预期 %q", got, want)
	}
}

func TestOFDSnapshotUsesCTMAndIndividualTextCodeWidths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codes.ofd")
	data, err := creator.Marshal(creator.Document{
		ID: "text-codes", PageSize: creator.PageSize{Width: 40, Height: 40},
		Fonts: []creator.Font{{Name: "Go", Data: goregular.TTF}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Text{X: 2, Y: 10, Width: 20, Height: 4, Font: "Go", Size: 3, Value: "Title"},
			creator.Text{
				X: 2, Y: 20, Width: 30, Height: 10, Font: "Go", Size: 1,
				CTM: &creator.CTM{2, 0, 0, 2, 0, -20},
				TextCodes: []creator.TextCode{
					{Value: "a", X: new(0.0), Y: new(1.0)},
					{Value: "b", X: new(0.56), Y: new(1.0)},
				},
			},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := openSnapshot(t.Context(), path, Options{pagesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.close()
	if got, want := snapshot.input.Pages[0].Text, "ab\nTitle"; got != want {
		t.Fatalf("CTM 或 TextCode 字框处理错误：%q，预期 %q", got, want)
	}
	var output bytes.Buffer
	if err := converter.Text(t.Context(), path, &output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "ab\nTitle\n"; got != want {
		t.Fatalf("TXT 转换与比较没有共用字符定位：%q，预期 %q", got, want)
	}
}

func TestCrossFormatPDFTextUsesPositionsInsteadOfPopplerBlocks(t *testing.T) {
	options, err := NormalizePDFOptions(PDFOptions{})
	if err != nil {
		t.Fatal(err)
	}
	options.pagesOnly = true
	s := &pdfSnapshot{options: options}
	page, err := s.pageFromBBox(t.Context(), 1, pdfBBoxPage{
		Width: 200, Height: 100,
		Blocks: []pdfBBoxBlock{
			{Lines: []pdfBBoxLine{{Words: []pdfBBoxWord{{Text: "world", XMin: 60, YMin: 30, XMax: 90, YMax: 40}}}}},
			{Lines: []pdfBBoxLine{{Words: []pdfBBoxWord{{Text: "Title", XMin: 10, YMin: 10, XMax: 40, YMax: 20}}}}},
			{Lines: []pdfBBoxLine{{Words: []pdfBBoxWord{{Text: "Hello", XMin: 10, YMin: 30, XMax: 40, YMax: 40}}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := page.Text, "Title\nHello world"; got != want {
		t.Fatalf("跨格式 PDF 未采用共同的聚行规则：%q，预期 %q", got, want)
	}
}

func TestIntroPage42CrossFormatTextHasSameReadingOrderAndLines(t *testing.T) {
	requirePoppler(t)
	paths := []string{
		filepath.Join("..", "..", "testdata", "suwell", "intro.pdf"),
		filepath.Join("..", "..", "testdata", "ofdrw", "intro.ofd"),
	}
	for _, path := range paths {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			t.Skipf("缺少样本 %s", path)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	pageOptions := Options{Pages: "42", PageMatch: "number", pagesOnly: true}
	options, err := NormalizePDFOptions(PDFOptions{
		Options: pageOptions,
		Profile: "regression", TempDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	settings := &PDFSettings{Tools: map[string]string{}}
	tools, err := discoverPDFTools(t.Context(), true, false, options.Backend, settings)
	if err != nil {
		t.Fatal(err)
	}
	defer tools.close()
	pdf, err := openPDFSnapshot(t.Context(), paths[0], options, tools, settings)
	if err != nil {
		t.Fatal(err)
	}
	defer pdf.close()
	ofd, err := openSnapshot(t.Context(), paths[1], options.Options)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.close()
	before, after := pdf.input.Pages[41].Text, ofd.input.Pages[41].Text
	t.Logf("PDF 第42页：\n%s\nOFD 第42页：\n%s", before, after)
	if !strings.HasPrefix(after, "北京澎思科技有限公司\n") || len(strings.Split(after, "\n")) != 8 {
		t.Fatalf("公司名称顺序或同行合并错误：%q", after)
	}
	if before != after {
		t.Fatalf("跨格式文字仍存在提取差异：\nPDF：%q\nOFD：%q", before, after)
	}
	var output bytes.Buffer
	if err := converter.Text(t.Context(), paths[1], &output, converter.Page(42)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	wantLines := strings.Split(after, "\n")
	if len(lines) != len(wantLines) {
		t.Fatalf("TXT 转换与比较的聚行结果不同：%q", output.String())
	}
	for i := range lines {
		// TXT 会补列对齐空格，去掉空格后应保持相同的行内容与顺序。
		if strings.Join(strings.Fields(lines[i]), "") != strings.Join(strings.Fields(wantLines[i]), "") {
			t.Fatalf("TXT 第 %d 行与比较提取不同：%q / %q", i+1, lines[i], wantLines[i])
		}
	}
	for _, pair := range [][2]*snapshot{{pdf, ofd}, {ofd, pdf}} {
		remaining := int64(0)
		result, err := compareSnapshots(t.Context(), pair[0], pair[1], options.Options, &remaining)
		if err != nil {
			t.Fatal(err)
		}
		if result.Pages[0].TextChanged || len(result.Pages[0].TextDiff) != 0 {
			t.Fatal("跨格式比较仍将分块差异报告为文字变化")
		}
	}
	ofd.input.Pages[41].Text = strings.ReplaceAll(after, "400-1199-177", "400-1199-178")
	remaining := int64(0)
	result, err := compareSnapshots(t.Context(), pdf, ofd, options.Options, &remaining)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Pages[0].TextChanged || len(result.Pages[0].TextDiff) == 0 {
		t.Fatal("聚行处理掩盖了电话号码的真实变化")
	}
}
