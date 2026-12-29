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
报告默认启用 `flow.WrapAnywhere`，正文、列表、提示框和表格在排版时按实际可用宽度断行，
不会为适配列宽而改写输入文字。需要保持某个单元格的长编号完整时，可在其
`flow.TextStyle` 上设置 `OverflowWrap: flow.WrapNormal`，宽度不足时 `Build` 返回错误。
`LoadFont` 和 `Font.PrepareText` 也可用于独立的文字准备。
`PrepareText(ctx, text, size, width)` 的字号以磅计、宽度以毫米计，均须为有限正数；
空上下文、未初始化字体及非法尺寸返回错误，空文字也检查上下文取消。

## 页面配置

`New` 和 `NewWithFonts` 共用以下选项。横向 A4 示例：

```go
opts := report.Options{
    Landscape: true,
    Margins: &flow.Margins{Top: 18, Bottom: 18, Left: 20, Right: 20},
    Header: "月度汇总",
    Footer: "第 {page} 页 / 共 {pages} 页",
}
```

- `PageSize` 默认 A4，也可指定 `creator.PageSize{Width: 148, Height: 210}`，单位为毫米。
  `Landscape: true` 仅在宽小于高时交换宽高，页边距按最终方向应用。
- `Margins` 为 `nil` 时四边各 18mm；传入后未填写的边为 0。显示页眉或页脚时，
  对应的上、下边距至少为 8mm。纸张扣除边距后的宽、高都必须大于 0。
- `Header` 默认为空，`Footer` 为空时使用默认中文页码。关闭页脚使用 `HideFooter: true`，
  此时不能填写 `Footer`。两者限单行，支持 `{page}`、`{pages}`、`{physical_page}`、
  `{section_page}` 和 `{section_pages}`；文字放不下时 `Build` 返回错误。
- `b.ContentWidth()` 返回初始版心宽度。上述配置为 257mm，表格可以用
  `[]float64{b.ContentWidth() - 54, 54}` 固定末列，首列占满剩余空间。
  `report.Width` 仍为默认 A4 纵向、左右各 18mm 时的 174mm。

### 正文独立编号和首页设置

```go
opts := report.Options{
    Header: "月度汇总", HeaderAlign: "right", HeaderLine: true,
    Footer: "第 {section_page} 页 / 共 {section_pages} 页", FooterAlign: "center", FooterLine: true,
}
// 使用 opts 创建 b，按需添加封面和目录，再开始正文：
empty := ""
b.StartBody(report.BodyOptions{StartPageNumber: 1, FirstPageHeader: &empty})
b.Heading(1, "处理概览", nil)
```

`HeaderAlign` 和 `FooterAlign` 支持 `left`、`center`、`right`，默认分别靠左、居中。
分隔线默认关闭，仅在对应文字显示时绘制。页眉线需额外预留 2mm 上边距。
`StartBody` 自动换节，无需再调用 `PageBreak`。`FirstPageHeader`、`FirstPageFooter`
仅覆盖该节首页，`nil` 沿用常规设置，指向空串则隐藏文字和分隔线。

`StartPageNumber` 为零时延续编号，正数时重新编号，并让目录和页码引用显示目标节编号。
链接仍跳到实际页面。`{pages}` 始终包含封面和目录。上例的 `{section_page}` 和
`{section_pages}` 分别表示本节页序和总页数，目录节和正文节各自从 1 计数。
若指定其他起始编号，请用 `{page}` 显示该编号，例如 `Footer: "第 {page} 页"`。

## 报告封面

在添加目录、标题或其他内容之前调用一次 `Cover`：

```go
b.Cover(report.Cover{
    Title: "业务报告", Subtitle: "月度处理汇总",
    Author: "运营部", Date: "2026 年 12 月",
    Logo: pngData,
})
b.TOC()
b.PageBreak()
b.Heading(1, "处理概览", nil)
```

