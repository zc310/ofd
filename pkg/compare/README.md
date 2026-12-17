# 文档、图片与文本对比 API

`DocumentPair` 接受两份 `.txt` 文本（扩展名不区分大小写），也支持 TXT 与 PDF/OFD 双向全文比较。使用 `DocumentPairOptions.TextEncodings` 分别选择两侧 TXT 的 `auto`（默认）、`utf-8`、`utf-16le`、`utf-16be` 或 `gb18030`；文档一侧的编码不适用。`auto` 只识别 UTF-8 及带 BOM 的 UTF-16；未知编码、解码错误、BOM 冲突、NUL 字符或 UTF-32 返回错误，不自动猜测。TXT 对 TXT 或 OFD 不发现 PDF 工具，也不检查图片、文档结构或物理尺寸。

`TextMode` 为 `strict` 或 `content`；空值在 TXT 对 TXT 时默认 `strict`，TXT 与文档时默认 `content`。严格规则去掉编码 BOM，统一 CRLF/CR/LF 为 LF，其余 Unicode 字符、空格、大小写、标点、空行与末尾换行均保留。先按行对齐，再对修改行进行字符差异搜索。行 ID 匹配忽略行末换行，仅为保持末行文字对应关系；末尾换行差异仍单独计入修改。原始字节的 `Input.Size` 和 `SHA256` 对应实际复制的快照；编码差异和字节摘要不同不单独改变文本相同判定。

内容规则统一连续空白并去掉首尾空白。中日韩字符或中文标点旁的换行、分页直接连接，其他折行连接为一个空格，空行不作为段落差异；词间空格、数字、标点、大小写和连字符仍保留，不自动处理断词或去连字符。按句界形成稳定展示单元，单元之间不插入原文不存在的字符；统计中的行在内容模式下指比较单元，不能视为源文件行数。

文字报告的 `Report.Text` 保存 `Mode`、`Normalization`（严格为 `bom-and-line-endings`，内容为 `layout-whitespace-and-line-breaks`）和两侧所选编码。TXT 的 `Input.Format` 为 `txt`，`Input.Text.Encoding` 保存实际解码编码，文档为 `document-text`。`Input.Text.Lines` 保留统一换行后的原文（`Text` 含存在的行末 LF）、从 1 开始的来源行号及从 0 开始的 Unicode 字符半开区间 `Start`／`End`。文档行另有原始全局 `Page`。内容模式的 `ComparedLines` 保存整理后的比较单元及 `Origins`：每段映射保存比较字符区间、原文字符区间、来源行号和原始页码。`ReviewLines()` 返回实际比较视图，`Location()` 返回原文行范围和页码列表；复制或查看原文使用 `Lines`。

`Comparison.Text.Blocks` 按连续相同或变化的单元组织，行内 `Spans` 使用 `equal`／`delete`／`insert`，`Before`／`After` 是 `ReviewLines()` 中从 1 开始的索引，0 表示缺行。严格模式索引与原始提取行号一致，内容模式应通过 `Location()` 获取来源，不能把单元索引当作来源行。`Changes` 统计连续差异块，`Added`／`Removed`／`Modified` 统计对齐后的变化单元。TXT 没有虚构 `Page`，文档保留真实页面列表。`HasTextComparison()` 为 true，`HasPackageComparison()` 为 false，`Options.Visual` 为 false、DPI 为 0；`Equal` 与 `PagesEqual` 均只反映当前文字规则的结论。

`TextPages` 仅应用于混合比较的文档一侧，空值为全部页面，语法为 `1-3,5`。`Text.DocumentInput` 为文档一侧从 1 开始的输入索引，`DocumentPages` 保存请求范围，文档页面的 `Selected` 标记实际选中页。严格模式保留提取行边界及页间 LF；内容模式可跨页对齐，范围外页面不参与。OFD 与 PDF 复用已有坐标聚行规则提取正文和模板，不渲染或比较结构。PDF 后端固定使用所选 Poppler／PDFium，Poppler 仅需要 `pdftotext`，PDFium 无外部工具依赖；`Report.PDF` 保存实际后端、工具版本及 `positioned_lines` 提取规则，进一步的比较整理规则在 `Report.Text` 中记录。无可提取文字时返回错误；部分页无文字时 `Text.EmptyPages` 列出原始页码，原生和 HTML 明确说明未覆盖这些页的画面。没有 OCR，页眉页脚不自动删除，复杂分栏或表格顺序需结合原件复核。

