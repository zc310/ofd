# pdf-compare

比较两份或多份 PDF，支持合同／报告审阅及 PDF 生成、转换和渲染回归。各目标分别与选定基准比较，输入只读。

HTML 报告与 PageDiff 原生界面共用 MyGo i18n 消息目录，命令行默认导出简体中文；Go API 可通过 `compare.Options.Language` 选择繁体中文（`zh-Hant`，亦接受 `zh-TW`、`zh-HK`、`zh-MO`）或英文（`en`）HTML，包括离线交互提示。文档原文和底层诊断保持原样，比较规则及 JSON 机器值不随显示语言变化。

## 安装与运行

Go 工具链要求见根目录 `go.mod`。构建随 `make build-tools`，单独打包使用 `make package-pdf-compare`。

```bash
go install ./cmd/pdf-compare
```

文档检查使用 pdfcpu。默认后端为 Poppler，需要 PATH 中的 `pdftotext`；视觉比较还需要 `pdftoppm`。Ubuntu/Debian 安装 `poppler-utils`，macOS 可用 `brew install poppler`；Windows 使用适配本机的 Poppler 程序并将其 `bin` 目录加入 PATH。工具包不捆绑 Poppler。显式指定 `--pdf-backend pdfium` 使用程序内嵌的 PDFium WebAssembly，无需安装外部 PDF 工具或原生 PDFium 动态库。一次比较的文字与画面固定使用所选后端，失败直接报错，不自动切换。报告记录 `pdf.backend` 和实际后端实现版本；PDFium 使用 go-pdfium 模块版本标识，不再记录 `pdfinfo` 版本。

```bash
mkdir -p /tmp/ofd/pdf-compare

# 审阅：内容配页、文字变化位置、视觉区域、离线交互报告
pdf-compare -o /tmp/ofd/pdf-compare/review.html original.pdf revised.pdf

# 使用内嵌 PDFium，同时替换文字提取与渲染路径
pdf-compare --pdf-backend pdfium \
  -o /tmp/ofd/pdf-compare/pdfium.html original.pdf revised.pdf

# 一次比较同时输出 HTML 和 JSON，回归模式有差异时返回 1
pdf-compare --profile regression \
  -o /tmp/ofd/pdf-compare/regression.html \
  --json-output /tmp/ofd/pdf-compare/regression.json baseline.pdf actual.pdf

# 大文档显示进度，总处理时间限制为 5 分钟；进度写 stderr
pdf-compare --progress --timeout 5m \
  -o /tmp/ofd/pdf-compare/review.html original.pdf revised.pdf

# 多个目标与第二份输入比较
pdf-compare --baseline 2 --format json revised.pdf baseline.pdf final.pdf

# 忽略所有页面顶部 15 mm 的日期区；坐标为可见页面左上角
pdf-compare --ignore-region "0:0,0,210,15" \
  -o /tmp/ofd/pdf-compare/ignore-header.html original.pdf revised.pdf

# 选页，并手工修正对应关系；映射使用原始页码
pdf-compare --pages "1-3,5" --page-map "2:3,3:2" \
  -o /tmp/ofd/pdf-compare/mapped.html original.pdf revised.pdf

# 仅比较文字、页序、尺寸和旋转，省略视觉渲染
pdf-compare --visual=false --format text original.pdf revised.pdf
pdf-compare --visual=false --format markdown original.pdf revised.pdf
```

源码运行时使用 `go run ./cmd/pdf-compare` 替换程序名。CI 请使用构建后的程序，因为 `go run` 会包装非零退出码。

## 比较模式

| 规则 | `review`（默认） | `regression` |
|---|---|---|
| 页面配对 | `auto`：唯一相同文字、相似文字、顺序兜底 | `number`：按选中页面顺序配对 |
| 提取文字 | 保留段落，合并段内换行；中文跨行直接连接 | 保留段落与提取出的行边界 |
| 默认 DPI | 96 | 144 |
| 每通道像素容差 | 0 | 0 |
| 差异退出码 | 默认仍返回 0 | 默认有差异返回 1 |

