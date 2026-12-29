package report_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"github.com/zc310/ofd/pkg/report"
	"github.com/zc310/ofd/pkg/validator"
)

// 外部调用方只导入公开包，即可复用同一排版结果输出标准 OFD 和 PDF。
func TestPublicBuilderWritesOFDAndPDF(t *testing.T) {
	fontPath := os.Getenv("OFD_REPORT_TEST_FONT")
	if fontPath == "" {
		fontPath = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
	}
	if _, err := os.Stat(fontPath); errors.Is(err, os.ErrNotExist) {
		t.Skipf("本地中文字体不存在: %s", fontPath)
	} else if err != nil {
		t.Fatal(err)
	}
	t.Run("文件字体", func(t *testing.T) {
		b, err := report.New(t.Context(), creator.Document{ID: "business-report", Title: "业务报告"}, fontPath, report.Options{Theme: "material"})
		if err != nil {
			t.Fatal(err)
		}
		checkPublicReportOutputs(t, b)
	})
	t.Run("内存字体", func(t *testing.T) {
		data, err := os.ReadFile(fontPath)
		if err != nil {
			t.Fatal(err)
		}
		fonts, err := report.ParseFonts(data, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, theme := range []string{"fluent2", "material", "material2", "material3", "carbon", "bootstrap5"} {
			t.Run(theme, func(t *testing.T) {
				b, err := report.NewWithFonts(t.Context(), creator.Document{ID: "business-report", Title: "业务报告"}, fonts, report.Options{Theme: theme})
				if err != nil {
					t.Fatal(err)
				}
				checkPublicReportOutputs(t, b)
			})
		}
	})
}

func checkPublicReportOutputs(t *testing.T, b *report.Builder) {
	t.Helper()
	b.Cover(report.Cover{Title: "业务报告", Subtitle: "月度汇总", Logo: report.ReportTestPNG(t)})
	b.TOC()
	b.TOC(flow.TOC{Title: "表目录", Source: "tables"})
	b.PageBreak()
	b.Heading(1, "业务报告", nil)
	b.Paragraph("报告正文", nil)
	b.KeyValues([]report.Field{{Label: "文件", Value: "示例.ofd"}, {Label: "页数", Value: "12"}})
	b.Metrics([]report.Metric{{Label: "检查总数", Value: "128"}, {Label: "通过", Value: "128", Variant: "success"}})
	b.Divider()
	b.RichParagraph([]flow.Run{{Text: "详情："}, {Text: "检查结果", Bold: true, Href: "https://example.org/report"}})
	b.BulletList([]string{"已检查附件"})
	b.NumberedList([]string{"核对数据", "归档"})
	b.Callout("success", "处理完成", "所有任务已完成。")
	b.Image(flow.Image{Data: report.ReportTestPNG(t), Width: 40, Caption: "处理结果", Numbered: true})
	b.Table([]string{"项目", "数量"}, [][]flow.TableCell{{{Text: "已完成"}, {Text: "128"}}},
		[]float64{120, 54}, report.TableOptions{SplitRows: true})
	b.Table([]string{"部门", "状态", "数量"}, [][]flow.TableCell{
		{{Text: "运营部", RowSpan: 2}, {Text: "通过"}, {Text: "120"}},
		{{Text: "复核"}, {Text: "8"}},
	}, nil, report.TableOptions{
		Caption: "部门处理统计", Numbered: true, RepeatCaption: true,
		AutoWidth: true, StripeFill: &creator.Color{R: 245, G: 247, B: 250},
		TotalRow: []flow.TableCell{{Text: "合计", ColSpan: 2}, {Text: "128"}},
	})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	var ofd, pdf bytes.Buffer
	if err := report.WriteOFD(t.Context(), &ofd, doc); err != nil {
		t.Fatal(err)
	}
	v, err := validator.New(validator.WithMode(validator.ModeStrict))
	if err != nil {
		t.Fatal(err)
	}
	checked := v.ValidateReader(t.Context(), bytes.NewReader(ofd.Bytes()), "business-report.ofd")
	if checked.HasErrors() || checked.HasWarnings() {
		t.Fatalf("公开接口生成的报告严格校验失败: %+v", checked.Issues)
	}
	if err := report.WritePDF(t.Context(), &pdf, doc); err != nil {
		t.Fatal(err)
	}
	parsed, err := api.ReadAndValidate(t.Context(), bytes.NewReader(pdf.Bytes()), model.NewStatelessConfiguration())
	if err != nil {
		t.Fatal(err)
	}
	if parsed.PageCount != len(doc.Pages) || parsed.PageCount == 0 {
		t.Fatalf("报告页数不一致: OFD=%d PDF=%d", len(doc.Pages), parsed.PageCount)
	}
}

func TestPublicReportPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := report.New(ctx, creator.Document{}, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("创建报告丢失取消错误: %v", err)
	}
	for _, write := range []func(context.Context, io.Writer, *creator.Document) error{report.WriteOFD, report.WritePDF} {
		if err := write(ctx, io.Discard, &creator.Document{}); !errors.Is(err, context.Canceled) {
			t.Fatalf("写出报告丢失取消错误: %v", err)
		}
	}
}