TXT 每侧的原始及解码 UTF-8 大小分别最多 8 MiB，最多 100000 行，并受报告累计预算约束；文档原始输入沿用 512 MiB／10000 页限制，所选页提取全文同样最多 8 MiB／100000 行。内容模式每侧最多 100000 个比较单元及 200000 段来源映射。行对齐与行内差异搜索共用 400 万工作量预算，单次最多 512 步编辑距离；超出时用完整替换保留双方原文并设置 `Coarse`。连续相同单元超过 8 个时将中间部分标记 `Folded`，首尾保留各 3 个，折叠不影响数据完整性。快照成功、失败或取消后均清理，取消保留上下文错误可识别性。`WriteReport` 支持 HTML（离线对照、导航、折叠、来源位置、原文查看和复制）、text、markdown 与 json。

```go
report, err := compare.DocumentPair(ctx, "before.txt", "after.txt",
    &compare.DocumentPairOptions{TextEncodings: [2]string{"gb18030", "auto"}})
report, err = compare.DocumentPair(ctx, "manuscript.txt", "published.pdf",
    &compare.DocumentPairOptions{PDFBackend: "pdfium", TextMode: "content", TextPages: "2-3"})
```

`compare.DocumentPair(ctx, baseline, target, options)` 按 `.ofd` 和 `.pdf` 扩展名选择引擎，默认以 144 DPI 整篇按页序比较，可用 `DPI` 指定 10–300。两侧格式可互换。跨格式报告的 `cross_format` 为 `true`，相同判定覆盖页序、提取文字、可见尺寸（容差 0.001 mm）和像素。两份 OFD 另查包内文件与 XML，两份 PDF 另查绘图指令、资源与字体清单。`options` 可传 `nil`；用 `&compare.DocumentPairOptions{PDFBackend: "pdfium", OnProgress: progress}` 选择 PDFium 并接收进度。结果可直接交给 `WriteReport` 导出。

PDF 结构结果的 `fonts` 列出本次所选页面资源中的全部字体（含未被操作符引用）、批注外观字体（含状态子字典）、以及这些作用域内 Form XObject 和平铺图案的资源字体，按规范化名称和内嵌程序摘要配对。`PDFFont` 的 `name` 是剥离子集前缀后的 `BaseFont`，`subset_tag` 单独保存六位大写字母前缀；`embedded`、`file_kind`（`FontFile`/`FontFile2`/`FontFile3`）、`file_bytes` 与 `file_sha256` 描述解码后的内嵌程序，`stored_bytes`、`refs` 和 `pages` 仅作展示。内嵌程序字节相同即视为同一字体，允许名称或子集前缀变化并记为修改；未内嵌的同名与同序字体按顺序配对。`PDFFontDiff.status` 为 `added`、`removed`、`modified` 或 `unchanged`，`changes` 使用 `/Name`、`/SubsetTag`、`/Type`、`/Embedded`、`/FileKind`、`/FileBytes`、`/FileSHA256`、`/FileError` 路径；非 `unchanged` 条目计入 `font_changes` 并让结构不同。列表最多保留 200 项，超出时 `fonts_truncated` 为 `true`，`font_changes` 仍统计全部变化。忽略区域只隐藏明细：`fonts` 和 `fonts_truncated` 不写入报告，`font_changes` 与结构结论仍保留。批注外观自身的绘图指令不参与比较，Type3 字形过程和 AcroForm 默认资源不在本期范围。

`DocumentPairOptions.PageSelection` 非空时启用文档局部比较：

- `DocumentPageSelection{Mode: "ranges", Pages: [2]string{"10-20", "12-22"}}` 分别选择两侧原始全局页码，再按顺序配对；模式空值等同 `ranges`，任一范围空值为该侧全部页。范围排序、合并后使用，端点须在 1–10000 且实际存在；多出的选中页列为新增或删除。
- `DocumentPageSelection{Mode: "pairs", Pairs: "2:5,3:6"}` 严格只比较所列页对，保留列出顺序，不自动匹配剩余页。两侧页码不能重复，不能同时设置 `Pages`。
- 局部比较保留文字、可见尺寸和画面，跳过整包文件/XML 和 PDF 结构分析；未选页不加载内容或渲染。指定的原始页码差异不标为移动。`Report.PageSelection`（JSON `page_selection`）记录实际范围，`HasPackageComparison()` 为 false，所有报告说明结论仅覆盖选中页。
- `PlanDocumentPages([2]int{100, 120}, selection)` 在已知总页数时生成实际页对和两侧选中数量；`DocumentPageCount(ctx, path)` 只检查目录和总页数，不调用 Poppler 或提取、渲染页面。二者供预览使用，实际比较仍以独立快照重新校验。选页参数错误可通过 `errors.Is(err, compare.ErrDocumentSelection)` 识别。

```go
report, err := compare.DocumentPair(ctx, "before.pdf", "after.ofd",
    &compare.DocumentPairOptions{
        PDFBackend: "pdfium", DPI: 96,
        PageSelection: &compare.DocumentPageSelection{
            Mode: "ranges", Pages: [2]string{"10-20", "12-22"},
        },
    })
```