`Title` 留空时读取 `creator.Document.Title`，两者都为空时 `Build` 返回错误。
其他字段可省略，日期按传入文字显示。Logo 接受 PNG、JPEG 或 GIF 编码字节，
添加时复制，居中等比缩放。封面标题不进入目录和大纲。

封面独立成节，隐藏页眉页脚，长内容可续页。后续内容自动另起一页并恢复报告的页眉页脚，
无需额外换页。默认页码包含封面；正文希望从 1 开始显示时，可在创建报告时设置
`Footer: "{section_page} / {section_pages}"`，该设置只改变页脚显示，目录仍使用文档页码。

## 组件配色

通过 `Options.Palette` 为单份报告指定颜色，可与任意主题搭配：

```go
opts := report.Options{
    Theme: "carbon",
    Palette: report.Palette{
        Success: &creator.Color{R: 0, G: 112, B: 92},
        StripeFill: &creator.Color{R: 239, G: 248, B: 245},
    },
}
```

`Info`、`Success`、`Warning`、`Danger` 同时控制提示框强调色和相应指标卡的数值及顶边。
`Ink` 控制普通指标值，`Muted` 控制指标标签、树枝和节点补充文字。未指定的颜色沿用默认值。
创建报告时复制颜色，渐变与图案仍作为共享资源。正文和标题沿用主题或调用时指定的颜色。

`TableOptions{Striped: true}` 启用隔行底色，默认浅灰蓝。单表 `StripeFill` 可直接启用并覆盖
报告的 `Palette.StripeFill`，单元格自身的填充色优先。

## 内存字体与批量生成

`LoadFonts(fontPath)` 一次加载常规字体和可用的同族粗体，返回可复用的 `*report.Fonts`。
`NewWithFonts(ctx, metadata, fonts, report.Options{Theme: "fluent2"})` 每次创建独立的报告，
不再读取文件、查找系统字体或解析字体快照；最后的选项可以省略。
原有 `New` 内部也使用这两个入口。

通过 `ParseFonts(regularData, boldData)` 可直接使用内存中的中文 TTF、OTF 或 TTC，
适合 `go:embed`、数据库或下载资源。输入字节会复制，调用方之后可以复用或释放原始切片。
粗体数据为 `nil` 时标题沿用常规字体；显式粗体须为同族实际粗体，不会自动查找系统字体。
未指定字体面索引时，TTC 在首个可用中文字体族中优先选取最接近 400 的常规字重，距离相同时取靠前的字体面。
常规和粗体位于同一 TTC 时可将该数据同时传给两个参数。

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

## 富文本段落与列表

```go
b.RichParagraph([]flow.Run{
    {Text: "检查结果："},
    {Text: "待处理", Strike: true},
    {Text: " 已完成", Bold: true},
    {Text: " 查看详情", Href: "https://example.org/report"},
})
b.BulletList([]string{"字体已嵌入", "附件完整"})
b.NumberedList([]string{"核对数据", "归档文档"})
```

`RichParagraph` 复制输入片段，按片段字体处理缺字和控制字符，再按完整段落断行。
`Table` 的 `flow.TableCell.Runs` 使用相同处理方式，不能与 `Text` 同时填写。
`Href` 设置外部链接，`Link: true` 单独使用时仅设置链接颜色。
默认报告字体集仅加载常规和可用的同族粗体，`Italic` 不合成斜体。
行内代码需要额外的等宽字体，建议通过 `pkg/creator/flow` 配置。

两种列表都按标记宽度预留悬挂缩进，长项可以跨页。
`BulletList` 默认使用圆点，缺字时改用短横线。`NumberedList` 每次从 1 重新编号。
富文本段落与列表传入空切片时均不占空间。

## 图片与图注

```go
b.Image(flow.Image{
    Data: pngData, Width: 120, Height: 80, Align: "center",
    Caption: "业务处理流程", Numbered: true,
})
```

