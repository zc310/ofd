<p align="center">
  <a href="docs/branding/README.md">
    <img src="docs/branding/ofd-icon.svg" width="128" height="128" alt="OFD Go Toolkit 图标">
  </a>
</p>

<h1 align="center">OFD Go Toolkit</h1>

<p align="center">
  <a href="https://pkg.go.dev/github.com/zc310/ofd"><img src="https://img.shields.io/badge/GoDoc-reference-007d9c?style=for-the-badge&amp;logo=go" alt="GoDoc"></a>
  <a href="https://github.com/zc310/ofd/releases/latest"><img src="https://img.shields.io/github/v/release/zc310/ofd?style=for-the-badge" alt="GitHub Release"></a>
  <a href="https://github.com/zc310/ofd/actions/workflows/go.yml"><img src="https://img.shields.io/github/actions/workflow/status/zc310/ofd/go.yml?branch=main&amp;style=for-the-badge" alt="Go Build &amp; Test"></a>
  <a href="https://coveralls.io/github/zc310/ofd?branch=main"><img src="https://img.shields.io/coverallsCoverage/github/zc310/ofd?branch=main&amp;style=for-the-badge" alt="Coverage Status"></a>
  <a href="https://github.com/zc310/ofd/stargazers"><img src="https://img.shields.io/github/stars/zc310/ofd?style=for-the-badge" alt="GitHub Stars"></a>
  <a href="https://qm.qq.com/q/g0WWsAjvuo"><img src="https://img.shields.io/badge/QQ%20Group-978767911-3b8cff?logo=qq&amp;style=for-the-badge" alt="QQ 交流群：978767911"></a>
  <a href="https://zc310.github.io/contact.html"><img src="https://img.shields.io/badge/WeChat-93672020-07C160?logo=wechat&amp;style=for-the-badge" alt="微信号：93672020"></a>
</p>

OFD Go Toolkit 是用 Go 实现的 OFD 文档工具集，支持创建、转换、渲染、校验、签名和加解密。
可用阅读器查看文档，用 PageDiff 核对 OFD 与 PDF 的文字和版式，也可通过命令行、Go API 或 HTTP 服务批量处理文档。

## 快速导航

