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
	b, err := report.New(ctx, creator.Document{ID: "summary", Title: "业务报告"}, "/path/to/cjk-font.ttf", report.Options{Theme: "material"})
	if err != nil {
		log.Fatal(err)
	}
	b.Heading(1, "业务报告", nil)
	b.Paragraph("本月业务处理情况。", nil)
	b.Callout("success", "处理完成", "所有任务已完成。")
	b.Table([]string{"项目", "数量"}, [][]flow.TableCell{{{Text: "已完成"}, {Text: "128"}}},
		[]float64{120, 54}, report.TableOptions{SplitRows: true})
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
		doc, err := b.Build()
		if err != nil {
			log.Fatal(err)
		}
		if err := report.WritePDF(ctx, io.Discard, doc); err != nil {
			log.Fatal(err)
		}
	}
}