`--page-match`、`--dpi` 和 `--fail-on-difference` 的显式值覆盖模式默认值。两种模式都保留数字、标点及词内字符，不执行业务语义推断。容差只影响视觉比较，文字与页面几何变化独立参与判定。

Poppler 使用自身版面分析提供段落与词边界；PDFium 使用结构化字符及坐标重建词、行和段落。段落之间使用空行，同行词间保留分隔。审阅模式合并段内换行：相邻端点涉及中日韩文字时直接连接，其余使用一个空格。JSON 的 `text_normalization` 分别为 `paragraphs` 和 `paragraphs_and_lines`。不同后端的阅读顺序、分词和抗锯齿可能不同，回归比较应固定后端。

`auto` 复用 OFD 比较器的有界页面匹配：文字相似度使用前 4096 个非空白字符，相邻定位点限定搜索范围，最多 400 万搜索工作量。报告列出每次配对的依据，对顺序兜底提示人工复核。扫描件、重复页眉、相同或大幅重写页面可能配错；可通过 `--page-map` 修正，HTML 也能编辑并导出映射参数。编辑器生成参数后需重新运行，保留原模式、容差和忽略规则。

## 报告与结果含义

- HTML 是无网络依赖的单文件，支持变化页过滤、逐处导航、左右对照、局部放大与同步滚动、透明叠加，以及页映射编辑。删除文字标红，新增文字标绿；图上的红框／绿框定位变化词的完整边界，不代表逐字精确几何边界。
- JSON 复用 `pkg/compare` 的 `schema_version: "1"`，顶层 `pdf` 记录模式、文字归一化规则、工具版本、平台、字体目录摘要、资源限制和忽略规则。`inputs[].sha256` 标识实际比较的只读快照，`pages[].rotation` 为页面旋转角度，`text_regions[].bounds_mm` 为文字变化位置，单位毫米。`comparisons[].coverage_warnings` 说明未比较的画面及无可比较文字的选中页，不改变当前规则下的 `equal`。

四种报告格式还保存统一的 `environment`：平台、Go 版本、可用的程序构建提交、实际后端实现版本及渲染器。系统可运行 `fc-list` 时记录 Fontconfig 版本、完整字体家族／样式清单与 SHA-256；原 `pdf` 环境字段保持语义，字体摘要与新字段一致。HTML 展开“渲染环境”及“可用字体清单”即可离线查看。字体清单不可用时会注明原因并继续比较；清单不是实际使用记录，摘要不包含字体文件字节或匹配配置。复现时还需固定输入、字体文件、构建和参数；环境清单计入报告预算。
- `equal` 和 `pages_equal` 表示所选页面在当前规则下文字、可见页面尺寸、旋转、页序及已启用的画面相同。`size_changed` 同时涵盖旋转变化。PDF 文件字节、压缩、对象编号、元数据与时间戳不参与此判定；元数据仅展示供审阅。
- 使用 CropBox 和页面旋转确定可见范围。像素坐标以渲染后的页面左上角为原点，区域使用半开区间 `[x0,y0,x1,y1)`；文字及忽略区域坐标使用同一原点，单位毫米。字体目录摘要仅覆盖 Fontconfig 的家族和样式列表，不校验字体文件字节；未安装 Fontconfig 时明确标记未获取。
- `--ignore-region "页码:x,y,宽,高"` 可重复。页码 0 应用于所有页面，其他值是各输入的原始页码。区域内画面遮为白色，中心落在区域内的整个词从文字比较中移除。忽略区域会改变相同判定，报告保留规则；图像预览也使用遮盖后的页面。
- `--min-region-pixels` 仅过滤视觉区域展示，不改变变化像素统计和相同判定。每页最多展示 200 个视觉区域，截断时明确标记；大片文字改写可能回退为完整变化段落。
- `--pages` 分别应用于每份输入，未选中的页面不提取文字或渲染；超出页数的部分忽略，但某份输入一页未选中时返回错误。范围外内容不参与 PDF 比较判定。