选页不改变单份原始输入 512 MiB、10000 页和解析器资源限制。降低 DPI 可减少单页像素，缩小范围可减少累计像素及预览；不自动降精度、截断或跳过失败页。该设置仅用于文档之间，不能用于图片或 TXT 组合。

`DocumentPair` 也接受两张 `.png`、`.jpg`、`.jpeg` 或 `.webp` 图片（扩展名不区分大小写，两侧可以不同），以及图片与 OFD/PDF 指定页的双向画面对比。图片按原始像素、左上角对齐，白底合成后比较 RGB 及尺寸，不缩放、不使用图片 DPI 或 EXIF 方向、不提取文字或进行 OCR。文件编码、压缩方式和元数据不参与相同判定。两张原始图片之间的比较不初始化 PDF 后端或调用外部工具，`PDFBackend` 不适用。

WebP 使用 `golang.org/x/image/webp` 解码，支持静态有损、无损及透明图片，无需外部工具或原生库，不支持动画。预览统一编码为 PNG，有损压缩引入的像素变化仍计入差异。读取前沿用文件快照，解码前检查像素预算，损坏或不支持的输入返回错误。

含图片的报告以 `Report.Image`（JSON `image`）记录 `alignment: "top-left"` 和 `background: "white"`。两侧都是图片时，`Report.PDF` 为 nil，`Options.DPI` 为 0（不适用）。`Input.Format` 记录实际编码 `png`／`jpeg`／`webp`（文档为 `ofd`／`pdf`），每张图片作为一个页对输入，`Page.PixelWidth`／`PixelHeight`（JSON `pixel_width`／`pixel_height`）记录原始或实际渲染的像素尺寸；原始图片的毫米尺寸为零。`CrossFormat` 在两侧图片编码不同或图片与文档混合时为 true，不能据此推断是 OFD/PDF。使用 `HasPackageComparison()`、`HasTextComparison()` 判断是否包含包内或文字检查，避免通过 `PDF == nil` 推断是 OFD。相同画面保留基准缩略图，变化画面保存两侧预览与差异图；原生界面和 HTML 共用这些结果。

图片与文档比较使用 `DocumentPairOptions.DocumentPage` 和 `DPI` 指定原始文档页码及渲染分辨率，零值默认第 1 页和 144 DPI。`NormalizeDocumentPairOptions` 可预先补全默认值并校验数值，页码范围 1–10000，DPI 范围 10–300；实际页码不存在时返回读取错误，不回退到其他页。`DocumentPage` 不改变文档之间的选页；`DPI` 同时用于文档之间的画面对比。图片不缩放，文档按所选 DPI 渲染，按两侧实际像素尺寸判定尺寸变化，不将页码不同当作移动页面。文档跳过文字提取、包内文件和结构比较，结论仅覆盖所选页画面与像素尺寸。

混合报告的 `Image.DocumentInput`（JSON `document_input`）从 1 开始标识文档一侧，`Image.DocumentPage`（`document_page`）保存原始全局页码，`Options.DPI` 保存实际文档渲染 DPI。文档输入仅将所选页标为 `Selected`，页面列表和 `PageChange.Before`／`After` 保留原始页码，渲染页同时保留毫米和实际像素尺寸。涉及 PDF 时，`Report.PDF` 记录实际后端，`TextNormalization` 为 `not_applicable`，没有结构结果；Poppler 只发现并调用 `pdftoppm`，不要求 `pdftotext`。环境记录实际文档渲染器、图片解码器及字体信息，工具失败不自动切换后端。含图片的 HTML 不提供文字、结构、页映射或忽略区域编辑器。

```go
report, err := compare.DocumentPair(ctx, "reference.png", "actual.pdf",
    &compare.DocumentPairOptions{DocumentPage: 2, DPI: 144, PDFBackend: "pdfium"})
```

图片同样先复制快照，`Input.Size` 和 `SHA256` 对应实际复制的原始字节，结束或失败后清理。单份最多 512 MiB，单张和配对图像共同覆盖范围最多 1000 万像素，累计最多 10 亿像素，预览和报告预算与文档共用。像素尺寸在解码前检查；差异区域按单像素八邻域聚合，最多展示 200 处。`Environment` 记录平台、具体系统版本、Go 及标准库解码器版本；两张原始图片之间的比较将字体标为不适用。图片进度包含 `snapshot`、`inspect` 和 `compare` 阶段，混合比较还会发送文档 `render` 事件，取消保留标准上下文错误的可识别性。

