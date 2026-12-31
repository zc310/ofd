# 构建与打包

以下命令均在仓库根目录执行。需要 Go 1.27.2 或更高版本，具体要求以 [go.mod](../go.mod) 为准，发行版本由
[Makefile](../Makefile) 的 `VERSION` 统一注入。

使用预编译程序时，文件名、系统架构和安装包格式的对应关系见[发布包下载指南](RELEASE-ASSETS.md)。
GitHub 自动发布会将该指南放在自动生成的更新记录之前。

## 从源码运行

命令行工具位于 `cmd/`，可用 `go run` 直接运行，例如：

```bash
go run ./cmd/ofd-converter testdata/ofd-creator/helloworld.ofd /tmp/helloworld.pdf
go run ./cmd/ofd-validator --format text testdata/ofd-creator/helloworld.ofd
```

## 构建与发布包

```bash
# 当前平台的命令行工具
make build-tools

# 当前平台的 Rust/C 转换共享库（需要 C 编译器）
make build-shared

# 同时生成共享库 ZIP、版本清单和 SHA-256
make package-shared

# 当前平台的 Python PyPI wheel（需要 C 编译器；Windows 需先解决运行时 DLL 依赖）
make package-python

# 当前平台的 Node.js npm 主包和原生平台包（需要 Node.js 22+ 和 C 编译器）
make package-nodejs

# 当前平台的命令行工具与 PageDiff ZIP 包
make package-tools

# 当前平台的桌面阅读器、命令行工具与 PageDiff 包
make package-desktop

# Android APK
make package-viewer-android

# 浏览器阅读器 Web 包
make package-wasm-web
```

构建输出默认位于 `/tmp/ofd/.build`，发布包位于 `/tmp/ofd/dist`，可通过 Make 变量
`BUILD_DIR`、`DIST_DIR` 覆盖。工具 ZIP 包包含二进制与对应 README。

正式发布的命令行工具和 PageDiff 使用 `CGO_ENABLED=0`；阅读器和共享库按平台需要
使用 CGO，`ofd-server` Docker 镜像继续使用 CGO 和系统 `libwebp` 编码。
发布流程会检查各平台命令行 ZIP，以及 Linux、Windows PageDiff ZIP 中程序的 Go 构建信息。
本地 Makefile 构建默认使用 `CGO_ENABLED=1`，可传 `CGO_ENABLED=0` 关闭；
Linux ARM64、从 Linux 交叉构建的 macOS 命令行工具及部分打包目标另有固定设置。
关闭 CGO 后，目标系统仍需满足 Go 运行时、CPU 及所用外部转换程序的要求。

`make build-shared` 单独输出 `libofd` 共享库和 C 头文件到
`/tmp/ofd/.build/shared/<GOOS>-<GOARCH>`，可用 `SHARED_DIR` 覆盖。
该目标始终启用 CGO，交叉构建需要目标 C 工具链；Rust/Python/Node.js 绑定通过 `OFD_LIB_DIR`
链接或加载共享库。调用示例、运行时加载与平台限制见
[Rust 转换接口](../bindings/rust/README.md)、[Python 转换接口](../bindings/python/README.md)
和 [Node.js 转换接口](../bindings/nodejs/README.md)。
`make test-rust`、`make test-python` 可构建共享库并运行对应跨语言测试。
Node.js 先运行 `npm ci --ignore-scripts --prefix bindings/nodejs`，再运行 `make test-nodejs`。
`make package-shared` 生成 `gofd-native-<系统>-<架构>.zip` 和 `.zip.sha256`，
包含共享库、C 头文件、许可证、独立说明及版本/ABI 清单，Windows 另附导入库。
Linux/macOS 使用本机 CGO 构建，Windows 使用对应 MinGW 工具链。