没有文字层的页面仍可通过画面比较。`--visual=false` 时结论仅覆盖提取到的文字和页面几何，不能检查扫描内容、图片或其他图形。HTML、文本和 Markdown 在比较结论旁标明“未检查画面”，列出当前忽略规则下无可比较文字的原始页码；这也可能由忽略区域移除了全部文字造成，不代表已确认是扫描件。本版不执行 OCR；文字顺序与分栏依赖所选后端的提取结果，复杂分栏或旋转文字仍需结合画面复核。视觉比较包含所选后端支持的批注和表单外观，书签、附件、签名有效性和批注语义尚不比较。加密 PDF 须先解密。

## PDF 指令和资源对照

Linux 桌面也可使用 [PageDiff](../pagediff/README.md)。启用结构比较后，如果能定位活动 Info 字典中的直接创建时间串并确认其余文件字节完全一致，报告会显示 `/Info/CreationDate` 的前后值。JSON 字段为 `pdf_structure.creation_date_only`。该信息不影响回归退出码。

```bash
mkdir -p /tmp/ofd/pdf-compare
pdf-compare --structure --profile regression --pages 1-3 \
  -o /tmp/ofd/pdf-compare/structure.html \
  --json-output /tmp/ofd/pdf-compare/structure.json baseline.pdf actual.pdf
```

`--structure` 读取同一份快照中已配对页面的有效页面框、旋转、UserUnit、绘图指令及其使用的字体、图片、遮罩和 Form 等资源，并汇总整份文档的字体清单：页面 `/Resources/Font`（含未被操作符引用）、批注外观 `/AP`（含 `/N`、`/D`、`/R` 状态子字典）、Form XObject 与平铺图案资源中的字体都会登记，按规范化名称和内嵌程序摘要配对，检查名称、子集前缀、是否内嵌、内嵌文件类型、解码字节数和 SHA-256。HTML 在每组页面显示字段值、按指令对齐的左右视图和源流详情，结构概览另展示字体清单。流显示对象引用、过滤器、存储长度、载荷长度和 SHA-256。绘图流可查看前 4096 字节的转义原文。指令预览限每个程序 4000 行、256 KiB，判定使用全部指令。文字、Markdown 和 JSON 也提供结构结果。

相同数值的不同写法、指令间空白、对象重编号和普通无损重压缩可以得到相同结构。资源在各页面和 Form 的作用域内按类别及首次使用顺序配对。JPEG、JPX 和 JBIG2 图像比较编码数据和解释参数。除字体外的未使用资源、文档元数据、书签、历史修订和签名验证不在页面结构范围内；字体清单最多保留 200 项，超出时标记 `fonts_truncated`；`font_changes` 仍统计全部变化。Type3 字形过程和 AcroForm 默认资源不纳入字体清单。

`equal` 和 `pages_equal` 表示现有页面检查。启用结构检查时，`comparisons[].pdf_structure.equal` 表示所选页结构相同，`all_checks_equal` 汇总全部启用的检查，差异退出码按这个汇总值判定。`file_bytes_equal` 比较整份文件摘要。配合 `--ignore-region` 时结构仍覆盖整页，包括框内差异，四种报告都隐藏结构明细。`--visual=false` 可跳过画面渲染。

结构读取的单流解码和页面合并内容上限为 32 MiB，每份输入的遍历深度上限为 64，最多遍历 100 万个对象和字段，每个内容程序最多读取 200 万个词法单元。另有每份输入 512 MiB 累计分析预算，覆盖解码、存储字节、指令和字段工作量。超限或解析失败返回 3。

## 在 HTML 中框选忽略区域

展开“框选忽略区域并导出 --ignore-region”，开启框选，在基准或当前页面预览上拖动矩形；支持鼠标、触摸和反向拖动，Esc 取消本次框选。坐标自动换算为旋转后可见页面的毫米坐标，新区域向外取整到 0.001 mm。可以逐项移除，或恢复报告原规则。

新区域默认应用于图中的原始页码，也可选择全部页面。指定页码会对每份输入的同页码生效；配对两侧页码不同时，可分别框选，或选择全部页面。框选使用报告中已有的页面预览；未启用视觉比较或没有页面预览时不能框选。

复制或下载的参数包含原有规则和新增区域。用它替换原命令中的全部 `--ignore-region`，保留原 PDF 后端、模式、选页、页映射和容差，再重新运行。编辑器只保存当前目标的草稿，当前报告结论不会即时重算；刷新后恢复原规则。