`Files` 接受两份或多份本地 OFD 路径，每个目标与选定基准比较。输入只读，每份输入先复制到系统临时目录中的独立快照，文字、包内文件摘要、XML 和渲染均读取同一份副本。`Input.Name` 保留原始路径，`Size` 和 `SHA256` 对应实际复制的字节；快照完成后的源文件覆盖或替换不影响本次读取。成功、失败或取消后均释放解析器和渲染字体资源并删除快照；逐个处理目标，最多同时保留基准和一个目标快照。单份原始 OFD 限制为 512 MiB，复制过程支持取消。

```go
report, err := compare.Files(ctx,
    []string{"original.ofd", "revised.ofd", "final.ofd"},
    compare.Options{Baseline: 0, Visual: true, DPI: 72, Pages: "1-3,5"},
)
if err != nil {
    return err
}
return compare.WriteReport(writer, report, "html")
```

如需在 HTML 页脚注明实际导出程序，可改用 `WriteHTMLReport` 并传入
`HTMLReportOptions` 的程序名、显示版本和项目链接；程序名为空时不显示来源。
这些选项只影响本次 HTML 输出，不修改比较结果或 JSON。

导入路径：`github.com/zc310/ofd/pkg/compare`。包已注册 canvas 渲染后端，调用方无需额外注册。

`Options.Language` 选择报告语言，支持 `zh-CN`（默认，亦接受 `zh-Hans`）、`zh-Hant`（亦接受 `zh-TW`、`zh-HK`、`zh-MO`）和 `en`；未知语言回退到 `zh-CN`。HTML 的标题、正文标签、比较说明及离线交互提示使用所选语言，与 PageDiff 原生界面共用 MyGo `i18n.Catalog` 和 `internal/localization/compare/locales` 下的 ICU MessageFormat 消息。HTML 导出显式使用报告选项，不读取桌面全局语言；独立报告可以同时使用不同语言。文档文字、文件名、XML 和底层原始诊断保留原样。文本、Markdown 当前仅页面配对依据支持语言选择；JSON 的 `match.method` 等机器值和诊断字段保持原语义。


`Options` 的零值启用文件、XML、页面文字比较，`Visual` 为 false；CLI 默认启用视觉比较。`Options.Baseline` 是从 0 开始的输入索引，报告顶层 `baseline`、`target`、页面序号均从 1 开始。配置快照 `options.baseline_index` 保留 API 的零起点语义。JSON 格式版本为 `schema_version: "1"`。

`Report.Inputs` 包含完整目录／文件清单、SHA-256、页面记录和元数据。`Options.Pages` 使用 `1-3,5` 格式，在各输入中独立选择从 1 开始的全局页码，先选页再匹配。`ParsePageRanges` 可在打开输入前校验并合并区间，不将大范围展开为逐页列表。未选中的 `Page.Selected` 为 false，只保留原始页码和文档体序号，不加载该页内容，文字、尺寸和内容摘要留空。某份输入没有选中任何页面时返回错误。

三类比较均填充 `Report.Environment`（JSON `environment`），记录平台、具体系统版本（`os_version`，如 Windows 11 的版本号、macOS 产品版本或 Linux 发行版名称）、Go 版本、构建提交及是否含未提交修改（构建信息可用时），以及实际启用的 OFD 内置 canvas、Poppler 或 PDFium 渲染器版本。`tools` 包含实际使用的 PDF 后端实现版本和可获取的 Fontconfig 版本；未启用画面时 `renderers` 为空。

`environment.fonts` 的 `catalog` 列出系统可见的字体家族与样式，按原始的 `家族<TAB>样式` 排序：有 Fontconfig 时来自 `fc-list`，Windows 没有 Fontconfig 时来自字体注册表（`source` 为 `windows-registry`，显示名为样式拆分后的家族与样式），macOS 没有 Fontconfig 时来自系统字体文件的名称表（`source` 为 `system-fonts`）；`catalog_sha256` 对这些行以换行连接（无末尾换行）后计算摘要。清单不包含本机字体路径或字体数据，既有 `pdf.font_catalog_sha256` 与它保持一致。`fc-list` 缺失且系统没有其他字体来源、失败、返回空清单或输出超过 8 MiB 时，`status` 为 `unavailable` 并附原因，比较仍可继续；取消仍返回上下文错误。环境数据与字体清单计入报告预算。

HTML 的“渲染环境”及其下“可用字体清单”可离线展开；文本、Markdown 和 JSON 同样保存完整环境。清单是可用字体目录，不是逐页的实际使用记录；摘要不覆盖字体文件字节和匹配配置，OFD 也有自己的字体匹配与回退。复现时需保留输入快照、构建和比较参数，并固定字体文件及配置；文档内嵌字体由输入快照固定。

