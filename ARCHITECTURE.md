# OFD 项目架构

项目以 Go 库为核心。阅读、转换、校验等功能共享 OFD 包访问和解析能力；
创建与导入则围绕文档模型、资源注册和打包输出组织。定位问题时，先看输入是否已经是
OFD，再看下游需要页面外观、文字结构，还是原始包条目。

## 代码边界

| 位置 | 职责 |
| --- | --- |
| [cmd](cmd/) | 应用入口：命令行、桌面阅读器、PageDiff、HTTP 服务、WASM 和 C 共享库。处理参数、交互和应用生命周期。 |
| [bindings](bindings/README.md) | Rust、Python、Node.js 等语言的接入方式。 |
| [pkg](pkg/) | 对外 Go API。各包按能力划分，调用示例见 [Go 库使用指南](docs/GO-API.md)。 |
| [internal](internal/README.md) | 仓库内实现，包括共享基础包和应用专用代码。例如 `internal/server` 只服务于 `cmd/ofd-server`。 |
| [testdata](testdata/) | 标准资料、样本文档和回归测试数据。 |

`pkg` 和 `internal` 的划分表示可见性。具体依赖由包的职责决定：
`pkg/reader` 调用 `internal/parser`，解析器又使用公开的标准类型 `pkg/spec`；
`internal/manifest` 将清单映射到 `pkg/creator` 的创建模型。
底层的 `internal/container` 独立于 `pkg`，读写两侧都能复用它。

## 读取 OFD

下图按数据流向展示主要路径。阅读器和转换器可以分别打开文档，共享底层实现。

```mermaid
flowchart TD
    input["OFD 文件或字节流"] --> container["internal/container · ZIP 索引与条目访问"]
    container --> parser["internal/parser · 文档索引与按需加载"]
    parser --> render["internal/render · 页面绘制"]
    parser --> text["internal/textdoc · 文字、图片与版面分析"]
    parser --> checks["pkg/validator 和 pkg/analyzer"]
    render --> reader["pkg/reader · 页面预览"]
    render --> visual["pkg/converter · PNG、PDF 等"]
    text --> structured["Markdown、DOCX 等"]
    checks --> archive["pkg/archive · 归档检查"]
```

### 从包内路径到页面

1. `internal/container` 建立 ZIP 索引，提供受限的条目访问和逻辑包视图。
2. `internal/parser` 从 `OFD.xml` 定位文档入口，建立文档和页面索引。
   `pkg/spec` 定义标准结构和值类型，`internal/models` 提供快速 XML 解析。
3. 访问页面时，解析器按需加载正文、模板和资源。页面缓存通过租约协调使用与回收。
   因此，打开文档成功后，访问某一页时仍可能遇到资源缺失或 XML 解析错误。

阅读器入口见 [`reader.Open`](pkg/reader/reader.go)。排查某一页或模板异常时，
可按[解析器文件索引](internal/parser/README.md)分别检查页面正文、资源作用域和模板继承。

### 页面外观与文字结构

`internal/render` 处理绘制对象、坐标变换、字体和图像，再由绘制后端输出。
`internal/textdoc` 提取文字和图片并分析版面，供 `internal/textdoc/markdown`
和 `internal/ooxml/docx` 等输出模块使用。Office 输出的关系表、内容类型等公共包结构
由 `internal/ooxml` 统一写入。

例如，遇到“预览正常，但 Markdown 段落顺序错误”，先检查 `textdoc` 的版面分析结果；
如果段落顺序正确，再检查 Markdown 输出。修改共享字体或坐标处理时，同时核对
PNG 外观、PDF 外观与可搜索文字、文本提取结果。

## 创建、导入与编辑

### 创建新文档

```text
JSON/YAML 清单 → internal/manifest ─┐
Go 调用方 ─────────────────────────┴→ pkg/creator → XML 与资源 → OFD ZIP
```

[`pkg/creator`](pkg/creator/README.md) 管理创建模型、资源注册、引用、校验和写出。
需要自动换行、分栏或分页时，先通过 `pkg/creator/flow` 和 `internal/layout/flow`
完成排版。反向导出清单由 `internal/manifest/export` 负责，复用 `manifest` 的清单模型。

### 转换其他格式

[`pkg/converter`](pkg/converter/) 负责格式注册、选项、页范围和转换调度。
从 [`format.go`](pkg/converter/format.go) 查看格式定义，再按转换方向定位实现：

- **OFD 导出**：查看 `encoder_*.go`。编码器选择绘制、文字提取或相应的格式写入模块。
- **其他格式导入**：查看 [`import/<format>`](pkg/converter/import/)。
  PDF 导入使用 `internal/pdf2ofd`。需要浏览器、LibreOffice 或 xpstopdf 的路径，
  由 `internal/convert` 下的适配器先生成 PDF，再进入 PDF 导入流程。
  工具发现与环境要求见[外部转换工具](internal/convert/README.md)。

转换入口接收 `context.Context`，处理器通过 `Converter` 获取上下文。
新增耗时步骤时应在页循环和读写边界检查取消，转换链原样返回 `ctx.Err()`。

### 修改已有文档

- OFD 合并、拆分、替换、水印分别位于 `pkg/creator/{merge,split,replace,watermark}`。
  OFD 与 PDF 混合合并从 [`pkg/merge`](pkg/merge/README.md) 进入。
- 直接改写包条目时，`internal/container/entrywriter` 负责路径检查、重复条目检查和写入预算。
  涉及签名的文档还需检查改动是否覆盖签名引用的条目。

## 检查与业务功能

| 任务 | 主要入口与协作关系 |
| --- | --- |
| 校验、分析与归档 | `pkg/validator` 检查文档合规性，`pkg/analyzer` 分析文档特征，`pkg/archive` 组合两者进行归档检查；长期保存转换见 `pkg/archive/preserve`。 |
| 报告输出 | `pkg/report` 提供格式推断、排版和字体处理，复用创建与转换能力输出 OFD、PDF。 |
| 安全处理 | `pkg/permission`、`pkg/crypt`、`pkg/sign`、`pkg/integrity` 分别处理权限、加解密、签名和完整性保护。组合顺序见[安全能力指南](docs/SECURITY.md)。 |
| 文档对比 | `pkg/compare` 复用解析、绘制和文字提取能力，应用入口包括 `cmd/ofd-compare` 和 `cmd/pagediff`。 |
| 发票与缩略图 | `pkg/invoice` 负责发票提取、汇总与拼版；`pkg/thumbnail` 负责缩略图生成。 |

## 修改与验证

先阅读目标目录的 `AGENTS.md`。涉及 OFD 模型、绘制语义或校验规则时，查阅
`testdata/standards/` 中的 GB/T 33190—2016，记录相关条款，并用样本覆盖兼容行为。
按改动范围选择测试，再验证受影响的应用入口：

```sh
# 解析、绘制和导出
go test ./internal/parser ./internal/render ./pkg/reader ./pkg/converter -count=1

# 清单与创建
go test ./internal/manifest ./pkg/creator ./cmd/ofd-creator -count=1

# 文档检查
go test ./pkg/validator ./pkg/analyzer ./pkg/archive -count=1
```

涉及缓存、并发或资源生命周期时，对相关包加跑 `go test -race`。
平台依赖和构建方式见[构建指南](docs/BUILDING.md)。
