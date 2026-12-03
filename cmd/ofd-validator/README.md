# ofd-validator

`--gmt0099` 显式启用 GM/T 0099-2020 附录 B/D 的签名与完整性清单扩展 XSD。
默认基础 GB/T 33190 模式保持独立；XSD 通过不代表清单可信或没有夹带。
`--check-signatures` 按签名列表 Type 验证 SES 或普通 SM2/RSA/ECDSA SignedData，并检查 Relative
基础签名；缺少信任/状态证据仍为未完成。带证据的完整性协议验证使用
[`ofd-crypt integrity verify`](../ofd-crypt/README.md)。

Go API 的 `Validate(ctx, view, name)` 接收完整解锁视图时，物理签名的引用和摘要在原始密文包
上检查，页面、资源和文档引用在解密视图上检查。设置 `WithSignatureVerification` 后，
外签也执行完整验签；`signature.physical.*` 表示已确认失败，
`signature.incomplete.physical.*` 表示缺少证据。物理范围失败不会被逻辑文档校验覆盖。
`--gmt0099` 的 Provider 扩展按图 B.2 接受 `ExtendData` 子元素，不接受同名属性。

`--custom-tag-type-id` 显式启用 GB/T 33190—2016 表63及 GB/T 36905—2018 第6章的
TypeID 标引形式（如 `TypeID="cert"`），不修改默认附录A的 NameSpace 模式。
支持 TypeID、NameSpace 或两者同时存在，并检查至少一个非空标识；
缺少标识报告 `semantic.custom_tag_identifier_missing`，跳过 XSD 时仍执行该语义检查。
该开关不执行完整电子证照合规检查：元数据、证照标识、签署机构授权、
锁定签名及 GM 码尚不在此开关的检查范围。标引业务 XML 也不按行业 Schema 校验。
Go API 对应 `validator.WithCustomTagTypeID(true)`。

```bash
ofd-validator --custom-tag-type-id --format json certificate.ofd
```

`--certificate-metadata` 显式检查 GB/T 36903/36904/36905 的基础元数据本地格式，
同时接受 TypeID 标引。检查必选项、英文名/短名重复、标识结构及 MOD 37,36 校验位、
类型/颁发机构与标识的一致性、`^` 多值项数、可解释日期及“长期”。
它不要求目录中的全部字段，不从页面或业务 XML 补齐元数据；结构模式也执行。
Go API 为 `validator.WithCertificateMetadata(true)`；单独 TypeID 开关的范围不变。
报告新增 `certificate_metadata` 检查项、`certificate.metadata.*` 问题码和
`certificate.scope` 范围提示；未知日期表达报告警告而非推断无效。

```bash
ofd-validator --certificate-metadata --format json certificate.ofd
```

GB/T 36904 的根代码为 `1.2.156.3005.2`，不接受 GB/T 36905 附录中的 `3003`。
GB/T 36904 附录A把校验值22写成 `L`，按正文算法的字符表应为 `M`；
本实现按正文算法检查，不改写文件。机构代码目前只检查长度和字符集，
不检查 GB 32100 校验位、登记、唯一性、授权、行业数据、加注件条件、锁定签名或 GM 码。
详见 [证照库范围与标准差异](../../pkg/certificate/README.md)。

`ofd-validator` 是用于校验 OFD 文件包完整性和规范性的命令行工具，并将校验结果生成文本、Markdown、
JSON、OFD、PDF 或 XLSX 报告。它适合文档排查、兼容性检查、问题归档以及 CI 自动化校验。

使用本工具处理文档前，请阅读项目根目录的 [免责声明](../../DISCLAIMER.md)。校验通过不代表文件内容真实、完整、可信或具有法律效力。

## 功能

- 校验 ZIP 容器、路径穿越、重复条目、条目数量和解压大小限制。
- 分别限制 ZIP 原始输入大小、单个条目解压大小和整个包解压后的总大小。
- 解析 XML，并校验根元素、OFD 命名空间、节点数量和嵌套深度。
- 使用内置 XSD 校验 OFD、Document、Page、Res、Signature 等 XML 文件。
- 校验 OFD 包内的文档、页面、资源、附件、注解和签名文件引用。
- 校验 OFD 对象 ID 的重复声明和未解析引用。
- 校验签名摘要，支持 MD5、SHA1、SHA256、SHA384、SHA512、SM3 和 SM3 OID `1.2.156.10197.1.401`；内置 XSD 支持 SHA-2/SM3 扩展。
- 可扫描未被主引用链直接引用的 OFD 命名空间 XML；外部命名空间 XML 内容不会参与 OFD
  引用和语义检查。