页面模型和 XML 结构摘要使用确定性的 JSON 编码，相同内容可稳定比较。
页面或模板文字加载失败时返回错误，不把缺失文字当作完整快照继续比较。

OFD 页面文字按正文及可用模板的字符坐标聚行，从上到下、同行从左到右排列，不以 XML 绘制顺序作为阅读顺序。同一行的 TextCode 片段合并，片段间有可见字距时补空格；行首尾的排版填充空白去掉，片段内部空白保留。坐标包含 CTM、模板与复合对象变换；竖排、反向或旋转 run 内仍保留原始字符顺序。跨格式比较的 PDF 文字使用相同聚行规则，避免 Poppler 的 block 分隔或 OFD 对象拆分引入空行与乱序差异。聚行属于版面启发式，复杂分栏、表格或混排的逻辑阅读顺序仍需结合画面复核；无 OCR。纯 PDF 比较保留 `review`／`regression` 的段落和行规则。

OFD 比较与 `converter.Text` 共用 `internal/textdoc.ExtractPositionedPage` 提取片段及 `Rows` 聚行。TXT 输出按列位置补空格，比较输出使用 `ReadingText` 生成紧凑行文本，避免导出补位空格影响差异判定。比较只收集正文和模板；TXT 按转换规则另收集可见注解与水印文字。

`Comparisons` 按目标的输入顺序排列。文件差异状态为 `added`、`removed`、`modified`、`moved`；页面状态为 `added`、`removed`、`modified`、`unchanged`，页码变化另以 `moved` 标记。移动文件通过完全相同的解压字节匹配。`pages_equal` 只针对选中页面；顶层比较结果 `equal` 仍同时检查整个包的目录和文件。

HTML 的完整文件清单以三列表格对照基准文件、目标文件和比较状态。同路径文件按 SHA-256 判断内容是否相同，已识别的移动文件将前后路径列在同一行；修改、新增、删除和移动行标红，缺失一侧显示 `—`，各侧同时显示字节数。

完整清单支持路径搜索、只看不同、状态和文件类型筛选，多个条件同时满足才展示。路径搜索忽略大小写，匹配基准或目标任一侧路径，移动文件两侧均可查找；类型筛选匹配任一侧文件。每个目标分别保留筛选条件，显示匹配数量、无结果提示并支持重置。差异行和“查看详情”链接可展开对应明细，滚动定位并将键盘焦点移至详情区域；相同文件不提供差异跳转。筛选只改变 HTML 清单展示，不影响比较结果和页面差异导航。

文件详情顶部和底部提供“返回文件清单”，重新打开清单、滚动到原文件行并高亮，键盘焦点也回到该行；搜索、状态、类型和只看不同的条件保持原值。直接展开详情也可返回对应文件行。如果该行已被新的筛选条件隐藏，则保留条件并返回搜索框。

`Options.PageMatch` 默认为 `auto`：先匹配同文档体内相同内容、唯一相同文字，再在相邻匹配页之间寻找文字相近且无明显歧义的修改页，最后在定位范围内按顺序补齐。相似度使用前 4096 个非空白字符的相邻字符对，搜索工作量上限为 400 万；达到上限时回退到定位点和顺序配对。扫描页、大片改写、相同页眉较多的页面仍可能配错。`PageMap: "2:3,4:5"` 可以优先指定原始页码，映射分别用于每个目标，两侧页码均不可重复，且必须在所选页面中。`ParsePageMap` 可预先校验语法。`number` 按选中页的全局顺序直接配对，不支持手工映射。

`PageChange.Match`（JSON `match`）记录实际采用的配对依据，独立于页面相同判定。所有报告格式都会提供该信息，文本和 Markdown 也包含未变化页面的配对依据。HTML 对顺序兜底配对给出复核提示；这不改变 `equal`、`pages_equal` 或差异计数。

| `match.method` | 含义 |
|---|---|
| `manual` | 使用手工页映射，优先于自动匹配 |
| `content` | 同文档体内页面模型内容摘要相同；共享资源或画面仍可能变化 |
| `text` | 同文档体内剩余页面中，非空文字在两侧均唯一且完全相同 |
| `text_similarity` | 根据相邻定位页和文字特征相似度关联修改页 |
| `sequence` | 自动匹配后按顺序兜底，建议核对页面对应关系 |
| `number` | 显式选择 `PageMatch: "number"`，按所选页顺序关联 |
| `unmatched` | 未匹配到另一侧页面，属于新增或删除 |

`match.text_similarity` 仅在 `text_similarity` 方法下提供，范围 0–1，保存配对时实际使用的文字特征分数，不代表正确匹配概率、页面完全相同或视觉相似度。`match.search_limited: true` 表示相似度搜索达到工作量上限后回退，只标记随后顺序配对或未匹配的页面；此前的精确匹配不受影响。

