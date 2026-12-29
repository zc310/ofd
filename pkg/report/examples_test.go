package report_test

import (
	"context"
	"io"
	"log"
	"os"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"github.com/zc310/ofd/pkg/report"
)

// 使用外部包演示完整调用链；运行时需提供中文字体。
//
//nolint:testableexamples // 示例需要调用方提供中文字体路径，仅编译检查。
func ExampleNew() {
	ctx := context.Background()
	b, err := report.New(ctx, creator.Document{ID: "summary", Title: "业务报告"}, "/path/to/cjk-font.ttf", report.Options{
		Theme: "material", Landscape: true, Header: "业务报告", Footer: "{section_page} / {section_pages}",
		HeaderAlign: "right", HeaderLine: true, FooterLine: true,
		Palette: report.Palette{Success: &creator.Color{R: 0, G: 112, B: 92}},
		Margins: &flow.Margins{Top: 18, Bottom: 18, Left: 20, Right: 20},
	})
	if err != nil {
		log.Fatal(err)
	}
	b.Cover(report.Cover{Subtitle: "月度处理汇总", Author: "运营部", Date: "2026 年 12 月"})
	b.TOC()
	b.TOC(flow.TOC{Title: "表目录", Source: "tables"})
	empty := ""
	b.StartBody(report.BodyOptions{StartPageNumber: 1, FirstPageHeader: &empty})
	b.KeepTogether(func() {
		b.Heading(1, "业务报告", nil)
		b.KeyValues([]report.Field{
			{Label: "部门", Value: "运营部"},
			{Label: "统计周期", Value: "本月"},
		})
		b.Metrics([]report.Metric{
			{Label: "任务总数", Value: "128"},
			{Label: "完成率", Value: "100%", Variant: "success"},
		})
	})
	b.Divider()
	b.Heading(2, "处理明细", nil)
	b.Footnote(flow.Footnote{ID: "source", Text: "统计数据来自月末归档记录。"})
	b.RichParagraph([]flow.Run{{Text: "本月任务"}, {Text: "全部完成", Bold: true}, {Footnote: "source"}, {Text: "，详见"}, {CaptionRef: "tasks"}})
	b.BulletList([]string{"数据完整", "检查通过"})
	b.NumberedList([]string{"导出结果", "归档报告"})
	b.Callout("success", "处理完成", "所有任务已完成。")
	b.Table([]string{"部门", "任务", "数量"}, [][]flow.TableCell{
		{{Text: "运营部", RowSpan: 2}, {Text: "核对"}, {Text: "120"}},
		{{Text: "归档"}, {Text: "8"}},
	}, nil, report.TableOptions{
		Caption: "部门任务统计", Numbered: true, RepeatCaption: true,
		AutoWidth: true, ColumnAlign: []string{"left", "center", "right"},
		Striped:  true,
		TotalRow: []flow.TableCell{{Text: "合计", ColSpan: 2}, {Text: "128"}},
	})
	b.LabelLast("tasks")
	doc, err := b.Build()
	if err != nil {
		log.Fatal(err)
	}
	// 替换为文件、内存缓冲区或 HTTP 响应即可接收产物。
	if err := report.WriteOFD(ctx, io.Discard, doc); err != nil {
		log.Fatal(err)
	}
	if err := report.WritePDF(ctx, io.Discard, doc); err != nil {
		log.Fatal(err)
	}
}

// 编号图片可在图目录中自动获得页码和跳转链接。
//
//nolint:testableexamples // 示例需要调用方提供中文字体与图片文件，仅编译检查。
func ExampleBuilder_Image() {
	data, err := os.ReadFile("overview.png")
	if err != nil {
		log.Fatal(err)
	}
	b, err := report.New(context.Background(), creator.Document{ID: "figures"}, "")
	if err != nil {
		log.Fatal(err)
	}
	b.TOC(flow.TOC{Title: "图目录", Source: "figures"})
	b.PageBreak()
	b.Image(flow.Image{Data: data, Width: 120, Height: 80, Caption: "流程概览", Numbered: true})
	if _, err := b.Build(); err != nil {
		log.Fatal(err)
	}
}

// 使用一次解析的字体创建多份独立报告，数据也可以来自 go:embed。
//
//nolint:testableexamples // 示例需要调用方提供中文字体文件，仅编译检查。
func ExampleParseFonts() {
	data, err := os.ReadFile("/path/to/cjk-font.ttf")
	if err != nil {
		log.Fatal(err)
	}
	fonts, err := report.ParseFonts(data, nil)
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	for _, title := range []string{"月度报告", "年度报告"} {
		b, err := report.NewWithFonts(ctx, creator.Document{Title: title}, fonts, report.Options{Theme: "fluent2"})
		if err != nil {
			log.Fatal(err)
		}
		b.Heading(1, title, nil)
		b.Table([]string{"项目", "数量"}, [][]flow.TableCell{{{Text: "已完成"}, {Text: "128"}}},
			nil, report.TableOptions{ColumnWeights: []float64{3, 1}})
		doc, err := b.Build()
		if err != nil {
			log.Fatal(err)
		}
		if err := report.WritePDF(ctx, io.Discard, doc); err != nil {
			log.Fatal(err)
		}
	}
}