## 选项

| 选项 | 默认值 | 说明 |
|---|---|---|
| `-o, --output` | stdout | 主报告路径；`-` 写标准输出 |
| `--format` | 按扩展名推断 | `text`、`markdown`、`json`、`html`；stdout 默认 text |
| `--json-output` | 无 | 额外 JSON 文件，同一次比较生成 |
| `--profile` | `review` | `review` 或 `regression` |
| `--pdf-backend` | `poppler` | `poppler` 或 `pdfium`，文字和画面共用，不自动回退 |
| `--baseline` | 1 | 基准在位置参数中的序号，从 1 开始 |
| `--page-match` | 按模式 | `auto` 或 `number` |
| `--page-map` | 无 | 例如 `2:3,4:5`，仅适用于 `auto` |
| `--pages` | 全部 | 例如 `1-3,5`，页码从 1 开始 |
| `--visual` | true | 同时比较画面 |
| `--structure` | false | 检查所选页面的 PDF 指令、属性及引用资源 |
| `--dpi` | 按模式 | 范围 10–300 |
| `--pixel-tolerance` | 0 | RGB 每通道差值容差，0–255 |
| `--min-region-pixels` | 1 | 视觉区域展示阈值 |
| `--ignore-region` | 无 | 可重复，`页码:x,y,宽,高`，毫米 |
| `--max-input-bytes` | 536870912 | 每份 PDF 字节上限 |
| `--max-text-bytes` | 8388608 | 每页文字提取输出上限；Poppler 计算坐标 XML，PDFium 计算字符 UTF-8 及重建文字 |
| `--max-pages` | 10000 | 每份 PDF 页数上限，最多 10000 |
| `--max-page-pixels` | 10000000 | 单页及配对范围像素上限 |
| `--max-total-pixels` | 1000000000 | 累计实际渲染像素上限 |
| `--baseline-cache-bytes` | 67108864 | 多目标基准页缓存；-1 禁用，0 使用默认值 |
| `--max-preview-bytes` | 67108864 | 累计编码后 PNG 字节上限 |
| `--max-report-bytes` | 268435456 | 报告数据和每份实际输出字节上限 |
| `--fail-on-difference` | 按模式 | 有差异返回 1，可显式设为 false |
| `--progress` | false | 向 stderr 显示原始文件路径、页码和阶段，stdout 保留报告 |
| `--timeout` | 0 | 比较及报告写入总超时，例如 `30s`、`5m`；0 不限制，负数无效 |
| `--version, -v` | | 输出仓库统一版本 |
| `--help, -h` | | 输出帮助 |

资源限制的 0 使用 API 默认值，负数无效，缓存的 -1 除外。逐页提取文字和渲染，顺序处理各目标；基准和当前目标持有独立临时快照，结束或失败后清理。累计报告预算也计算文字坐标的估算内存；这些限制不等同于整个进程、WebAssembly 或外部 Poppler 的峰值内存限制。可用 Ctrl+C 取消，或用 `--timeout` 终止超时任务与正在运行的 PDF 后端；超时返回 3，未完成的文件报告不会替换已有报告。Go API 使用上下文设置超时。

文件报告先写同目录临时文件，生成成功后替换，禁止覆盖任一输入或其软／硬链接。主报告与额外 JSON 必须使用不同路径，父目录中的符号链接也参与冲突检查。额外 JSON 先于主报告写入，每份文件独立替换；主报告写入失败时，已完成的 JSON 可能保留。分享报告前按实际需求设置忽略区域，报告可能包含文档文字与页面图像。

## 退出码

| 退出码 | 含义 |
|---|---|
| 0 | 报告成功，或输出帮助／版本；未启用差异失败时允许存在差异 |
| 1 | 报告已成功输出，启用了差异失败并发现差异 |
| 2 | 参数、格式或输出路径冲突 |
| 3 | 工具缺失、读取、解析、渲染、预算、取消、超时或报告写入失败 |

Go 接口见 [`pkg/compare`](../../pkg/compare/README.md#pdf-比较)。