```go
for _, page := range report.Comparisons[0].Pages {
    fmt.Printf("%d → %d: %s\n", page.Before, page.After, page.Match.Method)
}
```

HTML 的“调整页配对并导出 --page-map”编辑器按目标独立保存草稿，预填当前所有已配对页，也列出未匹配的基准页。目标页使用数字输入框，避免大文档为每一行重复创建全部页码选项。展开编辑器后才初始化校验；只看变化页面的开关不会隐藏编辑器中的基准页。

修改后自动校验正整数、选页范围与重复目标页，错误行标红，参数输出清空，复制和下载禁用。清空一行表示不固定该页，重新运行时自动匹配，并不强制产生新增／删除。支持恢复原配对、清空全部映射、复制参数和下载 UTF-8 `.txt`；剪贴板不可用时选中参数，支持手工复制。草稿在切换目标时保留，刷新报告恢复原配对；可用下载保存参数。

导出参数按基准页码排序，包含 `--page-match auto --page-map "…"`；有选页范围时同时包含 `--pages`。参数仅适用于当前基准与当前目标，重新运行时将基准放在第一位、目标放在第二位，并生成新的报告。编辑器不重新计算当前报告的文字或画面差异，原配对依据和预览图保持对应原结果。例如：

```bash
ofd-compare --page-match auto --pages "2-4" --page-map "2:4,3:2" \
  -o remapped.html baseline.ofd target.ofd
```

`File.XMLSHA256` 是结构字段的摘要，仅在需要结构分析且成功时填充，未分析时留空。相同文件和只移动路径的文件不触发解析；基准侧的已分析摘要在多个目标之间保留。新增和删除的 XML 也会分析以给出诊断。每次只持有当前文件两侧的字段表，文件比较结束后释放。`XMLNote` 说明 XML 无效或超过结构分析限制。XML 差异位置采用命名空间展开名和同名元素序号；`#children` 记录元素顺序，`#text[n]` 记录子元素之间的文字。`ValueChange` 的 nil 一侧表示值不存在，空字符串表示存在但为空。`XMLTruncated` 标记明细达到上限。

`FileChange.XMLView`（JSON `xml_view`）提供格式化 XML 左右对照。`kind` 为 `format`（仅格式或其他不影响当前结构字段的变化，如前缀、属性顺序、缩进、注释）、`structure`（结构或内容变化）、`added`、`removed` 或 `unavailable`。分类依据完整的结构字段摘要，不依赖 `MaxChanges` 截断后的明细。HTML 和文本报告会显示分类；结构分析失败或受限时明确说明不可用。

对照内容统一两侧命名空间前缀、属性顺序与缩进，忽略注释和 XML 声明，保留元素顺序、属性值、`TextCode`、`xml:space` 和混合内容中的有效空白。文字中的换行、回车、制表符显示为 XML 字符引用。该视图用于阅读，原始字节仍以输入文件为准。`blocks` 包含相同或变化行组，`lines` 的 `before_number`／`after_number` 是格式化后的行号，0 表示该侧缺行。行号不对应源文件行号；拼接各侧非零行号对应的文本可还原该侧的规范化显示。

HTML 用红、绿分别标出基准和目标侧变化；连续相同行超过 8 行时保留首尾各 3 行上下文，默认折叠中间部分。所有相同片段（包括短片段和上下文）都可逐段展开／折叠，或使用“展开全部相同行”“折叠相同部分”统一操作。按钮旁显示折叠状态，已全部展开／折叠时禁用对应按钮，没有相同行时两个按钮均禁用。原有字段差异仍单独保留，可独立折叠查看。

XML 对照另设固定展示上限：每侧源文件 256 KiB、4000 个元素节点、格式化内容 4000 行及 1 MiB，且仍受已有 XML 字段表和报告累计预算约束。超过展示上限时 `blocks` 省略，`note` 说明原因，结构分类和字段差异保留；调高 XML 分析限制不会取消该展示上限。行对齐复用有界 Myers 搜索，编辑距离超过 512 步或扫描超过 400 万工作量时回退为完整变化段落，并设置 `coarse: true`，保留双方格式化内容。

`PageChange.text_diff` 是按 Unicode 字符计算的操作序列：`equal` 为共同文字，`delete` 为基准删除段，`insert` 为目标新增段。拼接 equal+delete 可还原基准，equal+insert 可还原目标，空白完整保留。文字相同时省略该字段。编辑距离搜索限制为 512 步、400 万扫描工作量；超过时以完整变化段落替换，并设置 `text_diff_coarse: true`。

