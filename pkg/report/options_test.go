package report

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestPageOptionsValidateBeforeLoadingFonts(t *testing.T) {
	for _, o := range []Options{
		{PageSize: creator.PageSize{Width: 100}},
		{PageSize: creator.PageSize{Width: math.Inf(1), Height: 100}},
		{Margins: &flow.Margins{Left: math.NaN(), Bottom: 18}},
		{Margins: &flow.Margins{Left: -1, Bottom: 18}},
		{Margins: &flow.Margins{Right: 210, Bottom: 18}},
		{Margins: &flow.Margins{Bottom: 7}},
		{Margins: &flow.Margins{Top: 7, Bottom: 18}, Header: "Header"},
		{Header: "A\nB"}, {Footer: "A\rB"}, {Footer: "Footer", HideFooter: true},
		{HeaderAlign: "justify"}, {FooterAlign: "invalid"},
	} {
		if _, err := New(t.Context(), creator.Document{}, "missing.ttf", o); !errors.Is(err, errPageSetup) {
			t.Errorf("页面配置未提前拒绝：%+v，%v", o, err)
		}
	}
}

func TestPageOptionsPreserveDefaultsAndLandscapeOrientation(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		options Options
		width   float64
	}{
		{Options{}, Width},
		{Options{Landscape: true}, 261},
		{Options{Landscape: true, PageSize: creator.PageSize{Width: 160, Height: 100}}, 124},
		{Options{Margins: &flow.Margins{}, HideFooter: true}, 210},
	} {
		b, err := NewWithFonts(t.Context(), creator.Document{ID: "page"}, fonts, tc.options)
		if err != nil {
			t.Fatal(err)
		}
		if b.ContentWidth() != tc.width || (b.Document.Options.Footer == "") != tc.options.HideFooter {
			t.Fatalf("页面配置未生效：%+v", tc)
		}
		b.Table([]string{"Header"}, nil, []float64{tc.width})
		if _, err := b.Build(); err != nil {
			t.Fatal(err)
		}
		b.Table([]string{"Header"}, nil, []float64{tc.width + 1})
		if _, err := b.Build(); !errors.Is(err, errTableTooWide) {
			t.Errorf("未拒绝超出版心的表格：%v", err)
		}
	}
}

func TestCustomPageWrapsContentAndRepeatsHeaderAndFooter(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := flow.Margins{Top: 15, Bottom: 15, Left: 12, Right: 18}
	size := creator.PageSize{Width: 110, Height: 130}
	b, err := NewWithFonts(t.Context(), creator.Document{ID: "custom"}, fonts, Options{
		PageSize: size, Margins: &m, Header: "Header", Footer: "Page {page}/{pages}",
	})
	if err != nil {
		t.Fatal(err)
	}
	m.Left = 0
	if b.ContentWidth() != 80 {
		t.Fatalf("版心宽度：%g", b.ContentWidth())
	}
	long := strings.Repeat("W", 60)
	b.Paragraph(long, nil)
	b.Callout("info", "Note", long)
	b.Tree(TreeNode{Text: "Root", Children: []TreeNode{{Text: long}}})
	b.Document.AddPageBreak()
	b.Paragraph("End", nil)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if doc.PageSize != size || len(doc.Pages) != 2 {
		t.Fatalf("纸张尺寸或页数异常：%+v，%d", doc.PageSize, len(doc.Pages))
	}
	found := false
	for i, page := range doc.Pages {
		var text strings.Builder
		for _, item := range page.Items {
			switch v := item.(type) {
			case creator.Path:
				if v.Name == "report-tree-background" {
					found = true
					if v.X != 12 || v.Width != 80 {
						t.Fatalf("树形背景越出版心：%g，%g", v.X, v.Width)
					}
				}
			case creator.Text:
				text.WriteString(v.Value)
				for _, code := range v.TextCodes {
					text.WriteString(code.Value)
				}
			}
		}
		if !strings.Contains(text.String(), "Header") || !strings.Contains(text.String(), []string{"Page 1/2", "Page 2/2"}[i]) {
			t.Errorf("第 %d 页页眉页脚异常：%q", i+1, text.String())
		}
	}
	if !found {
		t.Fatal("未找到树形背景")
	}
}

