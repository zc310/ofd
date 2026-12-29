package report

import (
	"errors"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font/gofont/goregular"
)

func TestTableCaptionRepeatsWithoutDuplicatingTOCEntries(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewWithFonts(t.Context(), creator.Document{ID: "captions"}, fonts, Options{
		PageSize: creator.PageSize{Width: 140, Height: 110}, HideFooter: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b.TOC(flow.TOC{Title: "Tables", Source: "tables"})
	b.PageBreak()
	b.Table([]string{"ID"}, [][]flow.TableCell{{{Text: strings.Repeat("W", 750)}}}, nil,
		TableOptions{AutoWidth: true, SplitRows: true, Caption: "Data", Numbered: true, RepeatCaption: true})
	b.PageBreak()
	b.Table([]string{"ID"}, nil, nil, TableOptions{AutoWidth: true, Caption: "Note"})
	b.Table([]string{"ID"}, nil, nil, TableOptions{AutoWidth: true, Caption: "End", Numbered: true, CaptionPrefix: "附表"})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) < 4 {
		t.Fatal("未覆盖续表")
	}
	targets := map[int]bool{}
	for i, page := range doc.Pages {
		var text strings.Builder
		for _, item := range page.Items {
			v, ok := item.(creator.Text)
			if !ok {
				continue
			}
			text.WriteString(v.Value)
			for _, code := range v.TextCodes {
				text.WriteString(code.Value)
			}
			if i == 0 {
				for _, action := range v.Actions {
					if action.Goto != nil {
						targets[action.Goto.Page] = true
					}
				}
			}
		}
		s := strings.ReplaceAll(text.String(), " ", "")
		switch i {
		case 0:
			if strings.Count(s, "表1Data") != 1 || !strings.Contains(s, "附表2End") || strings.Contains(s, "Note") || strings.Contains(s, "续") {
				t.Fatalf("表目录条目错误：%q", s)
			}
		case 1:
			if !strings.HasPrefix(s, "表1DataID") {
				t.Fatalf("表题或表头错误：%q", s)
			}
		case len(doc.Pages) - 1:
			if !strings.Contains(s, "Note") || !strings.Contains(s, "附表2End") {
				t.Fatalf("末页表题错误：%q", s)
			}
		default:
			if !strings.HasPrefix(s, "表1Data（续）ID") {
				t.Fatalf("第 %d 页未重复表题和表头：%q", i+1, s)
			}
		}
	}
	if len(targets) != 2 || !targets[1] || !targets[len(doc.Pages)-1] {
		t.Fatalf("表目录未指向各表首页：%v", targets)
	}
}

func TestTableCaptionRejectsConflictingOptions(t *testing.T) {
	for _, opts := range []TableOptions{{CaptionPrefix: "T"}, {RepeatCaption: true}, {ContinuationSuffix: "cont."}} {
		b := calloutTestBuilder(t.Context(), t)
		b.Table([]string{"ID"}, nil, []float64{40}, opts)
		if _, err := b.Build(); !errors.Is(err, errTableCaption) || len(b.Document.Blocks) != 0 {
			t.Fatalf("未拒绝冲突选项：%+v，错误 %v", opts, err)
		}
	}
}
