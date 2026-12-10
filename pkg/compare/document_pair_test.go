package compare

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/testutil"
	"github.com/zc310/ofd/pkg/creator"
)

func TestDocumentPairComparesVisiblePagesInBothDirections(t *testing.T) {
	requirePoppler(t)
	dir := t.TempDir()
	ofd := filepath.Join(dir, "page.OFD")
	pdf := filepath.Join(dir, "page.PDF")
	data, err := creator.Marshal(creator.Document{ID: "blank", PageSize: creator.PageSize{Width: 25.4, Height: 25.4}, Pages: []creator.Page{{}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ofd, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pdf, testutil.MinimalPDF(nil, 72, 72), 0600); err != nil {
		t.Fatal(err)
	}
	longer := testOFD(t, "Changed", "Added")
	for _, pair := range [][2]string{{ofd, pdf}, {pdf, ofd}, {ofd, ofd}, {longer, pdf}, {pdf, longer}} {
		r, err := DocumentPair(t.Context(), pair[0], pair[1], nil)
		if err != nil {
			t.Fatal(err)
		}
		c := r.Comparisons[0]
		changed := pair[0] == longer || pair[1] == longer
		if c.Equal == changed || r.CrossFormat != (pair[0] != pair[1]) || len(c.Files) != 0 || c.PDFStructure != nil {
			t.Fatalf("报告结论错误：%v，整体相同 %v，跨格式 %v", pair, c.Equal, r.CrossFormat)
		}
		if changed && (!c.Pages[0].TextChanged || c.Pages[0].Visual.ChangedPixels == 0 || c.Summary.PagesAdded+c.Summary.PagesRemoved != 1) {
			t.Fatalf("未识别文字、画面或页数变化：%v", pair)
		}
		var html bytes.Buffer
		if err := WriteReport(&html, r, "html"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html.String(), "data:image/png;base64,") || strings.Contains(html.String(), "<h3>目录结构</h3>") == r.CrossFormat {
			t.Fatalf("离线报告未正确展示页面或结构：%v", pair)
		}
	}
}

func TestDocumentPairPassesRegionFiltersToWholeDocumentAndSelectedPages(t *testing.T) {
	a, b := testOFD(t, "Amount 100"), testOFD(t, "Amount 200")
	for _, selection := range []*DocumentPageSelection{nil, {Mode: "pairs", Pairs: "1:1"}} {
		settings := DocumentPairOptions{DPI: 72, PageSelection: selection}
		raw, err := DocumentPair(t.Context(), a, b, &settings)
		if err != nil {
			t.Fatal(err)
		}
		settings.MinRegionPixels, settings.MinRegionDensity = 10_000_000, .05
		filtered, err := DocumentPair(t.Context(), a, b, &settings)
		if err != nil {
			t.Fatal(err)
		}
		original, visual := raw.Comparisons[0].Pages[0].Visual, filtered.Comparisons[0].Pages[0].Visual
		if original.ChangedPixels == 0 || original.RegionCount == 0 ||
			visual.ChangedPixels != original.ChangedPixels || visual.Ratio != original.Ratio || visual.Bounds != original.Bounds ||
			visual.RegionCount != 0 || visual.IgnoredRegionPixels != visual.ChangedPixels || filtered.Comparisons[0].PagesEqual ||
			filtered.Options.MinRegionPixels != settings.MinRegionPixels || filtered.Options.MinRegionDensity != .05 {
			t.Fatalf("文档区域过滤未应用或改变了原始画面差异：%+v，%+v", visual, filtered.Options)
		}
	}
}
