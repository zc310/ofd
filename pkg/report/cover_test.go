package report

import (
	"errors"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestCoverRestoresPageFurnitureAndPreservesTOCTargets(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Metadata.Title = "Monthly"
	b.Document.Options.Header = "Internal"
	b.Document.Options.Footer = "Page {page}/{pages}"
	logo := ReportTestPNG(t)
	b.Cover(Cover{Logo: logo, Subtitle: "Overview", Author: "Team", Date: "2026"})
	clear(logo)
	b.TOC(flow.TOC{Title: "Contents"})
	b.PageBreak()
	b.Heading(1, "Results", nil)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 3 || len(doc.Outlines) != 1 {
		t.Fatalf("分页或大纲错误：%d 页、%d 条", len(doc.Pages), len(doc.Outlines))
	}
	var text [3]strings.Builder
	var image, link bool
	for i, page := range doc.Pages {
		for _, item := range page.Items {
			switch v := item.(type) {
			case creator.Image:
				image = i == 0 && v.Width == 2*v.Height
			case creator.Text:
				text[i].WriteString(v.Value)
				for _, c := range v.TextCodes {
					text[i].WriteString(c.Value)
				}
				for _, action := range v.Actions {
					if i == 1 && action.Goto != nil && action.Goto.Page == 2 {
						link = true
					}
				}
			}
		}
	}
	if !image || !link || text[0].String() != "MonthlyOverviewTeam2026" ||
		strings.Contains(text[1].String(), "Monthly") || !strings.Contains(text[1].String(), "Page 2/3") ||
		!strings.Contains(text[2].String(), "Internal") {
		t.Fatalf("图片=%v，跳转=%v，分页文字：%q / %q / %q", image, link, text[0].String(), text[1].String(), text[2].String())
	}
}

func TestCoverOnlyAndInvalidPosition(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Cover(Cover{Title: "Title"})
	doc, err := b.Build()
	if err != nil || len(doc.Pages) != 1 {
		t.Fatalf("单独封面应仅有一页：%v", err)
	}
	b.Cover(Cover{Title: "Duplicate"})
	if _, err := b.Build(); !errors.Is(err, errCoverPosition) {
		t.Fatalf("重复封面：%v", err)
	}
	b = calloutTestBuilder(t.Context(), t)
	b.Cover(Cover{Title: "  "})
	if _, err := b.Build(); !errors.Is(err, errCoverTitle) {
		t.Fatalf("空标题：%v", err)
	}
}
