# 通用 OFD/PDF 报告

`github.com/zc310/ofd/pkg/report` 可由外部 Go 项目直接导入，用于生成业务报告。
分析器和校验器的 OFD/PDF 报告也复用本包，默认采用 `pkg/creator/flow` 的 Fluent 2 主题，
包含 A4 分页、18mm 页边距、章节大纲、重复表头和「第 N 页 / 共 M 页」页脚。
正文和表格为 10.5pt，一级标题为 24pt，采用中性文字颜色及浅灰表头；状态提示保留语义配色。

```go
package reports

import (
    "context"
    "io"

    "github.com/zc310/ofd/pkg/creator"
    "github.com/zc310/ofd/pkg/creator/flow"
    "github.com/zc310/ofd/pkg/report"
)

func WriteSummary(ctx context.Context, w io.Writer, fontPath string) error {
    b, err := report.New(ctx, creator.Document{
        ID: "business-report", Title: "业务汇总报告", Creator: "my-app",
    }, fontPath, report.Options{Theme: "fluent2"})
    if err != nil {
        return err
    }
    b.Heading(1, "业务汇总报告", nil)
    b.Paragraph("本月业务处理情况。", nil)
    b.Callout("success", "处理完成", "所有任务已完成。")
    b.Table(
        []string{"项目", "数量"},
        [][]flow.TableCell{{{Text: "已完成"}, {Text: "128"}}},
        []float64{120, 54},
        report.TableOptions{SplitRows: true},
    )
    doc, err := b.Build()
    if err != nil {
        return err
    }
    return report.WritePDF(ctx, w, doc)
}
```

改用 `report.WriteOFD(ctx, w, doc)` 即可输出 OFD。同一份 `doc` 可分别输出两种格式，
无需重复排版。PDF 由内存中的 OFD 转换，保留可搜索文字与矢量内容，不需要外部转换程序。
输出接受任意 `io.Writer`，如文件、`bytes.Buffer` 或 HTTP 响应；写入器由调用方关闭。
取消或失败时丢弃部分输出；取消错误可通过 `errors.Is(err, context.Canceled)` 等判断。