`VisualChange` 的 `bounds` 是全部变化像素的矩形 `[x0,y0,x1,y1)`，`ratio` 范围为 0–1，`width`／`height` 是配对图像共同覆盖的像素范围。图片默认是 PNG data URI，仅画面变化时生成。按白底合成后比较 RGB，页面缺失或尺寸不同造成的范围差异同样计入。

`regions` 保存多个区域，每个区域有 `bounds` 和精确的 `changed_pixels`。区域按约 1 毫米网格的八邻域聚合，框覆盖变化网格，可能略大于实际变化像素。`MinRegionPixels` 默认 1，仅过滤区域展示；`ignored_region_pixels` 记录过滤掉的小区域像素，不改变原始差异统计或相同判定。`region_count` 是过滤后的区域总数，最多保留其中变化像素最多的 200 个，再按阅读顺序排列；超过时设置 `regions_truncated`。局部预览由 HTML 从整页图动态裁出，JSON 不重复嵌入局部图片。

`Files` 原样保留 `context.Canceled` 和 `context.DeadlineExceeded` 的可识别性。取消检查位于包读取、XML 分析、页面循环和像素行循环；单次底层解析／渲染不能在内部被打断。视觉预算超限返回错误；XML 结构分析受限则保留原始摘要并记录 `XMLNote`。

`Options.MinRegionDensity` 和 `DocumentPairOptions.MinRegionDensity` 按「区域变化像素数 ÷ 展示外接框面积」过滤稀疏区域，范围 0–1；零值禁用密度过滤。密度包括网格扩边后的完整框面积。`DocumentPairOptions.MinRegionPixels` 同样支持最小区域变化像素数，零值按 1 处理。这两个条件在前 200 个区域截取之前同时应用；被过滤的区域像素计入 `ignored_region_pixels`，`region_count` 只统计通过过滤的区域。它们不改变 `changed_pixels`、`ratio`、全部变化 `bounds`、差异图或相同判定。PageDiff 的默认值为 1 像素、5%（API 中为 `0.05`），需要更强过滤时可用 512 像素＋5%；引擎 API 零值保留禁用密度过滤的行为。

资源限制的零值使用默认值：`MaxXMLBytes` 为 8 MiB，`MaxXMLStructureBytes` 为每个 XML 字段表估算 32 MiB，`MaxPreviewBytes` 为全部预览图累计编码后的 PNG 64 MiB，`MaxReportBytes` 为报告数据及输出 256 MiB。预览预算包括页面三图和资源预览，多目标共用同一预算，重复展示的 PNG 也计入；外置图片仍受这个限制。报告数据在保留输入及差异条目时按紧凑 JSON 字节数累计检查，输出时再按实际格式的字节数检查。因此数据阶段通过后，HTML 重复展示或 JSON 缩进仍可能触发输出限制。它们约束报告数据与输出体积，不等同于整个进程的内存上限。

`BaselineCacheBytes` 默认 64 MiB，`-1` 禁用。在至少有两个目标时，按实际 RGBA 缓冲区字节数缓存基准页，并按最近最少使用淘汰；单页超过容量时不缓存。缓存仅存在于本次比较，不跨输入、DPI 或调用共享。`MaxTotalPixels` 默认 10 亿，只累计实际渲染的页面像素，缓存命中不重复扣减，淘汰后的重渲染仍扣减。缓存不会改变差异统计或图像内容。

设置 `Options.ImageWriter` 可将 PNG 写入外部目录，避免在报告对象中累计 base64。回调接收本次编码的 PNG，返回例如 `images/<sha256>.png` 的相对 URL；HTML 和 JSON 中的图片字段会保存该地址。只接受相对 PNG 路径，禁止绝对路径、网络协议、上级路径、查询和片段。回调写入失败会原样保留错误的可识别性；调用方负责创建目录和失败清理，并在共享 HTML 时同时携带图片目录。

```go
options := compare.Options{
    Visual: true,
    ImageWriter: func(png []byte) (string, error) {
        name := fmt.Sprintf("%x.png", sha256.Sum256(png))
        err := os.WriteFile(filepath.Join(imageDir, name), png, 0600)
        return "images/" + name, err
    },
}
```

示例需要导入 `crypto/sha256`、`fmt`、`os`、`path/filepath`，并事先在报告旁创建 `images` 目录，将其绝对路径赋给 `imageDir`。`WriteReport` 默认仍输出独立报告；传入外置图片的报告时，HTML 保留这些相对引用。

全部 CLI 选项、资源限制、报告格式和能力范围见 [ofd-compare](../../cmd/ofd-compare/README.md)。

## PDF 比较

