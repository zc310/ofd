package report

import (
	"errors"
	"reflect"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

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