`Data` 接受 PNG、JPEG 或 GIF 的编码字节，添加时复制，调用方之后可复用原切片。
`Width`、`Height` 单位为毫米。省略尺寸时按 96 DPI 推算，指定一边时等比计算另一边。
报告默认使用 `Fit: "contain"`，同时指定两边时等比放入给定区域。
显式 `Fit: "stretch"` 可拉伸到指定宽高，必须同时提供两边尺寸。

图片默认居中，可用 `Align: "left"` 或 `"right"` 调整位置。图注使用主题的图注样式，
与图片整体分页。当前页放不下时移到下一页；超过完整版心时为图注和间距预留空间后缩小图片。
图注本身已占满版心、图片格式或尺寸无效时，`Build` 返回错误。

`Numbered: true` 按文档顺序生成“图 1”“图 2”等编号，未编号的图片不占序号。
`CaptionPrefix` 可自定义前缀，例如“附图”，只能与自动编号一起使用。
可在报告开头调用 `b.TOC(flow.TOC{Title: "图目录", Source: "figures"})` 生成可点击的图目录。

## 目录、分页与分隔线

```go
b.TOC()
b.PageBreak()
b.Heading(1, "检查概览", nil)
b.Paragraph("本次检查覆盖全部页面。", nil)
b.Divider()
b.Heading(2, "检查明细", nil)
```

`TOC()` 在当前位置生成标题为“目录”的可点击目录，默认收录整份报告的一至三级标题。
目录可跨页，条目和页码指向最终排版位置。用 `b.TOC(flow.TOC{Title: "章节索引", MaxLevel: 2})`
自定义标题和收录深度（1 至 6，零值默认 3）。显式传入配置时，空 `Title` 表示省略目录标题。
目录标题本身不进入章节大纲。没有匹配条目时 `Build` 返回错误。

`PageBreak()` 让后续内容从新页开始，末尾调用不会生成空白页。
`Divider()` 绘制与版心等宽的水平矢量线，尽量与后续内容同页。

### 让关联内容尽量同页

```go
b.KeepTogether(func() {
    b.Metrics([]report.Metric{{Label: "完成率", Value: "96%"}})
    b.Paragraph("以下为待复核的批次。", nil)
    b.Table(headers, rows, nil, report.TableOptions{AutoWidth: true})
})
```

回调同步执行一次。当前页剩余空间不足、整组能放入新页时，整组移到下一页。
超过一页时按原有断行和表格规则续排，超高单行仍需开启 `SplitRows`。
显式换页、换栏、分节和自动目录会分隔内容组。建议用于短摘要或小表格。

### 页底脚注

```go
b.Footnote(flow.Footnote{ID: "source", Text: "统计数据来自月末归档记录。"})
b.RichParagraph([]flow.Run{{Text: "本月归档 128 份"}, {Footnote: "source"}})
```

表格单元格的 `Runs` 也能使用独立的 `{Footnote: "source"}` 片段。脚注按首次引用顺序编号，
同页重复引用只显示一份，跨页引用沿用编号并在对应页底显示。点击上标跳到注释，
点击页底编号返回本页首次引用。脚注与引用行同页，单条脚注不能拆页。

定义可放在引用之后。`Text` 和富文本 `Runs` 二选一，`Style` 可覆盖默认的 9pt 字号。
ID 重复、引用未定义的脚注或在注释中嵌套脚注时，`Build` 返回错误。

### 正文交叉引用

```go
b.RichParagraph([]flow.Run{
    {Text: "详见"}, {CaptionRef: "tasks"},
    {Text: "（第 "}, {PageRef: "tasks"}, {Text: " 页）"},
})
b.PageBreak()
b.Table(headers, rows, nil, report.TableOptions{
    AutoWidth: true, Numbered: true, Caption: "部门任务统计",
})
b.LabelLast("tasks")
```