- 输出中文文本、Markdown、JSON、OFD、PDF 和 XLSX 报告。
- OFD/PDF 默认共用 flow Fluent 2 主题，嵌入中文字体，支持章节大纲和跨页表格，每页底部显示页码，例如 `第 1 页 / 共 3 页`。
- OFD/PDF 的校验状态使用带矢量图标和左色条的提示框：通过为绿色，含警告或检查不完整为橙色，失败为红色；提示框说明本次检查范围，未执行项不代表通过。
- OFD/PDF 的问题明细以四列表格展示序号、级别／阶段、文件／XML 路径及问题说明，前两列水平居中；长明细可跨页续排并重复表头，说明包含代码、依据和提示。

报告包含输入文件、检测时间、校验状态、错误和警告汇总、各校验阶段状态，以及每条问题的严重级别、
校验阶段、错误代码、文件位置和 XML 路径等详细信息。JSON 报告保留机器可读字段，并提供对应的中文
标签，适合 CI 和脚本处理；Markdown、OFD 和 PDF 报告适合归档和阅读。

## 截图

### Markdown 报告

![ofd-validator Markdown 报告](https://github.com/zc310/ofd/releases/download/v0.1.4/ofd-validator-markdown.png)

## 构建

在项目根目录执行：

```bash
go build -o ofd-validator ./cmd/ofd-validator
```

需要 Go 1.27 或更高版本。提交推送到 GitHub 后，可在仓库外安装 `main` 分支版本；也可在仓库根目录安装当前检出的源码：

```bash
# 远程 main 分支
go install github.com/zc310/ofd/cmd/ofd-validator@main
# 当前本地检出：在仓库根目录执行
go install ./cmd/ofd-validator
```

程序安装到 `GOBIN`，未设置时为 `$(go env GOPATH)/bin`；请确保该目录位于 `PATH` 中。

也可以使用 Makefile 构建 Linux 当前平台的校验器安装包：

```bash
make package-validator
```

安装包输出到 `dist/ofd-validator-<GOOS>-<GOARCH>.zip`，其中包含校验器二进制文件和本说明文档。

## 快速开始

命令格式：

```text
ofd-validator [选项] input.ofd
```

```bash
# 默认以 strict 模式输出中文文本
ofd-validator --format text document.ofd

# 输出缩进后的 JSON 报告
ofd-validator --format json --pretty document.ofd > report.json

# 输出 Markdown 报告文件
ofd-validator --format markdown -o report.md document.ofd

# 根据输出文件扩展名自动选择报告格式
ofd-validator -o report.md document.ofd
ofd-validator -o report.json document.ofd
ofd-validator -o report.txt document.ofd

# 输出 PDF 报告；字体必须支持中文
ofd-validator --format pdf --font /path/to/cjk-font.ttf -o report.pdf document.ofd
ofd-validator --theme material --font /path/to/cjk-font.ttf -o report.pdf document.ofd

# 输出 OFD 报告，也可根据 .ofd 扩展名自动选择格式
ofd-validator --font /path/to/cjk-font.ttf -o report.ofd document.ofd

# 输出 XLSX 报告
ofd-validator --format xlsx -o report.xlsx document.ofd
ofd-validator -o report.xlsx document.ofd
```

未指定 `-o` 或 `--output` 时，报告输出到标准输出。将输出路径设为 `-` 也表示输出到标准输出。
工具不会允许报告文件覆盖输入的 OFD 文件。

## 校验模式

- `strict`：执行 ZIP、XML、内置 XSD、文件引用、语义 ID 和摘要校验。XSD 错误会使报告失败。
- `compat`：执行相同校验，但将 XSD 错误降级为警告；ZIP、XML、引用、语义和摘要错误仍然会失败。
- `structural`：执行 ZIP、XML、文件引用和语义检查，不执行 XSD 校验。没有错误时报告状态通常为
  `partial`（部分通过），因为 XSD 阶段被跳过。

`--skip-xsd` 会跳过 XSD 阶段；在默认的 `strict` 模式下等价于使用 `structural` 模式。

## 加密文档

GM/T 0099-2020 加密包在读取 `OFD.xml` 前识别。报告的可选 `encryption` JSON 字段
描述可见加密操作、接收者和明文映射；没有明文主入口也能输出报告。
当前不接受解锁凭据：`encryption.locked` 表示已加密且未解锁，文档引用、语义、摘要和
按需启用的签章检查标为 `incomplete`。没有其他错误时状态为 `partial`，退出码仍为 `1`。

物理 ZIP 错误和能够确认是明文的 XML 错误仍会报告；OFD-A/OFD-H 的禁止加密规则仍生效。
元数据损坏产生 `encryption.metadata_invalid`，检查超出预算产生 `encryption.limit_exceeded`。
`strict` 检查格式约定，`compat/structural`
允许已确认的兼容形式并报告诊断。该检查尚不代表完整验证加密协议，详见
[格式约定及限制](../../docs/OFD-CRYPTO.md)。

Go 调用方可将 `crypt.Open` 的视图传给新增 `Validator.Validate(ctx, view, name)`，无需
写出明文 ZIP。该入口先审计原始物理条目，再检查完全解锁的逻辑文档；报告保留
`encryption.encrypted=true, state=unlocked`。部分视图仍报告未完成，OFD-A/OFD-H 的
禁止原始包加密规则始终生效。CLI 本身仍通过 `ofd-crypt decrypt` 取得独立明文输入。

## 命令选项

| 选项                                 | 默认值      | 说明                                                   |
|--------------------------------------|-------------|--------------------------------------------------------|
| `--format text\|markdown\|json\|ofd\|pdf\|xlsx` | `text` | 报告格式；未显式指定时可根据输出扩展名自动推断         |
| `--mode strict\|compat\|structural`  | `strict`    | 校验模式                                               |
| `-o`, `--output PATH`                | 标准输出    | 报告输出路径，使用 `-` 输出到标准输出                  |
| `--font PATH`                        | 自动查找    | OFD/PDF 使用的中文 TTF、OTF 或 TTC 字体文件 |
| `--theme NAME`                       | `fluent2`   | OFD/PDF 主题：`fluent2`、`material`、`material2`、`material3`、`carbon` 或 `bootstrap5` |
| `--pretty`                           | 关闭        | 缩进 JSON 输出                                         |
| `--skip-xsd`                         | 关闭        | 跳过 XSD 校验                                          |
| `--no-digest`                        | 关闭        | 跳过签名摘要校验                                       |
| `--check-signatures`                 | 关闭        | 执行 GB/T 38540 完整验签；缺少必需证据时报告未完成并返回失败 |
| `--custom-tag-type-id`               | 关闭        | 支持 TypeID 标引入口，不代表完整电子证照合规检查 |
| `--certificate-metadata`             | 关闭        | 检查证照基础元数据及标识本地格式（含 TypeID 标引），不验证全面合规 |
| `--no-scan-xml`                      | 关闭        | 只解析由 OFD 引用到的 XML 文件                         |
| `--doc-type OFD\|OFD-A\|OFD-H`      | 自动        | 额外校验的 OFD profile；留空时按文档声明的 `DocType` 自动判定 |
| `--fail-on-warning`                  | 关闭        | 有警告时也返回退出码 `1`                               |
| `--max-errors N`                     | `100`       | 最多记录的校验错误数量；`0` 表示不限制                 |
| `--max-input-size BYTES`             | `536870912` | ZIP 原始输入数据的最大字节数，即 512 MiB               |
| `--max-file-size BYTES`              | `67108864`  | 单个 ZIP 条目解压后的最大字节数，即 64 MiB             |
| `--max-total-size BYTES`             | `536870912` | OFD 包解压后的最大总字节数，即 512 MiB                 |
| `--max-entries N`                    | `10000`     | ZIP 条目的最大数量                                     |
| `--max-xml-bytes BYTES`              | `67108864`  | 单个 XML 文件的最大字节数，即 64 MiB                   |
| `--max-xml-nodes N`                  | `2000000`   | 单个 XML 文件的最大节点数量                            |
| `--max-xml-depth N`                  | `1000`      | 单个 XML 文件的最大嵌套深度                            |
| `--version`                          | 关闭        | 输出工具版本                                           |
| `-h`, `--help`                       | 关闭        | 显示命令帮助                                           |

大小参数使用字节数，不支持 `64M`、`512M` 等单位后缀。限制参数不能为负数。

## OFD profile 校验

文件在 `OFD.xml` 根节点声明的 `DocType` 决定了按哪套规则校验。本文把这样一套规则称为一个
profile，它由 `DocType` 取值决定：

```text
OFD     基础版式文档（GB/T 33190—2016），不做 profile 校验
OFD-A   档案长期保存（GB/T 42133—2022《信息技术 OFD档案应用指南》）
OFD-H   电子病历版式文档（GB/T 48666-2026《电子病历版式文档技术要求》）
```

声明 `OFD-A` 即表示该文件承诺满足 GB/T 42133，校验器会自动应用对应规则，不需要额外参数。`OFD-H` 以 `OFD-A` 为基础，因为电子病历标准声明其数据内容与组织应符合 GB/T 42133；在此之上它既可以收窄继承来的规则，也可以新增自己的规则。

用 `--doc-type` 可以在不改写文件 `DocType` 的前提下预检，例如检查一份基础 OFD 是否已满足长期保存要求：

```bash
ofd-validator --doc-type OFD-A --mode strict input.ofd
```

报告的 `profile` 字段给出本次实际应用的 profile——它是「按哪套规则校验的」，未必等于文件声明的值：用 `--doc-type OFD-A` 预检基础 OFD 时该字段为 `OFD-A`，文件本身仍声明 `OFD`。JSON 输出中的 `checks` 会包含名为 `profile` 的检查项。当前实现的规则：

| 问题码                                       | 依据                    | 内容                             |
|----------------------------------------------|-------------------------|----------------------------------|
| `profile.<p>.single_document`                 | GB/T 42133 6.2.1 c)     | 归档文件不使用多文档机制         |
| `profile.<p>.encrypted`                       | GB/T 42133 6.16         | 长期保存文件不含加密选项         |
| `profile.<p>.permissions_present`             | GB/T 42133 6.2.2 a)     | `Document.xml` 不含权限声明      |
| `profile.<p>.vpreferences_present`            | GB/T 42133 6.2.2 b)     | `Document.xml` 不含视图首选项    |
| `profile.<p>.extensions_present`              | GB/T 42133 6.2.2 e)     | `Document.xml` 不含扩展信息      |
| `profile.<p>.document_action_not_goto`        | GB/T 42133 6.2.2 c)     | 文档动作仅保留文档内跳转         |
| `profile.<p>.page_action_not_goto`            | GB/T 42133 6.2.3 c)     | 页面动作仅保留文档内跳转         |
| `profile.<p>.outline_action_not_goto`         | GB/T 42133 6.2.5 a)     | 大纲节点动作仅保留文档内跳转     |
| `profile.<p>.image_format`                    | 见下表                  | 栅格图像格式在允许清单内         |
| `profile.<p>.colorspace_type`                 | GB/T 42133 6.3.1 b)     | 颜色空间限灰度、RGB、CMYK        |
| `profile.<p>.pageblock_depth`                 | GB/T 42133 6.2.3 e)     | 页面块嵌套不超过 3 层            |
| `profile.ofd_h.signature_coverage`            | GB/T 48666 6.3 e)         | 签名保护范围覆盖除列表外的内容   |

