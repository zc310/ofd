package report

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestLabelLastResolvesForwardReferencesAfterPageRestart(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.RichParagraph([]flow.Run{{TitleRef: "chapter"}, {Text: " / "}, {CaptionRef: "tasks"}, {Text: " / "}, {PageRef: "tasks"}})
	b.StartBody(BodyOptions{StartPageNumber: 7})
	b.Heading(1, "Details", nil)
	b.LabelLast("chapter")
	b.PageBreak()
	b.Table([]string{"ID"}, nil, []float64{40}, TableOptions{Caption: "Tasks", Numbered: true, CaptionPrefix: "Table"})
	b.LabelLast("tasks")
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]int{}
	for _, item := range doc.Pages[0].Items {
		v, ok := item.(creator.Text)
		if !ok {
			continue
		}
		var text strings.Builder
		text.WriteString(v.Value)
		for _, code := range v.TextCodes {
			text.WriteString(code.Value)
		}
		for _, action := range v.Actions {
			if action.Goto != nil {
				links[text.String()] = action.Goto.Page
			}
		}
	}
	if links["Details"] != 1 || links["Table 1"] != 2 || links["8"] != 2 {
		t.Fatalf("引用文字或跳转页错误：%v", links)
	}
}

func TestLabelLastRejectsMissingBlockOrOverwrite(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.LabelLast("missing")
	if _, err := b.Build(); !errors.Is(err, errLabel) {
		t.Fatalf("无内容时返回 %v", err)
	}
	b = calloutTestBuilder(t.Context(), t)
	b.Heading(1, "Details", nil)
	b.LabelLast("first")
	b.LabelLast("second")
	if _, err := b.Build(); !errors.Is(err, errLabel) || b.Document.Blocks[0].ID != "first" {
		t.Fatalf("已有 ID 未受保护：%v", err)
	}
}

func TestStartBodyRestartsLabelsButKeepsPhysicalLinks(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	o := &b.Document.Options
	o.Header, o.Footer = "Regular", "{section_page}/{section_pages}"
	o.HeaderAlign, o.FooterAlign = "right", "left"
	o.HeaderLine, o.FooterLine = true, true
	b.Cover(Cover{Title: "Cover"})
	b.TOC(flow.TOC{Title: "Contents"})
	empty := ""
	b.StartBody(BodyOptions{StartPageNumber: 1, FirstPageHeader: &empty})
	empty = "Changed"
	b.Heading(1, "First", nil)
	b.PageBreak()
	b.Heading(1, "Second", nil)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 4 {
		t.Fatalf("实际页数：%d", len(doc.Pages))
	}
	links := map[string]int{}
	for i, page := range doc.Pages {
		lines := 0
		var values strings.Builder
		for _, item := range page.Items {
			switch v := item.(type) {
			case creator.Path:
				if v.Height == 0.2 && v.Width == b.ContentWidth() {
					lines++
				}
			case creator.Text:
				var itemText strings.Builder
				itemText.WriteString(v.Value)
				for _, code := range v.TextCodes {
					itemText.WriteString(code.Value)
				}
				value := itemText.String()
				values.WriteString(value)
				if i == 1 && len(v.Actions) > 0 && v.Actions[0].Goto != nil {
					links[value] = v.Actions[0].Goto.Page
				}
				if value == "Regular" && v.X+v.Width < 191.99 || value == "2/2" && v.X != 18 {
					t.Fatalf("页眉页脚对齐异常：%s，X=%g", value, v.X)
				}
			}
		}
		if lines != []int{0, 2, 1, 2}[i] || !strings.Contains(values.String(), []string{"Cover", "1/1", "1/2", "2/2"}[i]) {
			t.Fatalf("第 %d 页有 %d 条分隔线，内容 %q", i+1, lines, values.String())
		}
	}
	if !reflect.DeepEqual(links, map[string]int{"First": 2, "1": 2, "Second": 3, "2": 3}) {
		t.Fatalf("目录编号或实际跳转错误：%v", links)
	}
}

func TestStartBodyRejectsInvalidPageNumberAndMultilineOverrides(t *testing.T) {
	bad := "a\nb"
	for _, o := range []BodyOptions{{StartPageNumber: -1}, {FirstPageHeader: &bad}, {FirstPageFooter: &bad}} {
		b := calloutTestBuilder(t.Context(), t)
		b.StartBody(o)
		if _, err := b.Build(); !errors.Is(err, errPageSetup) || len(b.Document.Blocks) != 0 {
			t.Fatalf("无效正文配置未被拒绝：%v", err)
		}
	}
}

func TestTOCLinksMatchFinalPagesAndRespectDepth(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.TOC(flow.TOC{Title: "Contents", MaxLevel: 1})
	b.PageBreak()
	b.Heading(1, "First", nil)
	b.Heading(2, "Nested", nil)
	b.Paragraph("Body", nil)
	b.PageBreak()
	b.Heading(1, "Last", nil)
	b.Paragraph("End", nil)
	b.PageBreak()
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 3 || len(doc.Outlines) != 2 {
		t.Fatalf("页数或顶层大纲异常：%d 页，%d 条", len(doc.Pages), len(doc.Outlines))
	}
	links := make(map[string]int)
	for _, item := range doc.Pages[0].Items {
		text, ok := item.(creator.Text)
		if !ok || len(text.Actions) == 0 || text.Actions[0].Goto == nil {
			continue
		}
		var value strings.Builder
		value.WriteString(text.Value)
		for _, code := range text.TextCodes {
			value.WriteString(code.Value)
		}
		links[value.String()] = text.Actions[0].Goto.Page
	}
	want := map[string]int{"First": 1, "2": 1, "Last": 2, "3": 2}
	if !reflect.DeepEqual(links, want) {
		t.Fatalf("目录跳转错误：%v，期望 %v", links, want)
	}
}

func TestDividerUsesContentWidthAndPageBreakSkipsTrailingBlankPage(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Width = 136
	b.Paragraph("Before", nil)
	b.Divider()
	b.Paragraph("After", nil)
	b.PageBreak()
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 1 {
		t.Fatalf("末尾生成了空白页：%d", len(doc.Pages))
	}
	for _, item := range doc.Pages[0].Items {
		if line, ok := item.(creator.Path); ok && line.Fill && line.X == 18 && line.Width == 100 && line.Height == 0.3 {
			return
		}
	}
	t.Fatal("未找到与版心等宽的矢量分隔线")
}

func TestTOCRejectsMissingEntriesAndPreservesFirstError(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.TOC()
	b.Paragraph("No headings", nil)
	if _, err := b.Build(); err == nil {
		t.Fatal("缺少目录条目时应报错")
	}
	b = calloutTestBuilder(t.Context(), t)
	b.TOC(flow.TOC{}, flow.TOC{})
	b.PageBreak()
	b.Divider()
	b.TOC()
	if _, err := b.Build(); !errors.Is(err, errTOCOptions) || len(b.Document.Blocks) != 0 {
		t.Fatalf("未保留首个错误或仍追加了内容：%v", err)
	}
}