`LabelLast` 给最后一个内容块设置文档内唯一的 ID。请紧跟目标内容调用，不能用于换页或分节块。
引用可以出现在目标之前。`CaptionRef` 显示图表编号，`TitleRef` 显示章节标题或完整图表题注，
`PageRef` 显示最终页码，`{Text: "查看明细", Target: "tasks"}` 则使用自定义链接文字。
正文重新编号后，页码引用同步更新，点击仍跳转到目标所在的实际页面。
ID 为空、重复、包含空白或目标不存在时，`Build` 返回错误。

## 键值信息与统计指标

```go
b.KeyValues([]report.Field{
    {Label: "文件名称", Value: "示例.ofd"},
    {Label: "文档页数", Value: "36"},
    {Label: "归档路径", Value: "2026/12/示例.ofd"},
})
b.Metrics([]report.Metric{
    {Label: "检查总数", Value: "128"},
    {Label: "通过", Value: "120", Variant: "success"},
    {Label: "警告", Value: "6", Variant: "warning"},
    {Label: "错误", Value: "2", Variant: "danger"},
})
```

`KeyValues` 按输入顺序横向排列，版心宽度达到 160mm 时每行最多两组，否则每行一组。
最后单独一组的值占满剩余宽度。长字段自动换行，允许跨页。

`Metrics` 每 40mm 版心宽度可排一项，每行至少一项、最多四项，末行按实际项数等分。
同一行的标签和值尽量同页。`Value` 是已格式化的显示文字，可包含单位、百分号等。
`Variant` 留空时使用深色，`info`、`success`、`warning`、`danger` 对应蓝、绿、橙、红；
未知类型由 `Build` 返回错误。两种组件传入空切片时均不占空间。

## 布局与错误处理

`Heading`、`Paragraph` 的颜色参数为 `nil` 时沿用主题，可传入 `&report.Red` 等配色。
通过 `Block` 指定文字块样式时，类型使用 `flow.KindParagraph`、`flow.KindHeading` 等常量。
`Callout` 支持 `info`、`success`、`warning` 和 `danger`。
`Tree(report.TreeNode{Text: "根节点", Children: ...})` 添加细虚线矢量树枝与可搜索节点文字，
不需要字体覆盖 `├─└│`。树形区域使用带内边距的浅灰圆角背景，跨页时每段单独绘制完整背景。
节点文字自动换行，树枝逐行延续并随内容分页；
深层树会缩小缩进，至少保留半个版心显示文字。
多个分支可共享同一组子节点，报告会分别展示；遇到循环引用时 `Build` 返回错误。
`TreeNode.Detail` 可提供名称后的小号灰色补充文字，字号为正文的 85%，与名称保持同一基线；
括号等分隔符由调用方提供，空间不足时另起一行，长补充文字自动换行。
表格支持三种互斥的列宽方式：

```go
// 固定宽度，单位为毫米。
b.Table(headers, rows, []float64{24, b.ContentWidth() - 48, 24})
// 自动按表头和正文内容分配，允许长行跨页。
b.Table(headers, rows, nil, report.TableOptions{AutoWidth: true, SplitRows: true})
// 按 1:3:1 分配整个版心，末列右对齐。
b.Table(headers, rows, nil, report.TableOptions{
    ColumnWeights: []float64{1, 3, 1},
    ColumnAlign: []string{"", "", "right"},
})
```

固定列宽和比例换算后的列宽须大于 3mm，总宽不能超过 `b.ContentWidth()`。
权重须为有限正数，数量与表头列数相同。自动模式由 flow 统一测量表头、普通文字和富文本，
按不可拆单元与内边距计算最小宽度，再分配剩余空间。内边距或单个不可拆单元无法容纳时
`Build` 返回错误。

`TableOptions` 最多传入一组，支持长行跨页和按列对齐。`ColumnAlign` 可省略末尾列，不能超过表头列数；
允许 `left`、`center`、`right`、`justify` 和空字符串。自定义左右内边距之和必须小于列宽。
列宽、单元格文字片段、样式、颜色、内边距及边框在添加时复制，调用方之后可复用这些入参。
颜色引用的渐变与图案仍是共享资源，添加后请勿修改。