`<p>` 是 `DocType` 取值的小写下划线形式（`ofd_a`、`ofd_h`）。

`image_format` 的允许清单按 `DocType` 不同：OFD-H 若沿用 GB/T 42133 的六种，判定会比
GB/T 48666 宽松（后者只允许四种），因此 OFD-H 以同名规则覆盖为四项：

| `DocType` | 依据                | 允许格式                              |
|-----------|---------------------|---------------------------------------|
| `OFD-A`   | GB/T 42133 6.2.6 e) | BMP、JPEG、PNG、JBIG2、JPEG2000、TIFF |
| `OFD-H`   | GB/T 48666 7.2 d)   | BMP、JPEG、TIFF、PNG                  |

`signature_coverage` 只在 OFD-H 下执行，且仅在包内存在签名列表时检查；未覆盖的
文件记为警告而非错误。

GB/T 42133 中「去除×××」一类条款本质是转换动作而非合规条件，校验器只判定并上报「有 ×× 但 profile 不允许」，不修改文档；字型子集化、图像插值、扫描件分层等需要阈值或启发式判断的条款暂未实现。`OFD-H` 已实现 GB/T 48666 的图像格式与签名覆盖两条规则，其余条款（字体全嵌入、元数据与保密等级、附件与版本）因需要额外字段约定或阈值判断暂未实现。