推送与 Makefile、Rust 元数据一致的 `v<版本>` tag 后，
[Release](../.github/workflows/release.yml) 会生成 Linux/macOS/Windows 的
amd64/arm64 共享库包并上传 GitHub Release，再调用
[Rust 发布工作流](../.github/workflows/crates.yml) 验证并发布 `gofd-sys`、`gofd` 到 crates.io。
手动重跑 Rust 发布也会检查配套原生包是否完整公开。仓库需配置 Actions Secret
`CARGO_REGISTRY_TOKEN`；重复运行跳过已有版本。配置和维护步骤见
[Rust 发布维护](../bindings/rust/README.md#发布维护)。

推送与 Makefile、Python 元数据一致的 `v<版本>` tag 后，Release 在完成原生包上传后
还会调用 [PyPI 发布工作流](../.github/workflows/pypi.yml)：从 Release 下载 Linux
amd64/arm64 与 macOS amd64/arm64 的原生 ZIP，构建带平台标签的 `gofd` wheel 并上传。
仓库需配置 Actions Secret `PYPI_API_TOKEN`；重复运行跳过已有 wheel。
Windows wheel 待运行时 DLL 依赖验证后启用。

Release 同时调用 [npm 发布工作流](../.github/workflows/npm.yml)，复用上述四个
Linux/macOS 原生 ZIP，先发布 `gofd-<系统>-<架构>` 平台依赖，再发布 `gofd` 主包。
仓库需配置 `NPM_TOKEN`；主包、平台依赖与 lockfile 版本须与 Makefile 一致。
重复运行跳过已发布版本，维护和预检方式见 [Node.js SDK](../bindings/nodejs/README.md#发布维护)。

`make package` 会构建桌面、命令行、Android 和 WASM 包，并在 Linux 主机上生成配置启用
的交叉平台包。只构建单个工具可使用 `make package-converter`、`make package-validator`、
`make package-invoice`、`make package-crypt` 等目标；完整列表见 `make help`。

默认 `make`（`all`）在 `package` 的产物之外，生成当前 Linux amd64/arm64 架构的缩略图
DEB 和 RPM；Linux 主机启用 ARM64 交叉打包时，也生成 ARM64 的两种格式，同一架构只打包一次。
执行默认 `make` 前先运行 `make install-nfpm` 并将 `$(go env GOPATH)/bin` 加入 PATH，
或设 `NFPM=/path/to/nfpm`。`make package`、`make package-desktop`、`make package-tools`
和 `make package-arm64` 保持原有范围，不附加缩略图 DEB/RPM；工具包仍为 ZIP。

Linux 缩略图工具另提供 `make package-thumbnailer-deb`、`make package-thumbnailer-rpm`
和同时生成两者的 `make package-thumbnailer-linux`。先执行 `make install-nfpm` 并将
`$(go env GOPATH)/bin` 加入 PATH；可设 `NFPM=/path/to/nfpm`。版本仍由 `VERSION` 提供，
支持 `GOOS=linux GOARCH=amd64` 和 `GOOS=linux GOARCH=arm64`，均单独静态编译。
DEB/RPM 默认写入 `/tmp/ofd/dist`，发布工作流会在两个 Linux 任务中构建并上传这些安装包。
安装、卸载和包内容检查见 [缩略图工具说明](../cmd/ofd-thumbnailer/README.md#制作-deb--rpm)。

桌面阅读器使用 `make package-viewer-deb`、`make package-viewer-rpm`，或
`make package-viewer-linux` 同时生成两种安装包，配置位于 `cmd/ofd-viewer/nfpm.yaml`。
支持 Linux amd64/arm64，始终启用 CGO，需要目标架构的 OpenGL/X11/Wayland 开发库和 binutils。
两个 Linux Release 任务会在原生 runner 上验证并上传 viewer 的 DEB/RPM；
安装包包含桌面入口、图标、OFD MIME 定义和运行依赖。
完整用法见 [阅读器打包说明](../cmd/ofd-viewer/README.md)。

PageDiff 使用 `make GOOS=linux GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip`
生成 Linux 免安装 ZIP（ARM64 将架构改为 `arm64`），需要 Go 和 Python 3。
输出为 `/tmp/ofd/dist/pagediff-linux-<架构>.zip`，解压后运行 `./PageDiff/pagediff`。
`package-tools` 统一包含 PageDiff ZIP，`package-desktop`、`package-arm64` 和两个
`package-windows-*` 入口复用它；PageDiff 始终单独以 `CGO_ENABLED=0` 构建。
从 Linux 交叉打包 macOS 命令行工具时自动跳过 PageDiff 应用包。

PageDiff 使用 `make package-pagediff-linux` 同时生成 DEB 和 RPM，也可分别运行
`make package-pagediff-deb`、`make package-pagediff-rpm`。需要 nFPM，支持
`GOOS=linux GOARCH=amd64` 和 `GOOS=linux GOARCH=arm64`；使用独立的
`CGO_ENABLED=0` 构建，运行时由系统提供 GTK 4、OpenGL、Zenity、Poppler 和
Fontconfig，不依赖 WebKitGTK。包内包含启动菜单、图标、许可及 README；两个 Linux Release
任务会构建并上传。安装方式见 [PageDiff 说明](../cmd/pagediff/README.md#制作和安装-deb--rpm)。

Windows 使用 `make GOOS=windows GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer`
（ARM64 将架构改为 `arm64`），安装器需要 NSIS。macOS 在原生系统运行
`make GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 package-pagediff-dmg`
（Intel 将架构改为 `amd64`），通过 MyGo CLI 同时生成 ZIP 和 DMG；
CLI 版本读取 `go.mod` 的 MyGo 依赖，自动通过 `go run` 调用，版本仍由 Makefile 注入。
README 和许可文件随应用放入 `Contents/Resources/Documentation`。详细依赖及签名状态见
[PageDiff 说明](../cmd/pagediff/README.md#windows-和-macos)。

## 平台依赖与交叉编译

| 目标                                                    | 要求与范围                                                                                    |
|---------------------------------------------------------|-----------------------------------------------------------------------------------------------|
| `package-viewer`                                        | 当前平台 Gio 阅读器；Linux 和 macOS 需要 CGO，Linux 需要图形开发库。                           |
| `package-arm64`                                         | Linux ARM64 命令行工具和 PageDiff ZIP，`CGO_ENABLED=0`，跳过 Gio viewer。 |
| `package-darwin-arm64` / `package-darwin-amd64`         | Linux 主机交叉编译 macOS 命令行工具，跳过 viewer。                                            |
| `package-windows-amd64`                                 | 可在 Linux 交叉打包 Windows x86_64 桌面与命令行工具，包含 PageDiff ZIP；需要 MinGW-w64，可设 `WINDOWS_CC`。 |
| `package-windows-arm64`                                 | 包含 Windows ARM64 桌面、命令行工具和 PageDiff ZIP；需要 LLVM MinGW，可设 `WINDOWS_ARM64_CC`、`WINDOWS_ARM64_CXX`，或 `CC`、`CXX`。 |
| `package-viewer-android` / `package-viewer-android-zip` | Android APK / APK ZIP，仅含 ARM64 / x86_64，需要 gogio、JDK、Android SDK 与 NDK。 |
| `package-wasm-web`                                      | WASM 浏览器阅读器及 Web 资源包。                                                              |
| `build-viewer-web`                                      | Gio Web 阅读器，需要 gogio；输出到 `cmd/ofd-viewer/wasm/`。                                   |

Windows 桌面版使用 `-H=windowsgui`，运行时不显示命令行窗口。`ofd-thumbnailer`
仅构建 Linux 版本，安装方式见[缩略图工具说明](../cmd/ofd-thumbnailer/README.md)。
阅读器的多平台构建细节见 [ofd-viewer](../cmd/ofd-viewer/README.md)。

发布流程的非 macOS ZIP 都在 Linux runner 上生成，按以下依赖准备环境：

| ZIP 类型 | Linux 构建条件 |
|---|---|
| Linux / Windows 命令行工具、PageDiff | Go、Python 3；均使用 `CGO_ENABLED=0` 构建和交叉编译 |
| Linux Gio 阅读器 | 对应架构的 Linux runner 和图形开发库；ARM64 正式包使用 ARM64 runner |
| Windows Gio 阅读器 | amd64 使用 MinGW-w64，arm64 使用 LLVM MinGW |
| Android 阅读器 ZIP | Go、gogio、JDK、Android SDK/NDK |
| WASM Web ZIP | Go；Node.js 运行脚本测试，Binaryen 优化 WASM |

`package-arm64` 从 amd64 Linux 交叉构建时跳过需要目标图形开发库的 Gio 包，
Release 在原生 ARM64 Linux 上补齐。
macOS 命令行 ZIP 可在 Linux 交叉构建；macOS `.app` ZIP 和 DMG 使用 macOS runner。
PageDiff 的 macOS 包包含最低系统版本、入口类和架构元数据，完成 ad-hoc 签名后再归档，
并校验 DMG 及挂载后的应用。通用 Go 测试在普通 CI 执行，PageDiff 打包回归和 Web 包检查
在 Release 对应的打包任务中执行；
解压 ZIP 的签名及实际 GUI 启动可用 [本地校验脚本](../cmd/pagediff/packaging/verify_macos.py) 检查。

### Windows 7 兼容工具链

Windows 7 用户可尝试使用 [XTLS/go-win7](https://github.com/XTLS/go-win7) 提供的工具链，
或参考 [thongtech/go-legacy-win7](https://github.com/thongtech/go-legacy-win7) 自行编译。
工具链仍需满足 `go.mod` 的要求。在 Linux 上交叉编译命令行工具的示例：

```bash
GOTOOLCHAIN=local make GO=/path/to/go-win7/bin/go GOOS=windows GOARCH=amd64 CGO_ENABLED=0 build-tools
```

`GOTOOLCHAIN=local` 用于固定兼容工具链。若遇到 `bcrypt.dll not found`，请检查系统是否
安装 KB2533623 或包含相应 DLL 加载功能的后续更新。桌面阅读器还需要 MinGW-w64、
Universal CRT 与 OpenGL 驱动；具体功能需在目标 Windows 7 环境中验证。

PageDiff 的 Windows 构建自动将兼容 manifest 嵌入 EXE，包含 Windows 7/8/8.1/10 声明和
新旧 DPI 设置。面向旧版系统的 amd64 ZIP/安装器仍需显式使用兼容 Go 工具链：

```bash
GOTOOLCHAIN=local make GO=/path/to/go-legacy-win7/bin/go GOOS=windows GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
```

资源工具固定为 `github.com/tc-hib/go-winres@v0.3.3`，在宿主平台运行，不需要 MinGW。
manifest 不代替运行时兼容补丁；PageDiff 界面和 Poppler 需在目标系统验证。

## 测试前准备字体（Linux）

涉及逻辑字体匹配、中文渲染和 PDF 输出的测试需要系统字体。Ubuntu/Debian 可先安装
通用字体与下载工具：

```bash
sudo apt-get update
sudo apt-get install -y fontconfig fonts-wqy-zenhei fonts-noto-cjk curl unzip
```

[Go Build & Test 工作流](../.github/workflows/go.yml) 使用共享的
[`go-builder`](https://github.com/zc310/go-builder) 镜像，其中已从
[`zispace/hanzi-fonts` 的 v1.0 发布](https://github.com/zispace/hanzi-fonts/releases/tag/v1.0)
下载 `doc-foundertype.zip`、`doc-zhongyi-etc.zip` 和 `latin-fonts.zip`，安装到镜像的
`/usr/local/share/fonts/hanzi-fonts/`，并刷新字体缓存。OFD CI 不再重复下载字体和安装通用依赖。
本地可安装到当前用户目录，无需 root 权限：

```bash
(
  set -euo pipefail
  fonts_dir="$HOME/.local/share/fonts/hanzi-fonts"
  download_dir="$(mktemp -d)"
  trap 'rm -rf "$download_dir"' EXIT
  base_url="https://github.com/zispace/hanzi-fonts/releases/download/v1.0"
  for archive in doc-foundertype.zip doc-zhongyi-etc.zip latin-fonts.zip; do
    curl --fail --location --silent --show-error \
      --retry 3 --retry-all-errors --connect-timeout 20 --max-time 300 \
      "$base_url/$archive" --output "$download_dir/$archive"
    mkdir -p "$fonts_dir/${archive%.zip}"
    unzip -q -o "$download_dir/$archive" -d "$fonts_dir/${archive%.zip}"
  done
  fc-cache -f "$fonts_dir"
)
```

各字体包分别解压到独立子目录，保留包内目录结构，避免同名文件互相覆盖。字体及压缩包
不提交到仓库。**字体版权属于原作者（字体厂商），使用时（特别是商用）请注意版权和相关限制。**
下载或打包字体不代表获得使用或再分发授权。测试样例的下载步骤见
[testdata/README.md](../testdata/README.md)。

## 共享 CI 构建镜像

镜像引用统一在 [`.github/ci/Dockerfile`](../.github/ci/Dockerfile) 的 `FROM` 中配置，
当前使用已发布的 `ghcr.io/zc310/go-builder:main`，无需先发布固定版本标签。
准备步骤使用 `docker build --pull`，每次运行获取最新的 main 镜像。
当前工作流按公开镜像配置；若保持私有，需要另行添加 GHCR 登录及相应读取权限。
`main` 是可变标签，需要严格复现构建时，可将 `FROM` 改为对应的提交 SHA 标签或镜像摘要。

Go 测试、Pages、Windows 发布、macOS 命令行交叉编译和 WASM 发布使用该镜像中的兼容 Go、
字体、交叉编译器与 Binaryen，不再挂载或下载官方 Go 覆盖镜像工具链。
[公共准备动作](../.github/actions/setup-builder/action.yml) 负责构建本地镜像引用和恢复 Go 缓存；
[容器启动脚本](../.github/ci/run.sh) 以宿主机 UID/GID 运行，保留 `GOTOOLCHAIN=local`，
并挂载工作区、Go 缓存及 `/tmp/ofd` 发布目录。Pages 的 Fyne CLI 仍由工作流在容器内安装。

Go 全量构建、测试步骤通过 `env CGO_ENABLED=1` 启用 Fyne / Gio 的图形后端；
通用容器启动脚本不设置全局 CGO 开关。Release 分别设置命令行工具和阅读器的
CGO 参数，WASM 构建关闭 CGO，共享库和 `ofd-server` Docker 镜像继续使用 CGO。

共享镜像的最终基础系统固定为 Ubuntu 24.04，用于编译和测试。
Linux 正式桌面包仍在 Ubuntu 24.04 原生 runner 上构建，与共享镜像的系统基线一致；
macOS 桌面包和 Android APK 继续使用各自的原生工具链与 SDK。
`ofd-server` 的 Docker 构建与生产运行镜像保持原有配置，不引入完整构建镜像作为运行环境。

本地复用同一镜像（需要 Docker 和镜像读取权限）：

```bash
docker build --pull --tag ofd-ci:local .github/ci
GITHUB_WORKSPACE="$PWD" bash .github/ci/run.sh go test ./pkg/spec
```

容器启动参数的回归测试不依赖 Docker：

```bash
python3 -B .github/ci/test_run.py
```

Linux 上可使用 `python3 -B .github/ci/test_tool_build.py` 验证命令行工具的 CGO
设置、Linux 动态依赖和交叉编译；该测试需要 Go、make 和 binutils 的 `readelf`。

## 浏览器阅读器

构建并通过 HTTP 启动 WASM 阅读器：

```bash
make build-wasm
python3 -m http.server 8080 --directory cmd/ofd-wasm/web
```

打开 <http://localhost:8080>，选择本地 `.ofd` 文件。WASM 需要通过 HTTP 服务加载。
API、Worker 协议与缓存说明见 [ofd-wasm](../cmd/ofd-wasm/README.md)，脚本开发和测试见
[Web 维护说明](../cmd/ofd-wasm/web/README.md)。

Gio 阅读器的 Web 版本使用已有的 <https://zc310.github.io/ofd/fyne/> 地址，构建命令为
`make build-viewer-web`，本地运行方式见 [ofd-viewer](../cmd/ofd-viewer/README.md)。

## 运行依赖

常规 OFD 转 PDF、图片及 PDF 导入使用 Go 实现。以下可选转换方向需要额外工具：

| 转换方向                   | 运行依赖                                          |
|----------------------------|---------------------------------------------------|
| Office → OFD/PDF           | LibreOffice。                                     |
| HTML/MHTML → OFD/PDF       | Chrome/Chromium。                                 |
| EML/SVG → OFD/PDF          | Chrome/Chromium；中文渲染需要可用的本机中文字体。 |
| XPS → OFD/PDF              | libgxps 的 `xpstopdf`。                           |
| 图片 → 带 OCR 文字层的 OFD | Tesseract 及对应语言包；未启用 `--ocr` 时不需要。 |
| PDF 版本审阅与回归比较     | Poppler 的 `pdftotext`、`pdftoppm`；见 [pdf-compare](../cmd/pdf-compare/README.md)。 |

PDF 的 JPX 图片使用纯 Go 解码，无需额外开发库或构建标签，支持范围见
[PDF 支持清单](PDF-SUPPORT.md)。
