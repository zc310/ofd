package report

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/flow"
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
