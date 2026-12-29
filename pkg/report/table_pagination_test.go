package report

import (
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator/flow"
)

func TestSplitRowsKeepsDiagnosticIDWithItsDetails(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 100
	b.Table([]string{"ID", "Details"}, [][]flow.TableCell{
		{{Text: "One"}, {Text: "A\nB\nC\nD\nE"}},
		{{Text: "Two"}, {Text: "Start\nF\nG\nH\nEnd"}},
	}, []float64{30, 80}, TableOptions{SplitRows: true})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) != 2 || !strings.Contains(reportPageText(doc.Pages[1]), "TwoStartFGHEnd") {
		t.Fatalf("明细序号和说明未一起换页：%q", reportPageText(doc.Pages[0]))
	}
}

func TestTotalRowAllowsOversizedDetailToContinue(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 100
	b.Table([]string{"Header"}, [][]flow.TableCell{{{Text: strings.Repeat("W", 800)}}}, []float64{80},
		TableOptions{SplitRows: true, TotalRow: []flow.TableCell{{Text: "Total"}}})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) < 2 {
		t.Fatal("超高明细未跨页")
	}
	b.Document.Blocks[0].Table.KeepLastRows = false
	plain, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc.Pages, plain.Pages) {
		t.Fatal("无法同页时应保持原分页结果")
	}
}

func TestTotalRowMovesLastDetailWithRepeatedHeader(t *testing.T) {
	for _, split := range []bool{false, true} {
		b := calloutTestBuilder(t.Context(), t)
		b.Table([]string{"Header"}, [][]flow.TableCell{
			{{Text: "First"}}, {{Text: "Middle"}}, {{Text: "Last"}},
		}, []float64{80}, TableOptions{
			SplitRows: split, Caption: "Data", RepeatCaption: true, ContinuationSuffix: "continued",
			TotalRow: []flow.TableCell{{Text: "Total"}},
		})
		table := b.Document.Blocks[0].Table
		if !table.KeepLastRows {
			t.Fatal("合计行没有启用末行同页")
		}
		// 先找出关闭同页约束时恰好只有合计行落在续页的纸张高度。
		build := func() string {
			t.Helper()
			doc, err := b.Build()
			if err != nil {
				t.Fatal(err)
			}
			return reportPageText(doc.Pages[len(doc.Pages)-1])
		}
		table.KeepLastRows = false
		for h := 130; h >= 60; h-- {
			b.Document.Options.PageSize.Height = float64(h)
			if !strings.Contains(build(), "Last") {
				break
			}
		}
		if text := build(); !strings.Contains(text, "Total") || strings.Contains(text, "Last") {
			t.Fatalf("未构造出合计单独落页的场景：%s", text)
		}
		table.KeepLastRows = true
		text := build()
		for _, want := range []string{"continued", "Header", "Last", "Total"} {
			if strings.Count(text, want) != 1 {
				t.Fatalf("SplitRows=%v：续页内容错误：%s", split, text)
			}
		}
	}
}
