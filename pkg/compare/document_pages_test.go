package compare

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDocumentPagePlanUsesIndependentRangesAndExactPairs(t *testing.T) {
	for _, test := range []struct {
		name      string
		selection *DocumentPageSelection
		pairs     []PagePair
		selected  [2]int
	}{
		{"ranges", &DocumentPageSelection{Pages: [2]string{"2-3", "5-7"}}, []PagePair{{2, 5}, {3, 6}, {0, 7}}, [2]int{2, 3}},
		{"exact", &DocumentPageSelection{Mode: "pairs", Pairs: "3:1,1:4"}, []PagePair{{3, 1}, {1, 4}}, [2]int{2, 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := PlanDocumentPages([2]int{5, 7}, test.selection)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(plan.Pairs, test.pairs) || plan.Selected != test.selected {
				t.Fatalf("配对未遵守指定范围和顺序：%+v", plan)
			}
		})
	}
	plan, err := PlanDocumentPages([2]int{2, 3}, nil)
	if err != nil || !reflect.DeepEqual(plan.Pairs, []PagePair{{1, 1}, {2, 2}, {0, 3}}) {
		t.Fatal("整篇预览未包含缺页", plan, err)
	}
}

func TestDocumentPageSelectionRejectsInvalidOrOutOfRangePages(t *testing.T) {
	for _, selection := range []*DocumentPageSelection{
		{Mode: "unknown"}, {Pages: [2]string{"0", ""}}, {Pages: [2]string{"1-", ""}},
		{Pages: [2]string{"1-10001", ""}}, {Pages: [2]string{"1-9999999999999999999999", ""}},
		{Mode: "pairs"}, {Mode: "pairs", Pairs: "1:2,1:3"}, {Mode: "pairs", Pairs: "1:2,3:2"},
		{Mode: "pairs", Pairs: "1:10001"}, {Mode: "pairs", Pairs: "0:1"},
		{Mode: "pairs", Pairs: "1:1", Pages: [2]string{"1", ""}}, {Mode: "ranges", Pairs: "1:1"},
		{Pages: [2]string{"1-3", ""}}, {Mode: "pairs", Pairs: "3:1"},
	} {
		if _, err := PlanDocumentPages([2]int{2, 2}, selection); err == nil {
			t.Fatalf("接受了无效选页：%+v", selection)
		}
	}
	for _, counts := range [][2]int{{0, 2}, {2, 10001}} {
		if _, err := PlanDocumentPages(counts, nil); err == nil {
			t.Fatal("接受了无效总页数", counts)
		}
	}
}

func TestDocumentSelectedPagesSkipOtherOFDContentAndPackageChecks(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	base := testOFD(t, "unselected", "same")
	target := testOFD(t, "same", "other unselected")
	base = rewrite(t, base, func(name string, data []byte) (string, []byte) {
		if strings.Contains(name, "Page_0/") && strings.HasSuffix(name, "Content.xml") {
			return name, []byte("<broken>")
		}
		return name, data
	})
	for _, selection := range []*DocumentPageSelection{
		{Pages: [2]string{"2", "1"}},
		{Mode: "pairs", Pairs: "2:1"},
	} {
		var stages []PDFProgress
		report, err := DocumentPair(t.Context(), base, target, &DocumentPairOptions{
			PageSelection: selection, DPI: 72,
			OnProgress: func(p PDFProgress) { stages = append(stages, p) },
		})
		if err != nil {
			t.Fatal(err)
		}
		result := report.Comparisons[0]
		if report.PageSelection == nil || report.HasPackageComparison() || report.PDF != nil ||
			report.CrossFormat || !report.HasTextComparison() || !result.Equal || len(result.Pages) != 1 {
			t.Fatal("局部 OFD 比较混入未选页或整包结论", result)
		}
		page := result.Pages[0]
		if page.Before != 2 || page.After != 1 || page.Moved || page.TextChanged || page.Visual == nil {
			t.Fatal("没有按显式对应关系比较原始页码", page)
		}
		for _, input := range report.Inputs {
			if len(input.Files) != 0 || len(input.Directories) != 0 {
				t.Fatal("局部比较仍读取了整包文件清单")
			}
		}
		if report.Inputs[0].Pages[0].Selected || report.Inputs[0].Pages[0].Text != "" ||
			report.Inputs[1].Pages[1].Selected || report.Inputs[1].Pages[1].Text != "" {
			t.Fatal("未选页仍提取了文字")
		}
		for _, progress := range stages {
			if progress.Stage == "render" &&
				((progress.Path == base && progress.Page != 2) || (progress.Path == target && progress.Page != 1)) {
				t.Fatal("渲染了未选页", progress)
			}
		}
		for _, format := range []string{"text", "markdown", "json", "html"} {
			var output bytes.Buffer
			if err := WriteReport(&output, report, format); err != nil {
				t.Fatal(err)
			}
			if format == "html" && (!strings.Contains(output.String(), "document-page-selection") ||
				strings.Contains(output.String(), `<details class="page-map-editor"`)) {
				t.Fatal("局部报告未说明范围或仍导出不适用的全篇页映射参数")
			}
		}
	}
}

