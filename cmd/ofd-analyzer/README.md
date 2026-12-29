# ofd-analyzer

`ofd-analyzer` 分析 OFD 的文档结构、页面、资源、附件、注解、签名和引用关系，
支持目录树及文本、Markdown、JSON、OFD、PDF、XLSX 报告，适合文档排查和资源审计。

结构分析不执行 XSD 或文档规范校验；需要规范校验时使用
[`ofd-validator`](../ofd-validator/README.md)。

使用本工具处理文档前，请阅读项目根目录的 [免责声明](../../DISCLAIMER.md)。分析结果不构成法律、合规、审计或安全结论。

[快速开始](#快速开始) · [命令选项](#命令选项) · [报告](#报告) · [退出码](#退出码)

## 快速开始

```text
ofd-analyzer [选项] input.ofd
```

```bash
# 默认输出纯文本
ofd-analyzer document.ofd

# 保存 JSON、Markdown 或 Excel 报告，格式按扩展名推断
mkdir -p /tmp/ofd/analyzer
ofd-analyzer --pretty -o /tmp/ofd/analyzer/report.json document.ofd
ofd-analyzer -o /tmp/ofd/analyzer/report.md document.ofd
ofd-analyzer -o /tmp/ofd/analyzer/report.xlsx document.ofd

# 生成带目录树的 PDF 报告；字体必须支持中文
ofd-analyzer --tree --font /path/to/cjk-font.ttf -o /tmp/ofd/analyzer/report.pdf document.ofd

# 查看帮助或跳过可选分析
ofd-analyzer --help
ofd-analyzer --no-annotations --no-signatures document.ofd
```

未指定 `-o` 或输出路径为 `-` 时，报告写入标准输出；错误及诊断写入标准错误。
报告不能覆盖输入 OFD 文件。

## 安装与构建

在项目根目录执行：

```bash
mkdir -p /tmp/ofd/tools
go build -o /tmp/ofd/tools/ofd-analyzer ./cmd/ofd-analyzer
```

需要 Go 1.27 或更高版本。也可直接安装 `main` 分支版本或当前检出的源码：

```bash
# 远程 main 分支
go install github.com/zc310/ofd/cmd/ofd-analyzer@main
# 当前本地检出：在仓库根目录执行
go install ./cmd/ofd-analyzer
```

程序安装到 `GOBIN`，未设置时为 `$(go env GOPATH)/bin`；请确保该目录位于 `PATH` 中。

也可以构建独立安装包：

```bash
make package-analyzer
```

安装包输出到 `dist/ofd-analyzer-<GOOS>-<GOARCH>.zip`。

## 命令选项

| 选项                             | 默认值   | 说明                                                    |
|----------------------------------|----------|---------------------------------------------------------|
| `-o`, `--output PATH`            | 标准输出 | 报告输出路径，使用 `-` 输出到标准输出                   |
| `--format FORMAT`                | `text`   | 报告格式：`text`、`markdown`、`json`、`ofd`、`pdf` 或 `xlsx`；未显式指定时可根据输出扩展名自动推断 |
| `--font PATH`                    | 自动     | OFD/PDF 报告使用的中文 TTF、OTF 或 TTC 字体文件 |
| `--theme NAME`                   | `fluent2` | OFD/PDF 主题：`fluent2`、`material`、`material2`、`material3`、`carbon` 或 `bootstrap5` |
| `--signature-uid ID`             | 空       | SM2 签名用户标识；为空时使用默认 UID                    |
| `--signature-format`             | 自动     | SM2 签名值格式：`auto`、`der` 或 `raw`                  |
| `--signature-roots`              | 空       | PEM 信任根文件；指定后执行证书链校验                    |
| `--signature-crls`               | 空       | 离线 PEM/DER CRL 文件；指定后执行证书吊销校验           |
| `--signature-revocation-issuers` | 空       | 验证 CRL 签名使用的 PEM 签发者证书文件                  |
| `--pretty`                       | 关闭     | 缩进 JSON 输出                                          |
| `--no-templates`                 | 关闭     | 跳过模板定义、引用和 PageRes 资源分析，但保留模板元数据 |
| `--no-annotations`               | 关闭     | 跳过注解及 Appearance 分析                              |
| `--no-signatures`                | 关闭     | 跳过签名清单分析                                        |
| `--tree`                         | 关闭     | 输出 OFD ZIP 包目录结构                                 |
| `--fail-on-warning`              | 关闭     | 有警告时返回退出码 `1`                                  |
| `--version`                      | 关闭     | 输出 analyzer 版本                                      |
| `-h`, `--help`                   | 关闭     | 显示命令帮助                                            |

## 报告

所有格式共用同一份分析结果，包含统计汇总、结论摘要、检查阶段、结构化诊断和各类明细。
完整引用关系可从 JSON 或 XLSX 取得。

| 格式 | 输出扩展名 | 用途 |
|---|---|---|
| `text` | `.txt` | 终端查看 |
| `markdown` | `.md`、`.markdown` | 阅读和归档 |
| `json` | `.json` | 脚本和程序处理；`--pretty` 启用缩进 |
| `ofd` | `.ofd` | 带嵌入字体、分页、大纲和页码的报告 |
| `pdf` | `.pdf` | 可搜索的矢量 PDF，与 OFD 共用版式 |
| `xlsx` | `.xlsx` | Excel 筛选和二次处理 |

未指定 `--format` 时按输出扩展名推断；显式格式优先。
标准输出、无扩展名或未知扩展名默认使用 `text`。

### OFD/PDF 字体与版式

默认采用 Fluent 2 主题和 A4 页面，状态提示、摘要、检查阶段与诊断明细分区显示。
长表格重复表头，诊断和字体明细优先整行换页，超高行可跨页续排；末尾警告和错误仅补充未被同级结构化诊断覆盖的消息，
不改变原始报告数据或汇总计数。字体明细展示名称、嵌入状态、样式和使用次数；
未嵌入不代表字体缺失，也不表示已找到可用系统字体。

`--font` 支持中文 TTF、OTF、TTC，省略时自动查找中文系统字体；缺少可用字体时输出失败。
长路径自动换行，控制字符、非法 XML 字符和缺字显示为可见 Unicode 转义。
字体子集、粗体选择和主题说明见 [`pkg/report`](../../pkg/report/README.md)。
`--font`、`--theme` 仅适用于 OFD/PDF；未知主题或用于其他格式会返回退出码 `2`。

OFD/PDF 报告用键值表列出文件信息，随后展示页面、对象、文字字符和字体数量。
资源与引用表按类别分行，数值右对齐，末行展示分析结果中的全部资源统计。

### 包目录树

`--tree` 附加包内路径树，在 JSON 中对应 `package.tree`。目录优先并按名称排序，
文件节点包含类型和解压后大小；XML 节点及文件引用关系单独分析。

OFD/PDF 使用浅灰圆角背景、矢量虚线树枝和可搜索名称，类型、大小等信息用小号灰字显示；
长名称自动换行，跨页时每页独立绘制背景。文本、Markdown 和 XLSX 使用文字连接符。

### JSON 字段与状态

`schema_version` 为 `1`。`status` 表示分析是否执行完整，不表示文档符合规范：

| 状态 | 含义 |
|---|---|
| `complete` | 已启用阶段执行完成 |
| `partial` | 部分内容无法读取或分析 |
| `failed` | 无法开始分析 |

缺失资源或附件大小不符通过诊断报告，不自动将分析状态设为 `partial`；
用户关闭的阶段为 `skipped`，不影响其余阶段。`package` 完成仅表示入口读取和包统计完成。

| 字段 | 内容 |
|---|---|
| `conclusions` | 中文结论摘要；自动化处理应读取诊断代码 |
| `stages` | 阶段名称 `name`、执行状态 `status` 和可选说明 `reason` |
| `diagnostics` | `code`、`severity`、`stage`、`message` 及来源定位 |
| `actions` | URI 原值、解析结果、触发事件和来源 |
| `resource_audit` | 资源依赖闭包、检查范围和完整性 |

阶段包括 `package`、`documents`、`pages`、`resources`、`templates`、`attachments`、
`annotations`、`signatures`、`actions`；阶段状态为 `complete`、`partial`、`failed` 或 `skipped`。
诊断级别为 `info`、`warning`、`error`，定位字段包括 `document_index`（从 0 开始）、
`page_number`（全局页码，从 1 开始）、`object_id`、`file`、`location`、`basis`。
`location` 是 XML 元素路径，静态动作使用同名兄弟序号定位，不是源文件行号。
URI 字段包括 `uri`、`base`、`resolved_uri`、`scheme`、`external`。

### XLSX 明细

工作簿包含「汇总」「文档体」「页面」「资源」「附件」「注解」「签名」「目录树」「文件引用」
「ID 引用」「结论摘要」「检查阶段」「结构化诊断」「URI 动作」「资源可达性」等工作表；
明细页提供自动筛选和冻结表头。

## 统计与资源审计

`resources` 是所有资源类别的总汇总，包含图片、字体、绘制参数、复合图元、颜色空间、模板和 Pattern；
各资源类别也通过对应的独立字段提供详细统计。字体专用字段为 `embedded`，绘制参数专用字段为
`inheritance_cycles`，不会出现在其他资源类别中。

模板、复合图元和 Pattern 的内部对象只用于资源依赖审计，不会重复计入页面对象和文字汇总。
使用 `--no-templates` 时，模板定义、页面模板引用和模板 `PageRes` 资源均不参与分析，但文档体中的 `template_count` 和文档到模板文件的结构引用仍会保留。

绘制参数统计包括定义数、引用次数、唯一引用数、无法解析引用数和 `Relative` 继承循环数；引用次数包含
页面、模板、注解对象以及绘制参数继承产生的引用。

页面对象按 `Layer.Items` 的文档顺序递归统计。模板和注解 Appearance 的对象、文字及资源统计分别记录，不会混入普通页面对象。
字符统计同时提供 Unicode code point、UTF-8 字节、空白字符和 glyph 数量。

### 资源依赖审计

`resource_audit` 的 `nodes` 使用文档体作用域键（如 `doc[0]/font:3`）；`declared` 表示存在定义，
`reachable` 表示从页面、文档/页面动作、大纲或已启用的注解入口可达。
`edges` 的 `from`、`to` 表示依赖方向，`root=true` 表示来源是入口文件而非资源定义。
JSON 保留完整节点和边，其他报告展示检查范围、未观测到可达引用的资源以及可达但缺少定义的引用。

依赖遍历涵盖模板、复合图元、Pattern 单元、绘制参数 `Relative` 继承、颜色空间（含渐变颜色）、
图片替代/遮罩、缩略图、裁剪文字及音视频动作引用；按文档体隔离相同 ID，使用访问集合处理循环引用，
不会因孤立资源互相引用就将它们视为已使用。依据为 GB/T 33190—2016 第 8.3、9、13 章及相应引用属性。

`resource_audit.status` 为 `complete` 或 `partial`；关闭模板/注解或相关内容无法分析时，标为 `partial`。
`unobserved` 是未观测到可达引用的已声明节点数；各资源汇总的 `unused` 按同一闭包统计定义数量。
已有 `references`、`used`、`unique_used` 是结构扫描引用计数，不替代递归可达性结论。
可达引用没有定义时产生 `resource.unresolved_dependency` 警告。
审计不展开签章嵌套文档或任意扩展格式；未观测到引用仅是检查范围内的发现，**不能据此直接删除资源**。

### 附件大小

`declared_size_kb` 保留标准声明的 KB 数值，`actual_size` 为字节。
依据 GB/T 33190—2016 第 20.2 节表 73，`size_check` 为 `match`、`mismatch`、`invalid`
或 `not_checked`。标准未规定 KB 换算和舍入精度；工具按 1024 字节/KB 换算，
允许 0.5 字节浮点误差，不额外容忍整数 KB 舍入。
缺少声明或文件时不比较；负值、非有限数视为无效声明。非有限数不写入 `declared_size_kb`，
原值保留在诊断中。大小不一致和无效声明分别产生 `attachment.size_mismatch`、
`attachment.size_invalid` 警告。

### URI 动作

依据 GB/T 33190—2016 第 14.4 节表 56，沿结构引用检查文档动作、大纲、页面、资源定义及
已启用的模板和注解，不扫描附件或孤立 XML，也不执行动作或访问网络。
纯片段引用不计为外部目标；非空路径、查询、主机或 scheme 计为外部目标，
包含没有 Base 的相对路径。正常 URI 产生 `action.uri` 或 `action.external_uri` 信息诊断；
URI/Base 解析失败产生 `action.invalid_uri` 警告，外部地址本身不使文件被判非法。

## 签名验证

签名报告中的 `validation` 给出完整状态 `valid`、`invalid` 或 `incomplete`，
以及逐项 `checks`（`code`、`status`、`message`）。各报告格式均展示完整结论。
缺少证书信任、吊销证据、印章状态或无法确认保护范围时，不会报告完整通过。

普通 `Type=Sign` 验证 SM2/SM3 SignedData 或 RSA/ECDSA CMS；`verification_valid`
表示单层数学签名，`outer_verification` 记录证书与签名结果。SES 签名还报告印章内部签名、
外层签名和 `TBS_Sign.DataHash`。报告保留印章信息、算法 OID、签名编码格式及各个
`Reference` 的文件存在性、期望摘要、实际摘要和匹配结果；数学签名通过不等于完整验证通过。

证书有效期按签名时间检查，默认不加载系统根证书，证书信任显示为“未校验”。
`--signature-roots` 可指定信任根；`--signature-crls` 和 `--signature-revocation-issuers`
用于离线 CRL 吊销校验。工具不访问证书中的 CRL 地址，缺少匹配 CRL 时状态为“未知”。
SM2 支持默认或自定义 UID，以及 DER `SEQUENCE {r,s}`、64 字节 `r||s` 签名编码。
完整验证配置见 [`pkg/sign.Verify`](../../pkg/sign/README.md#完整验证)。

## 加密文档

GM/T 0099-2020 加密包会报告“已加密且未解锁”。可见元数据检查成功时状态为 `partial`，
元数据也无法检查时为 `failed`；CLI 退出 `1`。JSON 的可选 `encryption` 字段提供
加密操作、接收者和可读映射。页面、资源、目录树和签名未分析时，不能把统计零值解释为原文没有内容。

Go API `Analyze` 同时返回可用 `errors.Is(err, crypt.ErrLocked)` 判断的错误。
它也接受完整解锁的 `crypt.View`，通过独立租约读取逻辑内容并保留
`encryption.state=unlocked`；部分视图仍返回 `ErrLocked` 和 `partial`。
视图的压缩统计属于逻辑视角，不能代替原始 ZIP 的压缩大小。
格式约定与限制见 [OFD-CRYPTO.md](../../docs/OFD-CRYPTO.md)。

## Go API

`analyzer.RenderOFD(writer, result, analyzer.DocumentOptions{Font: fontPath})`、
`analyzer.RenderPDF(writer, result, analyzer.PDFOptions{Font: fontPath})` 可直接输出报告；
`analyzer.BuildReport(ctx, result, options)` 返回已分页的 `creator.Document`。
`DocumentOptions.Theme` 和 `PDFOptions.Theme` 与 `--theme` 使用相同名称，空值默认 `fluent2`。
其他业务报告可复用 [`pkg/report`](../../pkg/report/README.md) 的排版、字体和输出能力。

## 退出码

- `0`：分析完成；默认情况下存在警告仍返回 `0`。
- `1`：OFD 无法分析，或指定 `--fail-on-warning` 且报告包含警告。
- `2`：命令参数、输入文件、报告输出路径无效，或报告生成、写入失败。

## 截图

![ofd-analyzer Markdown 报告](https://github.com/zc310/ofd/releases/download/v0.1.4/ofd-analyzer-markdown.png)
