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

用 Go 解析、创建、转换、渲染、校验和分析 OFD 文档。提供 Go API、命令行工具、
HTTP 服务、Rust/Python/Node.js/C 转换接口，以及桌面、Android 和浏览器阅读器。

| 想做什么 | 入口 |
|---|---|
| 在线体验 | [OFD Toolbox](https://zc310.github.io/ofd-toolbox/)、[浏览器阅读器](https://zc310.github.io/ofd/wasm/) |
| 下载应用或命令行工具 | [GitHub Releases](https://github.com/zc310/ofd/releases)、[发布包下载指南](docs/RELEASE-ASSETS.md)（文件名、系统与架构对应表） |
| 转换、创建和检查文档 | [快速开始](#快速开始)、[功能特性](#功能特性) |
| 选择桌面、Android 或浏览器阅读器 | [阅读器](#阅读器) |
| 查看阅读器、比较工具与报告截图 | [运行截图](docs/SCREENSHOTS.md)（点击预览图查看原图） |
| 让 AI 调用命令行工具 | [CLI Skill](SKILL.md)（工具选择、命令示例与安全边界） |
| 接入自己的 Go 项目 | [Go API](#go-api)、[库使用指南](docs/GO-API.md) |
| 在 Rust、Python、Node.js 或 C 中转换文档 | [Rust](bindings/rust/README.md)、[Python](bindings/python/README.md)、[Node.js](bindings/nodejs/README.md)、[C 共享库](cmd/ofd-shared/README.md) |
| 组合签名、加密与完整性保护 | [安全能力指南](docs/SECURITY.md) |
| 从源码运行和打包 | [构建与打包](#构建与打包)、[构建指南](docs/BUILDING.md) |
| 查询兼容性与标准资料 | [支持清单](#支持清单与工具文档)、[文档目录](docs/README.md) |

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

图片输出默认使用 150 DPI 和白色背景，`--page` 使用多文档体合并后的全局页码。
OFD 转 PDF 默认不新增有损图片压缩。批量转换、压缩选项和退出码见
[转换工具说明](cmd/ofd-converter/README.md)。

常规 OFD 转 PDF、图片及 PDF、CSV/TSV 导入使用 Go 实现。Office、HTML、EML、SVG、XPS 和 OCR 的
外部工具要求见 [运行依赖](docs/BUILDING.md#运行依赖)，PDF 图像与格式支持范围见
[PDF 支持清单](docs/PDF-SUPPORT.md)。

### 创建与检查

```bash
# 从 YAML 或 JSON 清单创建 OFD
ofd-creator -i document.yaml -o result.ofd --validate

# 校验与分析
ofd-validator --format text input.ofd
ofd-analyzer --format json input.ofd

# 多份文档与第一份比较，生成可离线查看的图文差异报告
ofd-compare -o comparison.html original.ofd revised.ofd final.ofd

# PDF 审阅；回归模式可加 --profile regression，有差异时退出码为 1
mkdir -p /tmp/ofd/pdf-compare
pdf-compare -o /tmp/ofd/pdf-compare/review.html original.pdf revised.pdf
pdf-compare --profile regression --structure -o /tmp/ofd/pdf-compare/structure.html baseline.pdf actual.pdf
```

PageDiff 是支持 Linux、Windows 和 macOS 的桌面对比工具，可比较 TXT 文字、OFD/PDF 文档、
PNG/JPEG/WebP 图片，也支持 TXT 与文档的文字核对、图片与文档指定页的画面对比。
提供差异导航、可调透明度叠加和离线 HTML 导出，使用 MyGo 原生界面，支持简体中文、繁体中文和英文。
文档之间支持独立页范围、指定页对和渲染 DPI；局部比较只处理所选页的文字和画面，适合分段核对大文档。
画面比较设置支持最小区域变化像素数和密度（默认 1 像素、5%），仅过滤差异框，保留原始变化统计与相同判定。
「重新比较」保存成功任务的文件及比较条件，可按原条件重比最新文件，也可调整范围后再开始。
页头显示应用图标，Windows 和 Linux 可单击打开窗口操作菜单。
比较规则、参数和示例见 [PageDiff 使用说明](cmd/pagediff/README.md)。

再次选择输入文件时，选择框默认打开当前侧文件所在目录；当前侧尚未选文件时使用另一侧目录。

在 Linux 或 macOS 上运行 `make pagediff` 可一次生成 Linux、Windows 的 amd64 和 arm64 ZIP，以及 Linux、Windows、macOS 通用架构 ZIP。Linux 和 Windows 通用包内各含两个程序，解压后按系统架构选择。`make package-pagediff-zip` 可单独生成当前目标平台的 ZIP；Linux 单架构包解压后运行 `./PageDiff/pagediff`。`make linux-universal`、`make windows-universal` 和 `make macos-universal` 分别生成对应通用包，Linux 交叉构建的 macOS 应用需在 macOS 上签名。`package-tools` 统一包含 PageDiff ZIP，桌面及跨架构入口复用它；Linux 交叉打包 macOS 命令行工具时跳过 PageDiff 应用包。`make package-pagediff-linux` 生成带启动菜单、任务栏图标和运行依赖声明的 DEB / RPM，支持 Linux amd64 和 arm64。[PageDiff 安装与打包](cmd/pagediff/README.md)

OFD 与 PDF 比较均先复制输入快照；文字、结构和画面读取同一份副本，复制完成后的源文件更新不影响已复制的输入，结束后清理快照。

各类报告均记录渲染器与工具版本、平台、可获取的构建信息，以及可用的 Fontconfig 字体清单和摘要，便于复现比较环境。HTML 中可展开“渲染环境”查看。

创建清单见 [creator 示例](cmd/ofd-creator/examples)，对比报告选项见
[OFD 对比说明](cmd/ofd-compare/README.md)和 [PDF 对比说明](cmd/pdf-compare/README.md)。

### 加密与解密

```bash
# 口令文件按原始 UTF-8 字节读取，保留空格和换行
ofd-crypt encrypt --password-file password.txt -o encrypted.ofd input.ofd
ofd-crypt decrypt --password-file password.txt -o plain.ofd encrypted.ofd
```

GM/T 0099-2020 加解密使用不提供认证的 CBC；解密成功不证明内容未被篡改、证书可信或签名有效。
重要场景请独立验证签名和完整性证据，组合方式见[安全能力指南](docs/SECURITY.md)，
格式约定与限制见[密码功能说明](docs/OFD-CRYPTO.md)。

## 功能特性

| 场景 | 能力与工具 |
|---|---|
| 文档转换 | [ofd-converter](cmd/ofd-converter/README.md)：OFD 导出 PDF、PS、TeX（PGF）、DOCX、HTML、文本、Markdown、PNG/JPG/WebP、TIFF、SVG；PDF、Markdown、Office、HTML/MHTML、图片、XPS、EML、SVG、CSV/TSV 导入 OFD。 |
| 创建与编辑 | [ofd-creator](cmd/ofd-creator/README.md)：JSON/YAML 清单、数据模板、自动排版与配置导出；OFD/PDF 混合合并、拆分、选页重排、页面叠加、水印与条目替换。 |
| 规范校验 | [ofd-validator](cmd/ofd-validator/README.md)：ZIP、XML、XSD、引用、语义与摘要检查，提供分阶段状态和问题定位。 |
| 结构分析 | [ofd-analyzer](cmd/ofd-analyzer/README.md)：分析文档结构、资源与签名，展示包目录树，生成多种格式的分析报告。 |
| 文档对比 | [ofd-compare](cmd/ofd-compare/README.md)：OFD 目录、XML、文字与画面对比；[pdf-compare](cmd/pdf-compare/README.md)：PDF 审阅与回归、页面配对、文字位置及视觉区域。均支持 HTML、JSON、文本和 Markdown。 |
| 档案预检与处理 | [ofd-archive](cmd/ofd-archive/README.md)：归档预检、准备目录、固定性验证，以及长期保存转换与改动计划。 |
| 发票处理 | [ofd-invoice](cmd/ofd-invoice/README.md)：增值税电子发票、铁路电子客票抽取，JSON/CSV/XLSX 汇总、去重与 PDF 合并打印。 |
| 电子证照 | [`pkg/certificate`](pkg/certificate/README.md)：标引、基础元数据与标识检查；[`workflow`](pkg/certificate/workflow/README.md) 提供原件锁定与加注件工作流，不代表全面合规。 |
| 电子印章与签名 | [ofd-seal](cmd/ofd-seal/README.md) 生成 SES V4 印章；[`pkg/sign`](pkg/sign/README.md) 支持签章、普通数字签名、外部签署与完整验证；[ofd-creator](cmd/ofd-creator/README.md#独立签署与普通签名追加) 支持签名追加与移除。 |
| OFD 加解密 | [ofd-crypt](cmd/ofd-crypt/README.md)：口令/证书、多接收者、按范围加密、多层解密和只读解密视图。 |
| 完整性保护 | [`pkg/integrity`](pkg/integrity/README.md) 与 [ofd-crypt integrity](cmd/ofd-crypt/README.md)：带时间戳清单、内容覆盖及引用闭包检查。 |
| 阅读器 | [桌面、Android 与浏览器阅读器](#阅读器)，提供独立应用、在线入口和 WASM API。 |
| HTTP 服务 | [ofd-server](cmd/ofd-server/README.md)：同步/异步转换、ZIP 图片包合成 OFD、图片 OCR、远程产物传输与 OpenAPI 文档。 |
| Linux 桌面集成 | [ofd-thumbnailer](cmd/ofd-thumbnailer/README.md)：OFD 首页及 ZIP 包内图片缩略图，提供 ZIP、DEB 和 RPM 安装包。 |

校验器与分析器均支持文本、Markdown、JSON、OFD、PDF 和 XLSX 报告；未执行的检查不代表通过。
Go 项目可调用各自的报告接口；通用业务报告可直接使用 [`pkg/report`](pkg/report/README.md)
排版并输出 OFD/PDF，默认采用 Fluent 2 主题，复用相同的字体处理、分页、表格和页码。
可通过 `report.Options.Theme` 或命令行 `--theme` 选择 `material`、`material2`、`material3`、
`fluent2`、`carbon` 和 `bootstrap5`；分析、校验报告选项也提供 `Theme` 字段。
支持内存中的嵌入字体；批量报告可通过 `LoadFonts`/`ParseFonts` 和 `NewWithFonts` 复用已加载字体。
证照标引的清单写法与校验开关见 [创建示例](cmd/ofd-creator/README.md#电子证照标引入口)，
元数据格式或数学验签通过不代表证照业务可信，仍需信任、吊销证据与机构角色授权。

PDF 比较默认使用 Poppler（`pdftotext`、`pdftoppm`）；`--pdf-backend pdfium` 可选择内嵌 WebAssembly 后端，
同时提供文字提取和渲染，无需安装外部 PDF 工具。一次比较固定后端，失败不自动切换，报告记录实际后端。
支持离线 HTML 与同次比较的 JSON 输出；
HTML 可框选并导出忽略区域。`--progress` 向标准错误显示进度，`--timeout 5m` 限制总处理时间。
关闭视觉比较时，报告在结论旁提示未检查画面及无可比较文字的页面。
退出码：`0` 成功，`1` 启用差异失败且发现差异，`2` 参数错误，`3` 处理失败；审阅模式默认允许差异，
回归模式默认有差异返回 `1`。安装与范围见 [PDF 比较工具](cmd/pdf-compare/README.md)。

签名验收应检查完整结论 `Result.FullyValid()`，而非仅检查数学验签结果。
外部签署协议示例见 [ofd-signer-demo](cmd/ofd-signer-demo/README.md)。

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

| 需求 | Go 入口 |
|---|---|
| 标准常量与 XML 声明模型 | [`pkg/spec`](https://pkg.go.dev/github.com/zc310/ofd/pkg/spec)、[公开范围与使用边界](docs/GO-API.md#标准数据模型) |
| 转换与渲染 | [`pkg/converter`](https://pkg.go.dev/github.com/zc310/ofd/pkg/converter)、[可运行示例](pkg/converter/examples_test.go) |
| 导入 PDF、Markdown 等格式 | [按需注册导入器](docs/GO-API.md#导入其他格式)、[Markdown 排版与字体](pkg/converter/import/markdown/README.md) |
| 按页渲染、文字、搜索与导航 | [`pkg/reader`](https://pkg.go.dev/github.com/zc310/ofd/pkg/reader)、[接入示例](docs/GO-API.md#接入按页阅读接口) |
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

### 接入约定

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
| [ofd-viewer-wails](cmd/ofd-viewer-wails/README.md) | Windows、macOS、Linux、Android | **实验性**；原生 Go 渲染，与浏览器共用界面，支持搜索、导航、附件预览、导出及桌面打印。 |

浏览器版本在本地处理文档，本地启动方式见 [WASM 构建与运行](docs/BUILDING.md#浏览器阅读器)。
加密文档解锁、附件与媒体预览、导出范围及资源预算见对应阅读器文档；印章预览不代表签名有效或证书可信。
Wails 使用独立构建入口；Wails Android 暂不支持原生打印。

### 桌面版系统要求对照

以下为运行条件概览，不代表所有系统组合均已实机验证；具体要求以实际发布包和阅读器文档为准。

| 平台 | Gio 版 `ofd-viewer` | Wails 版 `ofd-viewer-wails` |
|---|---|---|
| Windows | Windows 10/11，需要 OpenGL 图形驱动，不依赖 WebView2 | Windows 10/11，需要 WebView2 Runtime；安装包不捆绑该运行时 |
| macOS | 最低系统版本取决于实际构建使用的 Go 工具链 | 同样受 Go 工具链限制，另需系统 WKWebView 支持界面所用的网页功能 |
| Linux | X11/Wayland、OpenGL 及相应运行库，不依赖 GTK/WebKit | 默认 GTK4、WebKitGTK 6.0 及桌面图形环境，以 Ubuntu 24.04+ 为发行适配目标 |
| Android | ARM64 / x86_64，仅支持 64 位系统；最低系统版本以 Gio 构建的 APK 为准 | Android 7.0 / API 24 及以上，ARM64 / x86_64，需现代系统 WebView |

正式 Windows 构建均不支持 Windows 7/8/8.1；Linux 还受构建机 glibc 和图形库版本约束。
详细依赖与平台差异见 [Gio 阅读器说明](cmd/ofd-viewer/README.md)、
[Wails 系统要求](cmd/ofd-viewer-wails/README.md#系统要求)，移动端差异见
[Wails Android 说明](cmd/ofd-viewer-wails/README.md#android-构建与差异)。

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
`BUILD_DIR`、`DIST_DIR` 覆盖。Android、WASM、DEB/RPM、交叉编译与系统依赖见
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
[文档目录](docs/README.md)；已发布接口的破坏性变更见 [CHANGELOG](CHANGELOG.md)。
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