| 想做什么 | 入口 |
|---|---|
| 在线体验 | [OFD Toolbox](https://zc310.github.io/ofd-toolbox/)、[浏览器阅读器](https://zc310.github.io/ofd/wasm/) |
| 下载应用或命令行工具 | [GitHub Releases](https://github.com/zc310/ofd/releases)、[发布包下载指南](docs/RELEASE-ASSETS.md)（文件名、系统与架构对应表） |
| 转换、创建和检查文档 | [快速开始](#快速开始)、[功能特性](#功能特性) |
| 对比文档、文本或图片 | [PageDiff 桌面审阅](cmd/pagediff/README.md)、[命令行对比示例](#对比文档) |
| 选择桌面、Android 或浏览器阅读器 | [阅读器](#阅读器) |
| 查看阅读器、比较工具与报告截图 | [运行截图](docs/SCREENSHOTS.md)（点击预览图查看原图） |
| 让 AI 调用命令行工具 | [CLI Skill](SKILL.md)（工具选择、命令示例与安全边界） |
| 接入自己的 Go 项目 | [Go API](#go-api)、[库使用指南](docs/GO-API.md) |
| 了解源码结构与文档处理流程 | [架构说明](ARCHITECTURE.md)、[内部包导航](internal/README.md) |
| 在 Rust、Python、Node.js 或 C 中转换文档 | [Rust](bindings/rust/README.md)、[Python](bindings/python/README.md)、[Node.js](bindings/nodejs/README.md)、[C 共享库](cmd/ofd-shared/README.md) |
| 组合签名、加密与完整性保护 | [安全能力指南](docs/SECURITY.md) |
| 从源码运行和打包 | [构建与打包](#构建与打包)、[构建指南](docs/BUILDING.md) |
| 查询兼容性与标准资料 | [支持清单](#支持清单与工具文档)、[文档目录](docs/README.md) |

## 功能特性

### 文档处理

| 工具 | 用途 |
|---|---|
| [ofd-converter](cmd/ofd-converter/README.md) | 将 OFD 导出为 PDF、PS、TeX（PGF）、DOCX、HTML、文本、Markdown、PNG/JPG/WebP、TIFF 或 SVG；将 PDF、Markdown、Office、HTML/MHTML、图片、XPS、EML、SVG、CSV/TSV 导入 OFD。 |
| [ofd-creator](cmd/ofd-creator/README.md) | 通过 JSON/YAML 清单或数据模板创建文档，自动排版、导出配置；混合合并 OFD/PDF，拆分、重排、叠加页面，添加水印或替换条目。 |
| [ofd-invoice](cmd/ofd-invoice/README.md) | 提取增值税电子发票和铁路电子客票信息，去重并汇总为 JSON、CSV 或 XLSX，合并为 PDF 打印。 |
| [pkg/report](pkg/report/README.md) | 将业务数据排版为 OFD/PDF 报告，支持主题、嵌入字体、表格分页和页码。 |

### 对比与审阅

| 工具 | 适用场景 |
|---|---|
| [PageDiff](cmd/pagediff/README.md) | 在 Linux、Windows 或 macOS 上对比 OFD/PDF、TXT 或图片（PNG/JPEG/WebP）。可用原稿核对文档文字，用截图核对指定页，逐处查看差异并导出离线 HTML。 |
| [ofd-compare](cmd/ofd-compare/README.md) | 以一份 OFD 为基准，批量检查其他版本的包目录、XML、文字和画面。 |
| [pdf-compare](cmd/pdf-compare/README.md) | 配对 PDF 页面，定位文字和画面差异；回归模式可通过退出码判断是否发现差异。 |

两个命令行工具均可输出 HTML、JSON、文本和 Markdown。参见[对比示例](#对比文档)。

### 安全与合规

| 任务 | 工具与能力 |
|---|---|
| 规范校验 | [ofd-validator](cmd/ofd-validator/README.md) 检查 ZIP、XML、XSD、引用、语义与摘要，OFD/PDF 报告突出错误和警告数量，问题明细优先整行换页。 |
| 结构分析 | [ofd-analyzer](cmd/ofd-analyzer/README.md) 展示包目录树，分析文档结构、资源与签名，OFD/PDF 报告提供核心指标和资源合计，诊断和字体明细优先整行换页。 |
| 归档与保存 | [ofd-archive](cmd/ofd-archive/README.md) 提供归档预检、目录准备、固定性验证、长期保存转换与改动计划。 |
| 电子证照 | [pkg/certificate](pkg/certificate/README.md) 检查[证照标引](cmd/ofd-creator/README.md#电子证照标引入口)、基础元数据与标识；[workflow](pkg/certificate/workflow/README.md) 支持原件锁定与加注件管理。 |
| 印章与签名 | [ofd-seal](cmd/ofd-seal/README.md) 生成 SES V4 印章；[ofd-creator](cmd/ofd-creator/README.md#独立签署与普通签名追加) 追加或移除签名；[pkg/sign](pkg/sign/README.md) 支持签章、普通数字签名、[外部签署](cmd/ofd-signer-demo/README.md)与验证。 |
| 加解密 | [ofd-crypt](cmd/ofd-crypt/README.md) 支持口令或证书、多接收者、按范围加密、多层解密和只读解密视图。 |
| 完整性保护 | [ofd-crypt integrity](cmd/ofd-crypt/README.md) 与 [pkg/integrity](pkg/integrity/README.md) 提供带时间戳的清单、内容覆盖及引用闭包检查。 |

校验器与分析器均支持文本、Markdown、JSON、OFD、PDF 和 XLSX 报告。未执行的检查不代表通过。
签名验收应检查 `Result.FullyValid()`；判断证照业务可信性还需核实信任关系、吊销证据与机构角色授权。详见[安全能力指南](docs/SECURITY.md)。

### 应用与集成

| 入口 | 用途 |
|---|---|
| [阅读器](#阅读器) | 在桌面、Android 或浏览器中阅读 OFD，也可通过 WASM API 集成到网页。 |
| [ofd-server](cmd/ofd-server/README.md) | 通过 HTTP 同步或异步转换文档，调用外部命令生成 PDF/OFD，将 ZIP 图片包合成 OFD，执行图片 OCR 或传输远程产物。提供 OpenAPI 文档。 |
| [ofd-thumbnailer](cmd/ofd-thumbnailer/README.md) | 在 Linux 桌面预览 OFD 首页及 ZIP 包内图片的缩略图，提供 ZIP、DEB 和 RPM 安装包。 |

## 快速开始

下载 [Release](https://github.com/zc310/ofd/releases) 中对应平台的命令行程序后运行；
文件名中的 `darwin` 表示 macOS，`amd64` 适用于 Intel/AMD 64 位电脑，完整对应表见
[发布包下载指南](docs/RELEASE-ASSETS.md)。

从源码运行时，在仓库根目录将程序名替换为 `go run ./cmd/工具名`，例如
`go run ./cmd/ofd-converter input.ofd output.pdf`。工具链与构建依赖见[构建与打包](#构建与打包)。

### 转换文档

```bash
# OFD 转 PDF
ofd-converter input.ofd output.pdf

# 首页输出为 PNG；页码从 1 开始
ofd-converter --page 1 --dpi 150 input.ofd page1.png

# 多页图片输出为 ZIP
ofd-converter --format png input.ofd pages.zip

# PDF 转 OFD
ofd-converter input.pdf output.ofd
```

图片默认使用 150 DPI 和白色背景，`--page` 使用多文档体合并后的全局页码。
PDF 导入默认将 CMYK JPEG 转为 RGB PNG；使用 `--pdf-image-mode compact` 可转为有损 RGB JPEG，
以减小部分图片的体积。
OFD 转 PDF 默认保留内嵌字体。跨设备查看时，可加 `--pdf-embed-external-fonts` 嵌入回退字体，减少字体替换造成的版式变化。
批量转换、压缩选项和退出码见[转换工具说明](cmd/ofd-converter/README.md)。

常规 OFD 转 PDF、图片及 PDF、CSV/TSV 导入使用 Go 实现。Office、HTML、EML、SVG、XPS 和 OCR 的
外部工具要求见 [运行依赖](docs/BUILDING.md#运行依赖)，PDF 图像与格式支持范围见
[PDF 支持清单](docs/PDF-SUPPORT.md)。

如需接入 Calibre 或 Word，参见[外部命令配置示例](cmd/ofd-converter/README.md#配置外部命令生成-pdf-或-ofd)。

### 创建与检查

```bash
# 从 YAML 或 JSON 清单创建 OFD
ofd-creator -i document.yaml -o result.ofd --validate

# 校验与分析
ofd-validator --format text input.ofd
ofd-analyzer --format json input.ofd
```

更多清单写法见 [creator 示例](cmd/ofd-creator/examples)。

### 对比文档

完成上面的 OFD 转 PDF 示例后，用 [PageDiff](cmd/pagediff/README.md) 打开 `input.ofd` 和 `output.pdf`，
即可逐页核对文字和画面。从源码启动时，在仓库根目录运行：

```bash
go run ./cmd/pagediff -- input.ofd output.pdf
```

批量生成报告或做回归检查，可使用 [ofd-compare](cmd/ofd-compare/README.md) 或 [pdf-compare](cmd/pdf-compare/README.md)：

```bash
# 多份文档与第一份比较，生成可离线查看的图文差异报告
ofd-compare -o comparison.html original.ofd revised.ofd final.ofd

# PDF 审阅；回归模式可加 --profile regression，有差异时退出码为 1
mkdir -p /tmp/ofd/pdf-compare
pdf-compare -o /tmp/ofd/pdf-compare/review.html original.pdf revised.pdf
pdf-compare --profile regression --structure -o /tmp/ofd/pdf-compare/structure.html baseline.pdf actual.pdf
```

`pdf-compare` 默认使用 Poppler，未安装时可指定 `--pdf-backend pdfium` 使用内嵌后端。
退出码：`0` 成功，`1` 启用差异失败且发现差异，`2` 参数错误，`3` 处理失败。

### 加密与解密

```bash
# 口令文件按原始 UTF-8 字节读取，保留空格和换行
ofd-crypt encrypt --password-file password.txt -o encrypted.ofd input.ofd
ofd-crypt decrypt --password-file password.txt -o plain.ofd encrypted.ofd
```

GM/T 0099-2020 加解密使用不提供认证的 CBC；解密成功不证明内容未被篡改、证书可信或签名有效。
重要场景请独立验证签名和完整性证据，组合方式见[安全能力指南](docs/SECURITY.md)，
格式约定与限制见[密码功能说明](docs/OFD-CRYPTO.md)。

## Go API

在已有 Go 项目中添加依赖，Go 工具链要求以 [go.mod](go.mod) 为准：

```bash
go get github.com/zc310/ofd@latest
```

下面是一个完整的 OFD 转 PDF 示例。转换入口的首参是 `context.Context`，长任务可传入
带取消或超时的上下文：

```go
package main

import (
	"context"
	"log"
	"os"

	"github.com/zc310/ofd/pkg/converter"
)

func main() {
	output, err := os.Create("output.pdf")
	if err != nil {
		log.Fatal(err)
	}

	err = converter.PDF(context.Background(), "input.ofd", output)
	closeErr := output.Close()
	if err != nil {
		log.Fatal(err)
	}
	if closeErr != nil {
		log.Fatal(closeErr)
	}
}
```

转换失败或取消时，应丢弃部分输出。输入类型、页码、字体与缓存配置见 [Go API 使用指南](docs/GO-API.md)。

<details>
<summary>按任务查找 Go 包和示例</summary>

| 需求 | Go 入口 |
|---|---|
| 标准常量与 XML 声明模型 | [`pkg/spec`](https://pkg.go.dev/github.com/zc310/ofd/pkg/spec)、[公开范围与使用边界](docs/GO-API.md#标准数据模型) |
| 转换与渲染 | [`pkg/converter`](https://pkg.go.dev/github.com/zc310/ofd/pkg/converter)、[可运行示例](pkg/converter/examples_test.go)、[PDF 与多页 PNG 并行选项](docs/GO-API.md) |
| 生成缩略图 | [`pkg/thumbnail`](pkg/thumbnail/README.md)：OFD 首页、ZIP 首张图片或单张图片的 PNG 缩略图；[ofd-thumbnailer](cmd/ofd-thumbnailer/README.md) 提供桌面缩略图命令 |
| 导入 PDF、Markdown 等格式 | [按需注册导入器](docs/GO-API.md#导入其他格式)、[配置外部转换命令](docs/GO-API.md#接入外部-pdf-后端)、[Markdown 排版与字体](pkg/converter/import/markdown/README.md) |
| 按页渲染、文字、搜索与导航 | [`pkg/reader` 库指南](pkg/reader/README.md)、[接入示例](docs/GO-API.md#接入按页阅读接口)、[API 文档](https://pkg.go.dev/github.com/zc310/ofd/pkg/reader) |
| 创建 OFD 与流式写出 | [`pkg/creator` 库指南](pkg/creator/README.md) |
| 自动排版、主题与提示框 | [`pkg/creator/flow` 流式创作](pkg/creator/flow/README.md) |
| 通用业务报告与 OFD/PDF 输出 | [`pkg/report` 库指南](pkg/report/README.md)、[Go 示例](pkg/report/examples_test.go) |
| 分析与校验报告 | `analyzer.RenderOFD/RenderPDF`、[`pkg/validator/report`](pkg/validator/report/README.md) |
| OFD / PDF 混合合并 | [`pkg/merge`](pkg/merge/README.md)：按目标格式转换并拼接，输出 PDF 或单文档 OFD |
| 合并、拼页、重排与拆分 | [`pkg/creator/merge`](https://pkg.go.dev/github.com/zc310/ofd/pkg/creator/merge)、[`pkg/creator/split`](pkg/creator/split/README.md)、[合并与选页说明](cmd/ofd-creator/README.md#合并多个-ofd) |
| 条目编辑与水印 | [`pkg/creator/replace`](https://pkg.go.dev/github.com/zc310/ofd/pkg/creator/replace)、[`pkg/creator/watermark`](https://pkg.go.dev/github.com/zc310/ofd/pkg/creator/watermark) |
| 签署、生成印章和验证 | [`pkg/sign` 库指南](pkg/sign/README.md) |
| 检查加密元数据与加解密 OFD | [`pkg/crypt` 库指南](pkg/crypt/README.md)、[密码功能与实现约定](docs/OFD-CRYPTO.md) |
| 整包完整性检查及安全能力组合 | [`pkg/integrity` 库指南](pkg/integrity/README.md)、[安全能力指南](docs/SECURITY.md) |
| 文档对比 | [`pkg/compare` 库指南](pkg/compare/README.md) |
| 长期保存转换与改动计划 | [`pkg/archive/preserve`](https://pkg.go.dev/github.com/zc310/ofd/pkg/archive/preserve)、[输入限制与处理边界](cmd/ofd-archive/README.md#长期保存处理preserve) |

</details>

### 接入约定

<details>
<summary>输入限制、资源访问、文档权限与 JSON 字段规则</summary>

- **输入与输出**：输入类型、页码、DPI、缓存和字体等细节见 [Go API 使用指南](docs/GO-API.md)。
  转换取消或失败后应丢弃部分输出，并处理调用方输出文件的关闭错误。
  图像转换必须提供输出目标；Office、HTML/MHTML、XPS 的字节或 Reader 临时输入
  可用 `converter.WithTempInputLimit(n)` 限制字节数，默认不限制。
  `converter.Convert` 的 `from` 留空时，字节和 Reader 输入可识别 OFD 及已注册的
  PDF、PNG、JPEG、经典 TIFF；自定义导入器可实现 `converter.Sniffer`。
  ZIP Reader 会读完以检查中央目录，识别规则见[导入其他格式](docs/GO-API.md#导入其他格式)。
  Markdown 图片默认只加载文档目录内的相对路径或内联数据，禁止绝对路径和符号链接越界；
  `converter.WithAllowRemoteResources(true)` 或 CLI `--allow-remote` 可允许下载公网 HTTP(S) 图片。
  单图 16 MiB、每篇累计 64 MiB，详见[图片资源访问策略](pkg/converter/import/markdown/README.md#图片资源访问策略)。
- **文档权限**：阅读、导出、编辑和签署等入口执行对应权限及有效期检查，策略与显式诊断授权见
  [阅读器权限策略](docs/GO-API.md#阅读器权限策略)。归档检查、原件保存与长期保存处理属于独立用途，
  不因声明或过期拒绝；业务归档授权与访问控制由调用方负责，普通阅读/导出权限不因此豁免。
- **JSON 契约**：请求、配置和创建清单的字段名区分大小写，同一对象中的字段不能重复。
  报告与服务响应应按字段解析，map 键不保证输出顺序。

</details>

独立应用接入示例：[ofd-viewer](https://github.com/zc310/ofd-viewer)、
[ofd-toolbox](https://github.com/zc310/ofd-toolbox)。

### 系统字体缓存

首次查找系统字体时，默认在 `os.UserCacheDir()` 下的 `zc310/ofd/fonts.gob` 保存字体元数据。
后续进程按文件路径、大小和修改时间复用索引。安装或删除字体后，新进程会更新索引。
如需强制重建，可删除该文件。缓存目录不可写时仍可正常转换。WASM 不使用磁盘索引。

## 阅读器

| 阅读器 | 平台 | 定位与入口 |
|---|---|---|
| [ofd-viewer（Gio）](cmd/ofd-viewer/README.md) | Windows、macOS、Linux、Android、浏览器 | 不依赖 WebView；连续阅读、缩略图、目录/书签导航及桌面端 PDF/图片/文本导出；[Web 体验](https://zc310.github.io/ofd/fyne/)。 |
| [ofd-wasm](cmd/ofd-wasm/README.md) | 浏览器 | [在线阅读](https://zc310.github.io/ofd/wasm/)；文字选择、搜索、导航、图层、附件和签名检查，提供 WASM API 与 Worker 协议。 |

浏览器版本在本地处理文档，本地启动方式见 [WASM 构建与运行](docs/BUILDING.md#浏览器阅读器)。
加密文档解锁、附件与媒体预览、导出范围及资源预算见对应阅读器文档；印章预览不代表签名有效或证书可信。

### 桌面版系统要求对照

以下为运行条件概览，不代表所有系统组合均已实机验证；具体要求以实际发布包和阅读器文档为准。

| 平台 | Gio 版 `ofd-viewer` |
|---|---|
| Windows | Windows 10/11，需要 OpenGL 图形驱动，不依赖 WebView2 |
| macOS | 最低系统版本取决于实际构建使用的 Go 工具链 |
| Linux | X11/Wayland、OpenGL 及相应运行库，不依赖 GTK/WebKit |
| Android | ARM64 / x86_64，仅支持 64 位系统；最低系统版本以 Gio 构建的 APK 为准 |

正式 Windows 构建均不支持 Windows 7/8/8.1；Linux 还受构建机 glibc 和图形库版本约束。
详细依赖与平台差异见 [Gio 阅读器说明](cmd/ofd-viewer/README.md)。

## 构建与打包

Go 工具链要求以 [go.mod](go.mod) 为准。在仓库根目录执行，发行版本由
[Makefile](Makefile) 的 `VERSION` 统一注入：

```bash
# 当前平台的命令行工具
make build-tools

# 当前平台的命令行工具与 PageDiff ZIP 包
make package-tools

# 当前平台的桌面阅读器、命令行工具与 PageDiff 包
make package-desktop
```

构建输出默认位于 `/tmp/ofd/.build`，发布包位于 `/tmp/ofd/dist`，可通过
`BUILD_DIR`、`DIST_DIR` 覆盖。正式发布的命令行工具和 PageDiff 使用 `CGO_ENABLED=0`；
阅读器、共享库和 `ofd-server` Docker 镜像按各自的需要使用 CGO。本地构建可通过
`CGO_ENABLED` 指定。Android、WASM、DEB/RPM、交叉编译与系统依赖见
[构建指南](docs/BUILDING.md)，完整目标可运行 `make help` 查看。

## 支持清单与工具文档

支持清单区分已支持、部分支持和暂不支持，记录能力边界与兼容处理：

| 格式 | 支持范围与限制 |
|---|---|
| OFD | [解析、创建、渲染、校验与阅读](docs/OFD-SUPPORT.md) |
| PDF | [PDF 转 OFD、资源预算与诊断](docs/PDF-SUPPORT.md) |
| Office | [Office 转 OFD/PDF](docs/OFFICE-SUPPORT.md) |
| HTML/MHTML | [浏览器打印与格式转换](docs/HTML-SUPPORT.md) |
| CSV/TSV | [表格导入、编码与字体](docs/CSV-SUPPORT.md) |
| EML 邮件 | [邮件正文、CID 图片与原附件保留](docs/EML-SUPPORT.md) |
| SVG | [矢量图导入与纸张设置](docs/SVG-SUPPORT.md) |

工具的参数与退出码见[功能表中的文档](#功能特性)。[运行截图](docs/SCREENSHOTS.md)可直接预览阅读器、比较工具与报告；标准资料与维护入口汇总在
[文档目录](docs/README.md)；各版本更新见 [RELEASES](RELEASES.md)，
已发布接口的破坏性变更见 [CHANGELOG](CHANGELOG.md)。
指定版本的性能测试见 [ofd-performance](https://github.com/zc310/ofd-performance)，结果见[性能趋势](https://zc310.github.io/ofd-performance/)。
交叉库性能对比见 [ofd-benchmark](https://github.com/zc310/ofd-benchmark)，实际表现取决于
文档样本、字体、操作系统和运行环境。

## OFD 简介

OFD（Open Fixed-layout Document）是中国电子文件领域常用的版式文档格式，适用于
电子证照、电子发票、数字档案和公文。文件通常以 ZIP 容器组织 XML、页面、文字、
路径、图片、字体、附件和签名等资源，并保留相应的布局和绘制信息。

GB/T 33190-2016 等标准的官方查询链接见[标准资料索引](docs/README.md#标准资料)。
项目不随仓库分发标准全文；不同生产方的扩展与兼容处理见 [OFD 支持清单](docs/OFD-SUPPORT.md)。

## 许可证

本项目基于 Apache License 2.0 发布，声明见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
第三方依赖的来源与许可见 [THIRD-PARTY-LICENSES](THIRD-PARTY-LICENSES)，测试样例来源见
[testdata/README.md](testdata/README.md)，项目图标的来源与许可见[图标说明](docs/branding/README.md)。

使用本项目及其输出结果前，请阅读 [免责声明](DISCLAIMER.md)。本项目不保证所有 OFD
文件的解析、转换、校验或渲染结果适用于特定业务、法律或合规场景。如发现仓库、文档
或示例中可能存在侵权内容，请通过 [GitHub Issues](https://github.com/zc310/ofd/issues/new)
联系维护者。
