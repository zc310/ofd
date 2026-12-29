package report

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

func TestHeadingPreservesFirstErrorIncludingCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		name := "文字准备失败"
		if canceled {
			name = "上下文取消"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := calloutTestBuilder(ctx, t)
			if canceled {
				cancel()
			} else {
				delete(b.fonts, b.Document.Options.Theme.Body.Font)
			}
			b.Paragraph("Body", nil)
			first := b.err
			b.Heading(0, "Invalid", nil)
			b.Heading(1, "Valid", nil)
			if _, err := b.Build(); first == nil || !errors.Is(err, first) {
				t.Fatalf("后续标题覆盖了首次错误: first=%v got=%v", first, err)
			}
		})
	}
}

func TestBuilderMeasuresAcrossFacesSizesAndCacheCollisions(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), reportTestChineseFont(t, gobold.TTF, 700))
	if err != nil {
		t.Fatal(err)
	}
	b := calloutTestBuilder(t.Context(), t)
	var buf sfnt.Buffer
	for _, f := range []Font{fonts.regular, fonts.bold, fonts.regular} {
		for _, size := range []float64{10, 24} {
			// U+4E2D 与连字符 U+002D 落在同一槽位。
			for _, r := range "ii-中-" {
				glyph, err := f.Face.GlyphIndex(&buf, r)
				if err != nil || glyph == 0 {
					t.Fatalf("测试字体缺字 %q：%v", r, err)
				}
				a, err := f.Face.GlyphAdvance(&buf, glyph, 64000, font.HintingNone)
				if err != nil {
					t.Fatal(err)
				}
				want := float64(a) / 64000 * size * 25.4 / 72
				got, err := b.treeTextWidth(f, string(r), size)
				if err != nil || got != want {
					t.Fatalf("%q %gpt：期望 %g，实际 %g，错误 %v", r, size, want, got, err)
				}
			}
		}
	}
}

func TestPrepareTextKeepsCombiningMarksAfterEscapeWhenWrapping(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	f := fonts.regular
	for _, prefix := range []string{"\x00", `\U0010FFFF`} {
		text := prefix + "\u0301\u0301" + strings.Repeat("W", 30)
		wide, err := f.PrepareText(t.Context(), text, 10, Width)
		if err != nil || !strings.Contains(wide, "\u0301\u0301") {
			t.Fatalf("未保留组合字符：%+q，%v", wide, err)
		}
		narrow, err := f.PrepareText(t.Context(), text, 10, 25)
		if err != nil || narrow == wide || strings.ReplaceAll(narrow, "\n", "") != wide {
			t.Errorf("换行改变了文字：%+q -> %+q，%v", wide, narrow, err)
		}
	}
}

func TestPrepareTextRejectsCanceledContextForEmptyText(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	f := b.fonts[b.Document.Options.Theme.Body.Font]
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.PrepareText(ctx, "", 10, Width); !errors.Is(err, context.Canceled) {
		t.Fatalf("空文字忽略了取消: %v", err)
	}
}

func TestPrepareTextRejectsNonFiniteOrNonPositiveDimensions(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	f := b.fonts[b.Document.Options.Theme.Body.Font]
	for _, value := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1)} {
		for _, size := range []bool{false, true} {
			pointSize, width := 10.0, Width
			if size {
				pointSize = value
			} else {
				width = value
			}
			if _, err := f.PrepareText(t.Context(), "Text", pointSize, width); err == nil {
				t.Errorf("非法尺寸未返回错误: size=%v width=%v", pointSize, width)
			}
		}
	}
}

func TestPrepareTextRejectsNilContextAndUninitializedFont(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	f := b.fonts[b.Document.Options.Theme.Body.Font]
	if _, err := f.PrepareText(nil, "Text", 10, Width); err == nil { //nolint:staticcheck // 有意传入空上下文，验证公开接口返回错误而非 panic。
		t.Fatal("空上下文未返回错误")
	}
	if _, err := (Font{}).PrepareText(t.Context(), "Text", 10, Width); err == nil {
		t.Fatal("未初始化字体未返回错误")
	}
}