`New` 和 `NewWithFonts` 均可在最后传入一组 `report.Options{Theme: "material"}`。
省略选项或 `Theme` 为空时使用 `fluent2`；主题名称忽略大小写和首尾空白，未知名称在加载字体前返回错误。
支持 `fluent2`、`material`、`material2`、`material3`、`carbon` 和 `bootstrap5`，
各主题的字号、间距和配色见 [flow 主题说明](../creator/flow/README.md#主题选择)。
`material2` 的大标题适合封面和章节页，诊断密集的报告建议使用 `fluent2`。
`ThemeByName(name)` 可提前验证主题名称并取得对应的 `flow.Theme`。

`fontPath` 支持中文 TTF、OTF 和 TTC；为空时查找中文系统字体，找不到则返回错误。
字体按实际使用字形子集化嵌入；标题和表头优先使用同族实际粗体，不可用时沿用常规字体。
缺字、控制字符和非法 XML 字符转义为可见文本，过长的不可断片段自动换行。
`LoadFont` 和 `Font.PrepareText` 也可用于独立的文字准备。
`PrepareText(ctx, text, size, width)` 的字号以磅计、宽度以毫米计，均须为有限正数；
空上下文、未初始化字体及非法尺寸返回错误，空文字也检查上下文取消。

## 内存字体与批量生成

`LoadFonts(fontPath)` 一次加载常规字体和可用的同族粗体，返回可复用的 `*report.Fonts`。
`NewWithFonts(ctx, metadata, fonts, report.Options{Theme: "fluent2"})` 每次创建独立的报告，
不再读取文件、查找系统字体或解析字体快照；最后的选项可以省略。
原有 `New` 内部也使用这两个入口。

通过 `ParseFonts(regularData, boldData)` 可直接使用内存中的中文 TTF、OTF 或 TTC，
适合 `go:embed`、数据库或下载资源。输入字节会复制，调用方之后可以复用或释放原始切片。
粗体数据为 `nil` 时标题沿用常规字体；显式粗体须为同族实际粗体，不会自动查找系统字体。
TTC 自动提取匹配的中文字体面；常规和粗体位于同一 TTC 时可将该数据同时传给两个参数。

```go
package reports

import (
    "context"
    _ "embed"

    "github.com/zc310/ofd/pkg/creator"
    "github.com/zc310/ofd/pkg/report"
)

//go:embed fonts/cjk.ttf
var regularData []byte

// 应用启动时调用一次，处理错误后保留字体集。
func LoadReportFonts() (*report.Fonts, error) {
    return report.ParseFonts(regularData, nil)
}

// 每份报告创建独立的 Builder，再调用 Heading、Table、Build 和 WritePDF 等入口。
func NewReport(ctx context.Context, fonts *report.Fonts) (*report.Builder, error) {
    return report.NewWithFonts(ctx, creator.Document{Title: "业务报告"}, fonts)
}
```

`Fonts` 不持有文件句柄，无需关闭，也不使用全局缓存。可在多个 goroutine 中共享字体集，
但每个 goroutine 应创建独立的 `Builder`；不要修改底层 flow 模型或生成模型中的共享字体数据。
复用省去报告初始化阶段的字体加载和解析，`Build` 和输出阶段仍按 flow/creator 的流程完成排版及字体子集化。

## 布局与错误处理

`Heading`、`Paragraph` 的颜色参数为 `nil` 时沿用主题，可传入 `&report.Red` 等配色。
通过 `Block` 指定文字块样式时，类型使用 `flow.KindParagraph`、`flow.KindHeading` 等常量。
`Callout` 支持 `info`、`success`、`warning` 和 `danger`。
`Tree(report.TreeNode{Text: "根节点", Children: ...})` 添加细虚线矢量树枝与可搜索节点文字，
不需要字体覆盖 `├─└│`。树形区域使用带内边距的浅灰圆角背景，跨页时每段单独绘制完整背景。
节点文字自动换行，树枝逐行延续并随内容分页；
深层树会缩小缩进，至少保留半个版心显示文字。
`TreeNode.Detail` 可提供名称后的小号灰色补充文字，字号为正文的 85%，与名称保持同一基线；
括号等分隔符由调用方提供，空间不足时另起一行，长补充文字自动换行。
表格列宽以毫米计，每列须大于两侧内边距之和（3mm），总宽不能超过 `report.Width`（174mm）；
`TableOptions` 支持长行跨页和按列对齐。列宽和单元格文字样式在添加时复制，
调用方之后复用列宽切片或修改样式字号，不影响已准备的文字与布局。
内容添加阶段的首次错误由 `Build` 统一返回，后续内容不会覆盖该错误。
`Builder` 用于顺序构建，不支持并发添加内容。`Builder.Document` 可访问底层 flow 模型；
需要自定义页面尺寸、字体集合或复杂布局时可直接使用 [`pkg/creator/flow`](../creator/flow/README.md)。

已有分析、校验结果可直接使用专用入口：

| 报告 | OFD/PDF 接口 |
|---|---|
| 分析结果 `analyzer.Report` | `analyzer.RenderOFD(w, result, options)`、`analyzer.RenderPDF(w, result, options)` |
| 校验结果 `validator.Report` | `validatorreport.RenderOFD(ctx, w, result, options)`、`validatorreport.RenderPDF(ctx, w, result, options)`，其中 `validatorreport` 导入路径为 `github.com/zc310/ofd/pkg/validator/report` |

分析报告的 `analyzer.DocumentOptions`（含别名 `PDFOptions`）和校验报告的
`validatorreport.Options` 都可设置 `Theme: "material"`；空值仍使用 Fluent 2。
命令行对应 `ofd-analyzer --theme material -o report.pdf input.ofd` 和
`ofd-validator --theme material -o report.pdf input.ofd`，`--theme` 仅适用于 OFD/PDF 报告。

需传递上下文并复用分析报告分页结果时，调用 `analyzer.BuildReport(ctx, result, options)`，
再用本包 `WriteOFD`/`WritePDF` 写出。校验报告对应 `validatorreport.Build`。
完整示例见 [examples_test.go](examples_test.go) 和[校验报告指南](../validator/report/README.md)。
