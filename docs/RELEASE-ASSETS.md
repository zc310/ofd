# 发布包下载指南

在本次 Release 页面的 **Assets** 中下载文件。先按用途选工具，再按操作系统和处理器架构选包。
只想打开、阅读 OFD 文件，选择 `ofd-viewer`；需要批量转换，选择 `ofd-converter`。

## 下载校验

`SHA256SUMS` 包含本次 Release 上传附件的 SHA-256，覆盖各平台安装包、压缩包和已有
`.sha256` 文件；不包含清单自身及 GitHub 自动生成的源码压缩包。将需要的附件和
`SHA256SUMS` 下载到同一目录后，Linux 可在该目录运行：

```sh
sha256sum --check --ignore-missing SHA256SUMS
```

Windows 可在下载目录打开 PowerShell，计算文件哈希并与 `SHA256SUMS` 中对应行比较：

```powershell
Get-FileHash -Algorithm SHA256 .\pagediff-windows-universal.zip
```

macOS 可用 `shasum -a 256 文件名` 计算后比较。哈希用于检查文件完整性，不是数字签名。

## 阅读器选哪个文件

| 你的设备 | 下载文件 | 使用方式 |
|---|---|---|
| Windows，Intel 或 AMD 64 位电脑 | `ofd-viewer-windows-amd64.zip` | 解压后运行 `ofd-viewer.exe` |
| Windows，ARM64 电脑，例如搭载骁龙处理器的设备 | `ofd-viewer-windows-arm64.zip` | 解压后运行 `ofd-viewer.exe` |
| Mac，Apple Silicon（M 系列芯片） | `ofd-viewer-darwin-arm64.dmg` | 打开 DMG，将 OFD Viewer 拖到 Applications |
| Mac，Intel 处理器 | `ofd-viewer-darwin-amd64.dmg` | 打开 DMG，将 OFD Viewer 拖到 Applications |
| Linux，Intel 或 AMD 64 位电脑 | `ofd-viewer-linux-amd64.zip` | 解压后运行 `ofd-viewer`；也可选下面的 DEB/RPM 安装包 |
| Linux，ARM64 设备 | `ofd-viewer-linux-arm64.zip` | 解压后运行 `ofd-viewer`；也可选下面的 DEB/RPM 安装包 |
| Android 手机或平板 | `ofd-viewer-android.apk` | 下载后安装 APK |
| 使用浏览器阅读 | 无需下载桌面包 | 打开[在线阅读器](https://zc310.github.io/ofd/wasm/) |

桌面 ZIP 包内是可执行程序和工具说明；macOS 另提供 DMG 应用镜像，也保留 ZIP 可执行程序包。
macOS 阅读器要求 macOS 13 或以上，DMG 内应用采用 ad-hoc 签名，尚未进行
Developer ID 签名或 Apple 公证。首次打开若被系统阻止，可在“系统设置 → 隐私与安全性”
中确认来源后选择“仍要打开”。
Linux 桌面阅读器需要 OpenGL、X11/Wayland 等运行库；DEB/RPM 安装包会声明相应依赖，
适合通过系统包管理器安装。系统要求和完整用法见[阅读器说明](https://github.com/zc310/ofd/blob/main/cmd/ofd-viewer/README.md)。

正式阅读器使用 Gio，功能范围及各平台限制见[阅读器说明](https://github.com/zc310/ofd/blob/main/cmd/ofd-viewer/README.md)。

## 文件名里的系统和架构

普通 ZIP 包采用 `工具名-操作系统-架构.zip`，例如：

```text
ofd-converter-windows-amd64.zip
└─ 转换工具    └─ Windows └─ Intel/AMD 64 位
```

| 名称 | 含义 |
|---|---|
| `windows` | Windows 系统 |
| `darwin` | macOS 系统，这是 Go 使用的平台名称 |
| `linux` | Linux 系统 |
| `amd64`、`x86_64` | 同一种 64 位 x86 架构，Intel 和 AMD 的常见电脑均使用；`amd64` 也适用于 Intel 处理器 |
| `arm64`、`aarch64` | 同一种 64 位 ARM 架构，例如 Apple Silicon、Windows ARM 电脑和 ARM64 Linux 设备 |

选择时同时核对系统与架构：`darwin-arm64` 对应 Apple Silicon Mac，`windows-arm64` 对应 Windows ARM 电脑。
Windows 可在“设置 → 系统 → 关于 → 系统类型”查看；Mac 可在“关于本机”查看芯片或处理器；
Linux 可运行 `uname -m`，`x86_64` 选 `amd64`，`aarch64` 选 `arm64`。
当前自动发布的桌面包均为 64 位版本。

## 手工构建 macOS 测试包

在仓库 **Actions → macOS DMG Test Build → Run workflow** 中选择分支并手工运行。
该工作流仅支持手工触发，版本号读取所选分支的 Makefile，产物上传到本次运行的
**Artifacts**，保留 14 天，不创建 Release。

- `macos-dmg-arm64`：Apple Silicon Mac。
- `macos-dmg-amd64`：Intel Mac。

每个 Artifact 包含 OFD Viewer 和 PageDiff 的 DMG。下载并解压 Artifact 后，
打开对应 DMG，将应用拖到 Applications，再进行手工测试。

## 工具名前缀表示什么

下面的命令行工具使用相同的平台后缀。例如 Windows Intel/AMD 电脑使用
`ofd-converter-windows-amd64.zip`，Apple Silicon Mac 使用 `ofd-converter-darwin-arm64.zip`。
每个 ZIP 是一个独立工具包，解压后可查看其中的 `README.md`。

| 工具名前缀 | 用途 |
|---|---|
| `ofd-viewer` | 带图形界面的 OFD 阅读器 |
| `ofd-converter` | OFD/PDF/图片/Office 等格式转换 |
| `ofd-creator` | 从 JSON/YAML 清单创建 OFD，以及合并、拆分、编辑等操作 |
| `ofd-validator` | 校验 OFD 文档结构、引用和语义 |
| `ofd-analyzer` | 分析页面、资源、字体、签名等文档结构 |
| `ofd-compare` | 比较文档内容与页面画面，生成差异报告 |
| `pdf-compare` | PDF 审阅与自动回归比较，运行需要 Poppler |
| `pagediff` | 桌面的 OFD / PDF 文档对比工具，提供 Linux ZIP/DEB/RPM、Windows ZIP/安装器、macOS ZIP/DMG |
| `ofd-archive` | 档案预检、长期保存处理和固定性验证 |
| `ofd-invoice` | 发票信息提取与汇总 |
| `ofd-seal` | 电子印章工具 |
| `ofd-signer-demo` | 外部签署协议示例程序 |
| `ofd-crypt` | OFD 加密、解密和完整性检查 |
| `ofd-server` | HTTP 服务 |
| `ofd-thumbnailer` | Linux 文件管理器缩略图工具，仅提供 Linux 包 |

Office、HTML、OCR 等部分转换功能需要额外程序，见[运行依赖](https://github.com/zc310/ofd/blob/main/docs/BUILDING.md#运行依赖)。

PageDiff 的 Linux 通用免安装包为 `pagediff-linux-universal.zip`，解压后根据 `uname -m` 选择运行 `./PageDiff/pagediff-amd64`（`x86_64`）或 `./PageDiff/pagediff-arm64`（`aarch64`）；单架构包 `pagediff-linux-<架构>.zip` 解压后运行 `./PageDiff/pagediff`。Windows 可下载 `pagediff-windows-universal.zip`，解压后在 `PageDiff` 目录选择运行 `pagediff-amd64.exe`（Intel / AMD 电脑）或 `pagediff-arm64.exe`（Windows ARM64 电脑）。也可下载单架构免安装包 `pagediff-windows-<架构>.zip` 或安装器 `pagediff-windows-<架构>-setup.exe`。macOS 提供 `pagediff-darwin-<架构>.zip` 和 `pagediff-darwin-<架构>.dmg`，要求 macOS 13 或以上，应用采用 ad-hoc 签名，未进行 Developer ID 签名或 Apple 公证。窗口和报告使用 MyGo 原生绘制，不需要 WebView2 Runtime；PDF 对比可使用已安装的 Poppler 或内嵌 PDFium。详细安装说明见 [PageDiff 使用说明](../cmd/pagediff/README.md)。

## Rust/Python/Node.js/C 原生共享库

Rust `gofd`、`gofd-sys` 及自行部署 Python/Node.js 共享库时，
需下载与绑定包同版本、同系统及同架构的原生包。
这些包包含 `libofd` 共享库、稳定 C 头文件、许可证、独立使用说明和 `manifest.json`，
Windows 另附 `libofd.dll.a` 导入库；每个 ZIP 都有同名 `.zip.sha256` 校验文件。

| 下载文件 | 推荐 Rust 目标 |
|---|---|
| `gofd-native-linux-amd64.zip` | `x86_64-unknown-linux-gnu` |
| `gofd-native-linux-arm64.zip` | `aarch64-unknown-linux-gnu` |
| `gofd-native-darwin-amd64.zip` | `x86_64-apple-darwin` |
| `gofd-native-darwin-arm64.zip` | `aarch64-apple-darwin` |
| `gofd-native-windows-amd64.zip` | `x86_64-pc-windows-gnu` |
| `gofd-native-windows-arm64.zip` | `aarch64-pc-windows-gnullvm` |

解压后，`OFD_LIB_DIR` 指向共享库所在目录；运行时还需设置系统库加载路径
（Linux 的 `LD_LIBRARY_PATH`、macOS 的 `DYLD_LIBRARY_PATH` 或应用 rpath、
Windows 的 `PATH` 或程序所在目录）。无需安装 Go，Windows 当前不支持 MSVC。
官方 Linux 包基于 Ubuntu 24.04/glibc，不适用于 musl；macOS 包要求 macOS 13 或以上。
安装示例见 [Rust SDK 指南](https://github.com/zc310/ofd/blob/main/bindings/rust/README.md)
和 [Python SDK 指南](https://github.com/zc310/ofd/blob/main/bindings/python/README.md)。
Node.js 见 [Node.js SDK 指南](https://github.com/zc310/ofd/blob/main/bindings/nodejs/README.md)。

Release 流程先完成原生包上传，再发布 crates.io 包；如原生包构建失败，不会继续发布 Rust 包。
PyPI 的 `gofd` 与原生包同版本，`pip install gofd` 会自动取得 Linux/macOS 平台库；
Windows 暂从源码安装并设置 `OFD_LIB_DIR`。
npm 的 `gofd` 通过平台依赖自动取得 Linux/macOS 原生库，需 Node.js 22+；
Windows 与 musl 暂不提供 npm 平台包。npm 发布在原生包上传后进行，平台包先于主包发布。

## Linux 的 DEB 和 RPM 怎么选

DEB 适用于 Debian、Ubuntu 等使用 APT 的发行版；RPM 适用于 Fedora 等使用 RPM/DNF 的发行版。
阅读器安装包包含桌面入口、图标和 OFD 文件类型定义；缩略图安装包用于文件管理器的 OFD/ZIP/图片缩略图。
PageDiff 安装包包含中文菜单入口、窗口和任务栏图标，以及 GTK、OpenGL/EGL、Zenity、Poppler 等运行依赖声明，不依赖 WebKitGTK。

下表中的 `<版本>` 对应本次 Release 的版本号，去掉开头的 `v`；`-1` 是安装包的发行号。

| 文件名 | 系统与架构 |
|---|---|
| `zc310-ofd-viewer_<版本>-1_amd64.deb` | Debian/Ubuntu，Intel/AMD 64 位，阅读器 |
| `zc310-ofd-viewer_<版本>-1_arm64.deb` | Debian/Ubuntu，ARM64，阅读器 |
| `zc310-ofd-viewer-<版本>-1.x86_64.rpm` | RPM 发行版，Intel/AMD 64 位，阅读器 |
| `zc310-ofd-viewer-<版本>-1.aarch64.rpm` | RPM 发行版，ARM64，阅读器 |
| `zc310-ofd-thumbnailer_<版本>-1_amd64.deb` | Debian/Ubuntu，Intel/AMD 64 位，缩略图工具 |
| `zc310-ofd-thumbnailer_<版本>-1_arm64.deb` | Debian/Ubuntu，ARM64，缩略图工具 |
| `zc310-ofd-thumbnailer-<版本>-1.x86_64.rpm` | RPM 发行版，Intel/AMD 64 位，缩略图工具 |
| `zc310-ofd-thumbnailer-<版本>-1.aarch64.rpm` | RPM 发行版，ARM64，缩略图工具 |
| `pagediff_<版本>-1_amd64.deb` | Debian/Ubuntu，Intel/AMD 64 位，文档对比 |
| `pagediff_<版本>-1_arm64.deb` | Debian/Ubuntu，ARM64，文档对比 |
| `pagediff-<版本>-1.x86_64.rpm` | RPM 发行版，Intel/AMD 64 位，文档对比 |
| `pagediff-<版本>-1.aarch64.rpm` | RPM 发行版，ARM64，文档对比 |

在下载目录中安装，文件名替换为实际下载的名称：

```bash
sudo apt install ./zc310-ofd-viewer_版本-1_amd64.deb
# 或
sudo dnf install ./zc310-ofd-viewer-版本-1.x86_64.rpm
```

执行命令前替换 `<版本>`。系统包的依赖要求由包管理器检查；较旧的 Linux 发行版可参考
[构建指南](https://github.com/zc310/ofd/blob/main/docs/BUILDING.md)在本机编译。

## Android、Web 和源码附件

| 文件名或附件名称 | 内容与用途 |
|---|---|
| `ofd-viewer-android.apk` | 可直接安装的 Android 阅读器 |
| `ofd-viewer-android.zip` | 包含同一个 APK 和许可说明，解压后安装 APK |
| `ofd-wasm-web.zip` | 用于自行部署浏览器阅读器的网页、脚本和 WASM 资源；通过 HTTP 服务访问 |
| `Source code (zip)` / `Source code (tar.gz)` | GitHub 自动生成的源码归档，用于开发或自行编译 |

普通 ZIP 文件名不包含版本号，版本以所在 Release 的标签为准。以上名称对应当前自动发布流程，
较早版本的附件可能有所不同，以该版本 Assets 列表为准。