### 表题、续表与表目录

```go
b.TOC(flow.TOC{Title: "表目录", Source: "tables"})
b.PageBreak()
b.Table(headers, rows, nil, report.TableOptions{
    AutoWidth: true, SplitRows: true,
    Caption: "部门处理明细", Numbered: true, RepeatCaption: true,
})
```

`Caption` 在表格上方显示。`Numbered` 默认关闭，开启时按文档顺序生成“表 1”“表 2”等编号，
与图片分别计数。`CaptionPrefix` 可替换“表”，例如“附表”，仅在自动编号时使用。
未编号的表题也会显示，表目录只收录编号表格，点击条目或页码跳转到该表首页。

`RepeatCaption` 在续页表头前重复题注，需提供表题或开启编号。续页沿用原编号并追加“（续）”，
可在开启 `RepeatCaption` 时通过 `ContinuationSuffix` 修改。续表不会额外生成目录条目。
`SplitRows` 开启后优先整行换页，连同题注和表头超过整页的行才按文字行拆分。
涉及脚注时仍按可用空间逐行续排。

### 合并单元格、隔行底色与合计行

```go
b.Table([]string{"部门", "状态", "数量"}, [][]flow.TableCell{
    {{Text: "运营部", RowSpan: 2}, {Text: "通过"}, {Text: "120"}},
    {{Text: "复核"}, {Text: "8"}},
}, nil, report.TableOptions{
    AutoWidth: true,
    ColumnAlign: []string{"left", "center", "right"},
    StripeFill: &creator.Color{R: 245, G: 247, B: 250},
    TotalRow: []flow.TableCell{{Text: "合计", ColSpan: 2}, {Text: "128"}},
})
```

- `RowSpan`、`ColSpan` 为 0 或 1 时占一行、一列。按从左到右的空闲位置填写单元格，
  已被合并占用的位置不加占位单元格。整行都被上方占用时保留空行 `{}`。
  跨列单元格按起始列对齐，左右内边距从合并后的总宽度中扣除。
- `SplitRows` 支持跨列单元格。正文含 `RowSpan > 1` 时需关闭 `SplitRows`，
  跨行组需能在一页内放下。表头仍是单行；多级表头可直接使用 `flow.Table.Grid`。
- `StripeFill` 给第 2、4、6… 个正文行设置底色，跨页后序号连续。跨行单元格按起始行取色，
  单元格的 `Appearance.Fill` 优先。
- `TotalRow` 由调用方提供已计算和格式化的内容，留空时不添加。合计行尽量与最后一组明细同页；
  若连同表头和题注超过整页版心，仍按原规则分页。它仅在正文末尾添加一次，
  可跨列，不能跨行。默认采用主题表头底色和可用的同族粗体，可用单元格填充色或字体覆盖。

### 错误处理

内容添加阶段的首次错误由 `Build` 统一返回，后续内容不会覆盖该错误。
`Builder` 用于顺序构建，不支持并发添加内容。`Builder.Document` 可访问底层 flow 模型；
需要分节切换纸张、定制字体集合或复杂布局时可直接使用 [`pkg/creator/flow`](../creator/flow/README.md)。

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

## 万行表格性能基准

```sh
go test ./pkg/report -run '^$' -bench 'Benchmark(Table|Report)10000Rows' -benchmem -benchtime=3x
```

基准使用两列固定宽度的编号和文件路径。`Table` 仅测内容准备，`Build` 测分页和模型生成，
`Write/OFD` 和 `Write/PDF` 从已分页模型写到 `io.Discard`，不含磁盘写入。
PDF 已包括生成中间 OFD 的成本。`B/op` 是每次操作累计分配的字节数，不能用作峰值内存。