## 报告格式

- `text`：适合终端查看的中文纯文本报告。
- `markdown`：包含检查结果和逐条问题详情的 Markdown 报告。
- `json`：保留英文机器字段和枚举值，同时提供 `status_zh`、`severity_zh`、`stage_zh` 等中文字段；
  适合 CI、脚本和其他程序处理。
- `ofd`：由 flow 排版的 A4 标准 OFD，包含嵌入字体、摘要、检查结果表格、问题明细、大纲和页码。
- `pdf`：将同一 OFD 报告在内存中转换为可搜索的矢量 PDF，共用 OFD 的分页、字体与版式。
- `xlsx`：Excel 工作簿报告，包含「汇总」页和「问题」页。汇总页展示校验状态、错误/警告/提示统计和
  各检查阶段结果；问题页逐条列出问题详情，并带有自动筛选和冻结表头，适合在 Excel 中筛选、归档和
  二次处理。

PDF 示例：

```bash
ofd-validator --format pdf \
  --font /path/to/SimSun.ttf \
  --output validation-report.pdf \
  document.ofd
```

未指定 `--font` 时，工具会自动查找常见中文系统字体。如果环境中没有可用中文字体，
OFD/PDF 输出会失败；文本、Markdown 和 JSON 报告不受此限制。TTC 自动选择含中文的字体面。
TrueType 和 CFF 字体均按实际使用字形子集化，避免嵌入完整字体。
标题和表头自动选择同族的实际粗体字体面；同族粗体不可用时沿用常规字体。
诊断中的控制字符、非法 XML 字符和缺字用可见 Unicode 转义表示，过长路径和连续字符串自动换行。
原始诊断字段可从 JSON 报告取得。Go 接口见 [报告排版包](../../pkg/validator/report/README.md)。
`--theme` 可切换主题，适用于显式格式或按输出扩展名推断的 OFD/PDF。
未知主题或在其他报告格式中指定 `--theme` 会在校验前返回参数错误（退出码 `2`）。
Go API 对应 `validatorreport.Options.Theme`，空值默认 `fluent2`。
其他业务报告可使用公开的 [`pkg/report`](../../pkg/report/README.md)，复用相同的
排版、字体处理及 OFD/PDF 输出能力。

