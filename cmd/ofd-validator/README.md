# ofd-validator

`ofd-validator` 检查 OFD 的 ZIP 容器、XML/XSD、文件引用、对象 ID 和签名摘要，
支持文本、Markdown、JSON、OFD、PDF、XLSX 报告，适合规范检查、问题归档和 CI 自动化。
需要结构统计或资源使用分析时，使用 [`ofd-analyzer`](../ofd-analyzer/README.md)。

使用本工具处理文档前，请阅读项目根目录的 [免责声明](../../DISCLAIMER.md)。校验通过不代表文件内容真实、完整、可信或具有法律效力。

[快速开始](#快速开始) · [校验模式](#校验模式) · [命令选项](#命令选项) · [报告格式](#报告格式) · [退出码](#退出码)

## 快速开始

```text
ofd-validator [选项] input.ofd
```

```bash
# 默认以 strict 模式输出中文文本
ofd-validator document.ofd

# 保存 JSON、Markdown 或 Excel 报告，格式按扩展名推断
mkdir -p /tmp/ofd/validator
ofd-validator --pretty -o /tmp/ofd/validator/report.json document.ofd
ofd-validator -o /tmp/ofd/validator/report.md document.ofd
ofd-validator -o /tmp/ofd/validator/report.xlsx document.ofd

# 生成 PDF 报告；字体必须支持中文
ofd-validator --font /path/to/cjk-font.ttf -o /tmp/ofd/validator/report.pdf document.ofd

# 查看帮助或仅执行结构检查
ofd-validator --help
ofd-validator --mode structural document.ofd
```

未指定 `-o` 或输出路径为 `-` 时，报告写入标准输出；错误及诊断写入标准错误。
报告不能覆盖输入 OFD 文件。

## 安装与构建

在项目根目录执行：

```bash
mkdir -p /tmp/ofd/tools
go build -o /tmp/ofd/tools/ofd-validator ./cmd/ofd-validator
```

需要 Go 1.27 或更高版本。也可直接安装 `main` 分支版本或当前检出的源码：

```bash
# 远程 main 分支
go install github.com/zc310/ofd/cmd/ofd-validator@main
# 当前本地检出：在仓库根目录执行
go install ./cmd/ofd-validator
```

程序安装到 `GOBIN`，未设置时为 `$(go env GOPATH)/bin`；请确保该目录位于 `PATH` 中。

也可以构建独立安装包：

```bash
make package-validator
```

安装包输出到 `dist/ofd-validator-<GOOS>-<GOARCH>.zip`，其中包含校验器二进制文件和本说明文档。

## 校验模式

| 模式 | 检查范围 | XSD 错误 |
|---|---|---|
| `strict`（默认） | ZIP、XML、XSD、文件引用、语义 ID、签名摘要 | 使报告失败 |
| `compat` | 与 strict 相同 | 降级为警告，其他错误仍使报告失败 |
| `structural` | 跳过 XSD，保留其余默认检查 | 不执行 |

`--skip-xsd` 会跳过 XSD 阶段；在默认的 `strict` 模式下等价于使用 `structural` 模式。
跳过检查后没有发现错误时，报告通常为 `partial`，不表示所有检查均已通过。

容器检查包含路径穿越、重复条目和大小限制；XML 检查包含根元素、OFD 命名空间、
节点数量及嵌套深度。内置 XSD 覆盖 OFD、Document、Page、Res、Signature 等文件。
默认还扫描未被主引用链直接引用的 OFD 命名空间 XML；外部命名空间内容不参与 OFD 引用和语义检查。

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
| `--gmt0099`                          | 关闭        | 启用 GM/T 0099 附录 B/D 扩展 XSD |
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

## 报告格式

报告包含输入信息、检测时间、校验状态、错误和警告汇总、各检查阶段结果，以及问题的
级别、代码、文件位置、XML 路径、依据和提示。

| 格式 | 输出扩展名 | 用途 |
|---|---|---|
| `text` | `.txt` | 终端查看 |
| `markdown` | `.md`、`.markdown` | 阅读和归档 |
| `json` | `.json` | CI 和程序处理；保留机器字段及 `status_zh`、`severity_zh`、`stage_zh` 等中文标签 |
| `ofd` | `.ofd` | 带嵌入字体、分页、大纲和页码的报告 |
| `pdf` | `.pdf` | 可搜索的矢量 PDF，与 OFD 共用版式 |
| `xlsx` | `.xlsx` | 含「汇总」「问题」工作表，支持筛选和冻结表头 |

未指定 `--format` 时按输出扩展名推断；显式格式优先。
标准输出、无扩展名或未知扩展名默认使用 `text`。

### OFD/PDF 字体与版式

默认采用 Fluent 2 主题和 A4 页面，状态提示说明本次检查范围，未执行项不代表通过。
问题明细展示序号、级别/阶段、文件/XML 路径和说明，优先整行换页，超高行可跨页续排，续页重复表头。

`--font` 支持中文 TTF、OTF、TTC，省略时自动查找中文系统字体；缺少可用字体时输出失败。
诊断中的控制字符、非法 XML 字符和缺字显示为可见 Unicode 转义，长路径和连续字符串自动换行；
原始字段可从 JSON 取得。字体子集、粗体选择和主题说明见
[`pkg/report`](../../pkg/report/README.md)。
`--font`、`--theme` 仅适用于 OFD/PDF；未知主题或用于其他格式会返回退出码 `2`。

OFD/PDF 报告用键值表列出文件信息和耗时，用指标卡展示错误、警告、提示和文件数。
非零错误标红，非零警告标橙。零值不表示检查已通过，请结合校验状态和各项检查结果判断。

## 签名验证

默认检查签名摘要，支持 MD5、SHA1、SHA256、SHA384、SHA512、SM3 及其 OID
`1.2.156.10197.1.401`，内置 XSD 支持 SHA-2/SM3 扩展。`--no-digest` 可关闭默认摘要检查。

`--check-signatures` 进一步按签名列表 Type 验证 SES 或普通 SM2/RSA/ECDSA SignedData，
并检查 Relative 基础签名。报告包含 `signature` 阶段问题和 `signatures` 检查项，
检查状态为 `passed`、`failed` 或 `incomplete`。
即使同时指定 `--no-digest`，完整验签仍核对其必需的原文摘要。

CLI 未配置印章状态服务和证书信任证据，通常会得到未完成结论；
问题代码为 `signature.incomplete.*`，退出码为 `1`。
Go API 可用 `validator.WithSignatureVerification` 提供信任根、CRL 和印章状态回调，
参数见 [`sign.VerificationOptions`](../../pkg/sign/README.md#完整验证)。
带证据的完整性协议验证使用 [`ofd-crypt integrity verify`](../ofd-crypt/README.md)。

## 扩展规则与电子证照

### GM/T 0099 扩展

`--gmt0099` 显式启用 GM/T 0099-2020 附录 B/D 的签名与完整性清单扩展 XSD，
默认基础 GB/T 33190 模式保持独立。Provider 扩展按图 B.2 接受 `ExtendData` 子元素，
不接受同名属性；XSD 通过不代表清单可信或没有夹带。

### TypeID 标引

`--custom-tag-type-id` 启用 GB/T 33190—2016 表 63 和 GB/T 36905—2018 第 6 章的 TypeID
标引形式（如 `TypeID="cert"`），不修改默认附录 A 的 NameSpace 模式。
允许 TypeID、NameSpace 或两者同时存在，至少一个非空；
缺少标识产生 `semantic.custom_tag_identifier_missing`，跳过 XSD 时仍执行该语义检查。

```bash
ofd-validator --custom-tag-type-id --format json certificate.ofd
```

该选项不检查证照元数据、证照标识、签署机构授权、锁定签名或 GM 码，
也不按行业 Schema 校验业务 XML。Go API 对应 `validator.WithCustomTagTypeID(true)`。

### 基础元数据

`--certificate-metadata` 检查 GB/T 36903/36904/36905 的基础元数据本地格式，并接受 TypeID 标引：
必选项、英文名/短名重复、标识结构及 MOD 37,36 校验位、类型/颁发机构与标识的一致性、
`^` 多值项数、可解释日期及“长期”。结构模式也执行，不要求目录中的全部字段，
不从页面或业务 XML 补齐元数据。

```bash
ofd-validator --certificate-metadata --format json certificate.ofd
```

报告使用 `certificate_metadata` 检查项、`certificate.metadata.*` 问题码和
`certificate.scope` 范围提示；未知日期表达产生警告。
Go API 对应 `validator.WithCertificateMetadata(true)`，单独 TypeID 开关的范围不变。

GB/T 36904 根代码使用 `1.2.156.3005.2`，不接受 GB/T 36905 附录中的 `3003`。
GB/T 36904 附录 A 把校验值 22 写成 `L`，正文算法字符表对应 `M`；实现按正文检查，不改写文件。
机构代码只检查长度和字符集，不检查 GB 32100 校验位、登记、唯一性、授权、行业数据、
加注件条件、锁定签名或 GM 码。完整范围见 [证照库说明](../../pkg/certificate/README.md)。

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

## 加密文档

GM/T 0099-2020 加密包在读取 `OFD.xml` 前识别。JSON 的可选 `encryption` 字段描述可见
加密操作、接收者和明文映射，没有明文主入口也能输出报告。
CLI 不接受解锁凭据；`encryption.locked` 表示已加密且未解锁，文档引用、语义、摘要和
按需启用的签章检查标为 `incomplete`。没有其他错误时状态为 `partial`，退出码仍为 `1`。
需要独立明文输入时，先使用 [`ofd-crypt decrypt`](../ofd-crypt/README.md)。

物理 ZIP 错误和已确认明文的 XML 错误仍会报告，OFD-A/OFD-H 禁止加密的规则也继续生效。
元数据损坏产生 `encryption.metadata_invalid`，超出预算产生 `encryption.limit_exceeded`。
`strict` 检查格式约定，`compat`、`structural` 允许已确认的兼容形式并报告诊断；
这不等于完整验证加密协议，详见 [格式约定及限制](../../docs/OFD-CRYPTO.md)。

Go API `Validator.Validate(ctx, view, name)` 接受 `crypt.Open` 的视图，先审计原始物理条目，
再检查完全解锁的逻辑文档，无需写出明文 ZIP。报告保留
`encryption.encrypted=true, state=unlocked`；部分视图仍报告未完成。
物理签名的引用和摘要在原始密文包上检查，页面、资源和文档引用在解密视图上检查。
启用 `WithSignatureVerification` 后，外签也执行完整验签；
`signature.physical.*` 表示已确认失败，`signature.incomplete.physical.*` 表示缺少证据。
物理范围失败不会被逻辑校验覆盖，OFD-A/OFD-H 禁止原始包加密的规则始终生效。

## Go API

OFD/PDF 报告入口见 [`pkg/validator/report`](../../pkg/validator/report/README.md)。
`validatorreport.Options.Theme` 与 `--theme` 使用相同名称，空值默认 `fluent2`。
其他业务报告可复用 [`pkg/report`](../../pkg/report/README.md) 的排版、字体和输出能力。

## 退出码

- `0`：没有校验错误；默认允许警告，跳过检查后的 `partial` 也可能返回 `0`。
- `1`：存在校验错误、加密文档未解锁，或指定 `--fail-on-warning` 且存在警告。
- `2`：命令参数、输入文件、报告输出路径或配置无效，或报告生成、写入失败。

## CI 示例

严格校验并保存机器可读报告：

```bash
mkdir -p /tmp/ofd/validator
ofd-validator --format json --pretty \
  --output /tmp/ofd/validator/validation-report.json \
  document.ofd
```

对历史文件使用兼容模式，但仍要求不能有任何警告：

```bash
ofd-validator --mode compat --fail-on-warning document.ofd
```

只做结构检查，跳过可能不兼容的 XSD 校验：

```bash
ofd-validator --mode structural document.ofd
```

## 截图

![ofd-validator Markdown 报告](https://github.com/zc310/ofd/releases/download/v0.1.4/ofd-validator-markdown.png)