func TestDocumentSelectedPDFPagesUseDPIAndSkipStructureForBothBackends(t *testing.T) {
	base := writePDFTest(t, pdfTestPage{content: pdfTextContent("Not compared")}, pdfTestPage{content: pdfTextContent("same")})
	target := writePDFTest(t, pdfTestPage{content: pdfTextContent("same")}, pdfTestPage{content: "INVALID STRUCTURE OPERATOR"})
	for _, backend := range []string{"pdfium", "poppler"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "poppler" {
				requirePoppler(t)
			}
			var rendered []PDFProgress
			report, err := DocumentPair(t.Context(), base, target, &DocumentPairOptions{
				PDFBackend: backend, DPI: 72, PageSelection: &DocumentPageSelection{Mode: "pairs", Pairs: "2:1"},
				OnProgress: func(p PDFProgress) {
					if p.Stage == "render" {
						rendered = append(rendered, p)
					}
					if p.Stage == "structure" {
						t.Error("选页模式仍启动了结构分析")
					}
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			result := report.Comparisons[0]
			if report.PDF == nil || report.PDF.Structure || result.PDFStructure != nil ||
				!result.Equal || len(result.Pages) != 1 || result.Pages[0].Moved || report.Options.DPI != 72 {
				t.Fatal("PDF 选页或 DPI 未生效", result)
			}
			if len(rendered) != 2 {
				t.Fatal("没有仅渲染指定的两页", rendered)
			}
			for _, progress := range rendered {
				if (progress.Path == base && progress.Page != 2) || (progress.Path == target && progress.Page != 1) {
					t.Fatal("渲染了未选页", progress)
				}
			}
		})
	}
}

func TestDocumentRangeExtraPagesAreReportedWithoutComparingOtherPages(t *testing.T) {
	a, b := testOFD(t, "same", "outside"), testOFD(t, "outside", "same", "added")
	report, err := DocumentPair(t.Context(), a, b, &DocumentPairOptions{
		PageSelection: &DocumentPageSelection{Pages: [2]string{"1", "2-3"}}, DPI: 72,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := report.Comparisons[0]
	if len(result.Pages) != 2 || result.Summary.PagesAdded != 1 || result.Summary.PagesMoved != 0 ||
		result.Pages[0].Before != 1 || result.Pages[0].After != 2 || result.Pages[1].Before != 0 || result.Pages[1].After != 3 {
		t.Fatal("顺序配对未正确处理所选页数量差异", result)
	}
}

func TestDocumentSelectedPagesSupportOFDAndPDFInBothDirections(t *testing.T) {
	ofd := testImageDocumentOFD(t)
	pdf := writePDFTest(t, pdfTestPage{}, pdfTestPage{})
	for _, paths := range [][2]string{{ofd, pdf}, {pdf, ofd}} {
		report, err := DocumentPair(t.Context(), paths[0], paths[1], &DocumentPairOptions{
			PDFBackend: "pdfium", DPI: 72,
			PageSelection: &DocumentPageSelection{Pages: [2]string{"2", "1"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !report.CrossFormat || report.PDF == nil || report.PageSelection == nil ||
			report.PDF.Structure || report.HasPackageComparison() || len(report.Comparisons[0].Pages) != 1 {
			t.Fatal("跨格式局部比较的检查范围不正确", report.Comparisons[0])
		}
		page := report.Comparisons[0].Pages[0]
		if page.Before != 2 || page.After != 1 || page.Moved ||
			report.Inputs[0].Pages[0].Selected || report.Inputs[1].Pages[1].Selected {
			t.Fatal("跨格式局部比较没有保留单侧选页与原始对应关系", page)
		}
	}
}

func TestDocumentPageCountAndComparisonKeepCancellationAndInputLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DocumentPageCount(ctx, "missing.ofd"); !errors.Is(err, context.Canceled) {
		t.Fatal("页数读取丢失了取消", err)
	}
	if _, err := DocumentPair(ctx, "missing.ofd", "missing.pdf", &DocumentPairOptions{PageSelection: &DocumentPageSelection{}}); !errors.Is(err, context.Canceled) {
		t.Fatal("局部比较丢失了取消", err)
	}
	for _, path := range []string{testOFD(t, "one", "two"), writePDFTest(t, pdfTestPage{}, pdfTestPage{})} {
		count, err := DocumentPageCount(t.Context(), path)
		if err != nil || count != 2 {
			t.Fatal("未能只读取总页数", path, count, err)
		}
	}
	large := filepath.Join(t.TempDir(), "large.pdf")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(512<<20 + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := DocumentPageCount(t.Context(), large); err == nil || !strings.Contains(err.Error(), "512 MiB") {
		t.Fatal("选页预览绕过了输入大小限制", err)
	}
	for _, pair := range [][2]string{{"missing.txt", "missing.pdf"}, {"missing.png", "missing.ofd"}} {
		if _, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{PageSelection: &DocumentPageSelection{}}); !errors.Is(err, ErrDocumentSelection) {
			t.Fatal("向非文档组合应用了双侧选页", pair, err)
		}
	}
}

func TestDocumentSelectionIsCopiedAndFullDocumentDPIIsApplied(t *testing.T) {
	selection := &DocumentPageSelection{Pages: [2]string{"2,1-2", "1"}}
	settings, err := NormalizeDocumentPairOptions(DocumentPairOptions{PageSelection: selection})
	if err != nil || settings.PageSelection == selection || settings.PageSelection.Pages[0] != "1-2" || selection.Pages[0] != "2,1-2" {
		t.Fatal("规范化修改了调用方配置或没有合并范围", settings, err)
	}
	base := testOFD(t, "same")
	for _, dpi := range []float64{72, 144} {
		report, err := DocumentPair(t.Context(), base, base, &DocumentPairOptions{DPI: dpi})
		if err != nil || report.Options.DPI != dpi || !report.HasPackageComparison() {
			t.Fatal("整篇 DPI 设置丢失或默认检查范围改变", dpi, err)
		}
	}
	_, err = DocumentPair(t.Context(), base, base, &DocumentPairOptions{PageSelection: &DocumentPageSelection{Pages: [2]string{"2", "1"}}})
	if !errors.Is(err, ErrDocumentSelection) && (err == nil || !strings.Contains(err.Error(), "未选中")) {
		t.Fatalf("不存在的页码未被拒绝：%v", err)
	}
}