未显式指定 `--format` 时，输出文件扩展名 `.txt`、`.md`/`.markdown`、`.json`、`.ofd`、`.pdf` 和 `.xlsx`
分别对应 `text`、`markdown`、`json`、`ofd`、`pdf` 和 `xlsx`；显式指定的格式优先。标准输出、无扩展名或
其他扩展名仍默认使用 `text`。

## 退出码

`--check-signatures` 增加 `signature` 阶段问题和 `signatures` 检查项，检查状态为
`passed`、`failed` 或 `incomplete`。CLI 未配置印章状态服务和证书信任证据，通常会
得到未完成结论；此类问题的代码为 `signature.incomplete.*`，退出码为 `1`。
应用可用 `validator.WithSignatureVerification` 提供信任根、CRL 和印章状态回调，
参数与 [`sign.VerificationOptions`](../../pkg/sign/README.md#完整验证) 相同。
独立启用该选项时，即使使用 `--no-digest`，完整验签仍会核对其必需的原文摘要。

- `0`：校验没有错误；默认情况下存在警告仍返回 `0`。
- `1`：存在校验错误，或指定 `--fail-on-warning` 且存在警告。
- `2`：命令参数、输入文件、报告输出路径、字体或其他工具配置无效。

## CI 示例

严格校验并保存机器可读报告：

```bash
ofd-validator --format json --pretty \
  --output validation-report.json \
  document.ofd
status=$?
test "$status" -eq 0
```

对历史文件使用兼容模式，但仍要求不能有任何警告：

```bash
ofd-validator --mode compat --fail-on-warning document.ofd
```

只做结构检查，跳过可能不兼容的 XSD 校验：

```bash
ofd-validator --mode structural document.ofd
```