`PDFFiles` 接受两份或多份本地 PDF，复用页面配对、Unicode 文字差异、视觉区域和报告引擎。文档检查使用 pdfcpu；默认 `PDFOptions.Backend: "poppler"`，文字提取需要 PATH 中的 `pdftotext`，视觉比较还需要 `pdftoppm`。设置 `Backend: "pdfium"` 使用随程序内嵌的 PDFium WebAssembly，无需外部 PDF 工具或原生 PDFium 动态库。一次比较的文字和画面使用同一后端，失败直接返回错误，不自动切换。报告的工具版本不再包含 `pdfinfo`。

```go
report, err := compare.PDFFiles(ctx,
    []string{"baseline.pdf", "actual.pdf"},
    compare.PDFOptions{
        Profile: "regression",
        Options: compare.Options{Visual: true},
    },
)
if err != nil {
    return err
}
return compare.WriteReport(writer, report, "html")
```

`PDFOptions` 的零值为 `review` 模式，仅比较文字与页面几何，`Visual: true` 启用画面。审阅默认内容配页、96 DPI、合并段内换行，中日韩文字跨行直接连接；`regression` 默认页序配对、144 DPI、保留提取行边界。两者保留提取出的段落边界。显式 `PageMatch` 和 `DPI` 优先。`NormalizePDFOptions` 可在打开输入前校验并补全规则；实际调用会创建独立预算，不跨比较共享状态。

`PDFOptions.IgnoreRegions` 使用旋转后可见页面左上角的毫米坐标，`Page: 0` 表示全部页。画面区域遮为白色，中心位于区域内的词从文字中移除。`TextRegion` 标记变化词的整个矩形，并非逐字符精确边界；JSON 的 `side` 为 `before`／`after`，`bounds_mm` 为 `[x0,y0,x1,y1)`。

PDF 及跨格式报告的 `Report.PDF` 非 nil，记录实际后端（JSON `pdf.backend`）、模式、后端实现版本、平台、可获取的 Fontconfig 字体家族／样式列表摘要及规则；PDFium 版本标识使用 go-pdfium 模块版本。`Input.SHA256` 对应实际比较的文件快照。PDF 内部字节和元数据不参与 `equal`，仅所选页的文字、页序、尺寸、旋转及已启用的视觉结果参与判定。`size_changed` 包括旋转变化。PDF 不使用 OFD 包内文件与 XML 比较字段。

未启用画面比较时，`Comparison.CoverageWarnings` 标明未覆盖的画面及当前忽略规则下无可比较文字的选中页，HTML、文本与 Markdown 在结论旁显示，JSON 字段为 `coverage_warnings`。这些说明不改变当前规则下的 `equal`，也不把被忽略的文字误认成缺少文字层。HTML 可在已有页面预览上框选忽略区域、复制或下载完整参数；修改草稿后需重新比较。

输入复制到 `TempDir` 下的新目录，空值使用系统临时目录；始终保留调用方输入，结束或失败后清理快照。默认每份输入 512 MiB、10000 页，每页文字坐标输出 8 MiB；嵌入的 `Options` 提供累计报告、预览与像素预算。多目标顺序处理并可缓存基准页。取消和超时保留标准上下文错误的可识别性。

`PDFOptions.OnProgress` 接收同步的 `PDFProgress` 通知，`Stage` 为 `tools`、`snapshot`、`inspect`、`text`、`compare` 或 `render`；`Path` 保留调用方原始输入路径，`Page` 保留原始页码，`Pages` 是文档总页数，未知时为 0。选页后不将页码重新编号；缓存命中的基准页不再发送渲染事件。回调应快速返回，多次并行比较共用回调时须同步共享状态。API 超时由调用方使用 `context.WithTimeout` 控制。

PDF 文字提取没有 OCR，扫描件依靠画面；加密文档需先解密。工具安装、CLI 模式、忽略规则、JSON 含义与完整限制见 [pdf-compare](../../cmd/pdf-compare/README.md)。

`PDFOptions.Structure: true` 启用对象和绘图指令比较，进度会增加 `structure` 阶段。Go 调用可读取 `Comparison.PDFStructure.Equal` 和 `*Comparison.AllChecksEqual`，后者汇总现有页面结果和结构结果。两个字段仅在启用时提供。`PageChange.PDFStructure` 保存本页的指令和字段差异。流及资源字段明细保存在本次目标比较的 `Sources` 和 `ResourceChanges`，页内引用编号从 1 开始。配置忽略区域时仅提供逐页结构结论。使用示例与预算见 [PDF 指令和资源对照](../../cmd/pdf-compare/README.md#pdf-指令和资源对照)。
`PDFOptions.PreviewUnchanged` 可为画面一致的配对页保留基准缩略图（长边最多 640 像素），使用同一预览预算。结构报告的 `CreationDateOnly` 仅在确定两个文件除了所定位的创建时间之外逐字节相同时提供。