func TestTableRejectsColumnWidthsWithoutUsableTextArea(t *testing.T) {
	for _, width := range []float64{-1, 0, 2, 3, math.NaN(), math.Inf(1), math.Inf(-1)} {
		b := calloutTestBuilder(t.Context(), t)
		b.Table([]string{"Header"}, nil, []float64{width})
		if _, err := b.Build(); err == nil {
			t.Errorf("非法列宽未返回错误: %v", width)
		}
		if len(b.Document.Blocks) != 0 {
			t.Errorf("非法列宽仍添加了表格: %v", width)
		}
	}
}

func TestTableRetainsColumnWidthsUsedForTextPreparation(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	widths := []float64{30, Width - 30}
	b.Table([]string{"Path", "Count"}, [][]flow.TableCell{{
		{Text: strings.Repeat("W", 60)}, {Text: "1"},
	}}, widths)
	// 调用方复用切片，不应改变已经按 30mm 列宽准备的文字与布局。
	widths[0], widths[1] = 5, Width-5
	if _, err := b.Build(); err != nil {
		t.Fatalf("复用列宽切片改变了已添加表格: %v", err)
	}
}

func TestTableRetainsFontSizeUsedForTextPreparation(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	style := flow.TextStyle{Size: 8}
	b.Table([]string{"Path"}, [][]flow.TableCell{{{
		Text: strings.Repeat("W", 60), Style: &style,
	}}}, []float64{30})
	style.Size = 40
	if _, err := b.Build(); err != nil {
		t.Fatalf("复用文字样式改变了已添加表格: %v", err)
	}
}

func TestTableRetainsRunsAndNestedStyles(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	color := Red
	border := &flow.TableBorder{Width: 0.2, Color: &color}
	cell := flow.TableCell{
		Runs:  []flow.Run{{Text: "original"}},
		Style: &flow.TextStyle{Color: &color},
		Appearance: &flow.CellStyle{Fill: &color, Padding: &flow.Margins{Left: 2},
			Borders: &flow.CellBorders{Left: border}},
	}
	b.Table([]string{"Name"}, [][]flow.TableCell{{cell}}, []float64{50})
	color = Blue
	border.Width = 4
	cell.Runs[0].Text = "changed"
	cell.Appearance.Padding.Left = 30
	cell.Appearance.Borders.Left = nil
	if _, err := b.Build(); err != nil {
		t.Fatal(err)
	}
	got := b.Document.Blocks[0].Table.Grid[1][0]
	a := got.Appearance
	if got.Runs[0].Text != "original" || got.Style.Color.R != Red.R || a.Fill.R != Red.R || a.Padding.Left != 2 ||
		a.Borders.Left == nil || a.Borders.Left.Width != 0.2 || a.Borders.Left.Color.R != Red.R {
		t.Fatal("复用单元格入参改变了已添加表格")
	}
}

func TestTableRejectsInvalidOptionsBeforeAddingBlocks(t *testing.T) {
	for _, options := range [][]TableOptions{
		{{}, {}},
		{{ColumnAlign: []string{"left", "right"}}},
		{{ColumnAlign: []string{"invalid"}}},
	} {
		b := calloutTestBuilder(t.Context(), t)
		b.Table([]string{"Name"}, nil, []float64{50}, options...)
		if _, err := b.Build(); err == nil || len(b.Document.Blocks) != 0 {
			t.Errorf("未拒绝非法选项：%+v", options)
		}
	}
}

func TestTableWrapsLongTextWithinCustomPadding(t *testing.T) {
	for _, padding := range []float64{8, 15} {
		b := calloutTestBuilder(t.Context(), t)
		cell := flow.TableCell{Text: strings.Repeat("W", 30), Appearance: &flow.CellStyle{
			Padding: &flow.Margins{Left: padding, Right: padding},
		}}
		b.Table([]string{"Name"}, [][]flow.TableCell{{cell}}, []float64{30})
		_, err := b.Build()
		if padding == 15 && !errors.Is(err, errTableColumnWidth) || padding == 8 && err != nil {
			t.Errorf("内边距 %g：%v", padding, err)
		}
	}
}