func TestThemeSelectionPreservesPresetAndBuildsReport(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), reportTestChineseFont(t, gobold.TTF, 700))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		want flow.Theme
	}{
		{"", flow.Fluent2Theme()},
		{" FLUENT2 ", flow.Fluent2Theme()},
		{"material", flow.MaterialTheme()},
		{"material2", flow.Material2Theme()},
		{"material3", flow.Material3Theme()},
		{"carbon", flow.CarbonTheme()},
		{"bootstrap5", flow.Bootstrap5Theme()},
	} {
		t.Run(test.name, func(t *testing.T) {
			b, err := NewWithFonts(t.Context(), creator.Document{ID: "theme-selection"}, fonts, Options{Theme: test.name})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(b.Document.Options.Theme, test.want) {
				t.Fatal("报告未使用所选主题的字号、间距、字体或配色")
			}
			b.Heading(1, "Report", nil)
			b.Paragraph("Body", nil)
			b.Callout("info", "Note", "Details")
			b.Table([]string{"Header"}, [][]flow.TableCell{{{Text: "Cell"}}}, []float64{Width})
			if _, err := b.Build(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPaletteSnapshotsOverridesAcrossReportsSharingFonts(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	custom := creator.Color{R: 10, G: 90, B: 80}
	want := custom
	opts := Options{Palette: Palette{Success: &custom, StripeFill: &custom, Muted: &creator.Color{}}}
	b, err := NewWithFonts(t.Context(), creator.Document{ID: "custom"}, fonts, opts)
	if err != nil {
		t.Fatal(err)
	}
	custom = Red
	other, err := NewWithFonts(t.Context(), creator.Document{ID: "default"}, fonts)
	if err != nil {
		t.Fatal(err)
	}
	for _, builder := range []*Builder{b, other} {
		builder.Callout("success", "Done", "OK")
		builder.Metrics([]Metric{{Label: "Count", Value: "10", Variant: "success"}})
		for _, option := range []TableOptions{{Striped: true}, {}, {Striped: true, StripeFill: &Blue}} {
			builder.Table([]string{"ID"}, [][]flow.TableCell{{{Text: "1"}}, {{Text: "2"}}}, []float64{60}, option)
		}
		if _, err := builder.Build(); err != nil {
			t.Fatal(err)
		}
		blocks := builder.Document.Blocks
		accent, muted := &want, &creator.Color{}
		if builder == other {
			accent, muted = &Green, &Muted
		}
		grid := blocks[1].Table.Grid
		if !reflect.DeepEqual(blocks[0].Callout.AccentColor, accent) ||
			!reflect.DeepEqual(grid[1][0].Style.Color, accent) || !reflect.DeepEqual(grid[0][0].Style.Color, muted) {
			t.Fatal("提示框与指标卡未使用各自报告的配色")
		}
		if blocks[3].Table.StripeFill != nil || !reflect.DeepEqual(blocks[4].Table.StripeFill, &Blue) ||
			reflect.DeepEqual(blocks[2].Table.StripeFill, &want) != (builder == b) {
			t.Fatal("隔行底色未遵循开关、报告配色和单表覆盖顺序")
		}
	}
}

func TestInvalidThemeIsRejectedBeforeFontLoading(t *testing.T) {
	if _, err := New(t.Context(), creator.Document{}, "missing-font.ttf", Options{Theme: "unknown"}); !errors.Is(err, errUnknownTheme) {
		t.Fatalf("无效主题未在字体加载前报错: %v", err)
	}
	if _, err := NewWithFonts(t.Context(), creator.Document{}, nil, Options{Theme: "unknown"}); !errors.Is(err, errUnknownTheme) {
		t.Fatalf("内存字体入口未验证主题: %v", err)
	}
	if _, err := New(t.Context(), creator.Document{}, "missing-font.ttf", Options{}, Options{}); !errors.Is(err, errOptionsCount) {
		t.Fatalf("多组构建选项被静默忽略: %v", err)
	}
}
