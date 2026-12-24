# OFD Viewer

基于 Gio 的 OFD 阅读器，支持连续阅读、双页、缩略图、目录/书签、签章定位与印章预览、文档链接和桌面端导出。
支持 Windows、macOS、Linux，Android 和浏览器版的功能限制见下文。

## 快速开始

```sh
go run ./cmd/ofd-viewer
go run ./cmd/ofd-viewer /path/to/document.ofd
go run ./cmd/ofd-viewer --help
go run ./cmd/ofd-viewer --version
```

桌面运行需要图形环境和中文字体。从源码构建还需 Gio 的平台开发依赖；
Linux 包括 EGL/GLES、X11/Wayland、xkbcommon 等开发库，文件选择器使用 zenity 适配。

## 阅读与操作

首次启动默认适合宽度并开启连续阅读。右侧菜单可切换视图、纸张背景和底部页码栏，
也可导出文档、查看版本或退出。窄窗口的缩放控件收纳在菜单中。

### 翻页、缩放与触屏手势

| 操作 | 方法 |
|---|---|
| 打开文件 | 工具栏“打开”或 `O` |
| 翻页 | 上一页/下一页按钮、方向键、PageUp/PageDown 或 A/D |
| 首末页 | Home / End |
| 跳到指定页 | `G` 聚焦页码框，输入页码后按 Enter；输入时 Esc 取消编辑 |
| 查看签章 | 点击页面上的签章热区打开属性；工具栏“签章”侧栏可列出签名并定位 |
| 缩放 | Ctrl＋滚轮以鼠标为中心；`−` / `+` 按钮以阅读区中心缩放 |
| 快速放大 | 双击，在适合宽度与点击位置的两倍宽度之间切换 |
| 平移 | 鼠标左键拖动、普通滚轮；触屏单指拖动 |
| 触屏缩放 | 双指捏合，并随双指中心移动页面 |
| 退出 | `Q`；Esc 优先关闭弹层、侧栏或输入，无待关闭内容时退出 |

页码从 1 开始，多文档体统一编号。手动缩放范围为 10%–800%，100% 按 96 DPI
逻辑尺寸适配系统缩放。单页模式滚动到页边后可继续翻页；触屏左右滑动也可翻页，
放大时先拖到水平页边。

### 视图与导航

- **视图**：支持适合页面、适合宽度、单页、连续阅读和双页。双页按 `(1, 2)、(3, 4)…`
  并排；关闭双页保留连续阅读，关闭连续阅读返回单页。
- **缩略图与目录**：工具栏按钮切换缩略图或“目录 / 书签”侧栏，两者互斥。
  点击条目跳转，目录支持展开/折叠；窄窗口侧栏覆盖阅读区，选中目录项后自动收起。
  书签来自文档自身，暂不提供新增阅读标记。
- **签章**：页面上的签章按裁剪后的可见边界生成热区，点击打开签章属性，显示提供者、
  算法、时间、摘要/签名值/证书链检查结果和签章位置。工具栏“签章”侧栏列出文档签名，
  点击签章跳转到所在页并定位，带印章的签章可预览 PNG/JPEG 或 OFD 印章第一页。
  侧栏与页面热区都只展示解析时的检查快照，不代表界面重新验签或通过。
- **文档链接**：支持文档声明的 HTTP/HTTPS 网址和内部页码、目录、书签目标。
  外部网址用默认浏览器打开；内部目标按文档的位置与视图跳转，悬停可预览目标位置，
  触屏不显示悬停预览。不自动识别普通文字网址或执行其他外部协议。
- **导航历史**：桌面端用鼠标侧键后退/前进，恢复内部跳转前后的页面、缩放和阅读模式。
  历史仅在当前文档会话内有效；浏览器版不接管浏览器侧键。
- **纸张背景**：菜单提供预设色、透明色及自定义 RGBA/十六进制颜色。
  文档自带的不透明底色仍会覆盖所选纸张颜色。

## 设置与缓存

桌面端保存窗口尺寸和最大化状态，以及视图、缩略图/目录/签章侧栏、背景、浅色/深色主题和底部页码栏等偏好。
菜单“深色主题”只改变工具栏、侧栏、浮层等界面外壳，不改变 OFD 页面纸张和文档内容颜色。
普通窗口尺寸按逻辑像素保存，最大化、最小化或全屏不会覆盖它。
最近文件保留最多 8 条完整路径，可在界面清空，清空记录不删除文件。

配置位于系统用户配置目录的 `ofd-viewer-gio/settings.json`。
文件损坏或不可读时，本次运行不写入配置。

页面、缩略图和链接预览在后台按需加载并缓存。加载失败显示提示，可重新打开重试；
打开失败或取消操作时保留当前文档。缓存预算不包含全部字体、可见页面和 GPU 资源，
不等于进程内存上限。

## 导出

右侧菜单“导出”支持 PDF、TXT、JPG、PNG 和 SVG。PDF/TXT 为单文件；
图片单页输出文件，多页输出 ZIP。

- JPG/PNG 支持 1–1200 DPI，默认 150；PDF 和图片可选择透明或白底，JPEG 不支持透明。
  单页栅格预算为 128 MiB，超出时拒绝导出。
- 普通文档导出时重新读取磁盘上的源文件；加密文档使用已解锁视图。导出不能覆盖源文件。
- 转换在后台执行，结果或错误显示在状态栏，关闭窗口会请求取消。

## 加密文档

打开时可使用口令、口令文件或未加密的 SM2 PKCS#8 私钥（PEM/DER）解锁，并可指定接收者。
口令文件和私钥文件需输入完整路径；口令文件保留空格与换行。失败可重试或取消。

解锁后的阅读、缩略图和导出使用内存中的只读视图，不创建明文 OFD；
导出的 PDF、图片等为明文文件。凭据不保存到偏好，但不能保证临时内存副本彻底擦除。

## 平台说明

### Linux

右侧菜单可设置默认 OFD 阅读器（Flatpak 除外），通过用户 XDG 桌面条目和
`xdg-mime` / `gio` 更新文件关联；移动程序后需重新设置，启动时不自动提示。
Wayland 使用浅灰色的应用自绘标题栏，中文显示依赖系统字体；其他平台使用系统窗口装饰。
Windows 窗口标题栏和任务切换界面使用应用图标。

### macOS

发行包要求 macOS 13 或以上；M 系列芯片选择 `arm64`，Intel 选择 `amd64`。
打开 DMG 后将 OFD Viewer 拖到 Applications。应用采用 ad-hoc 签名，
尚未进行 Developer ID 签名或 Apple 公证；首次打开若被系统阻止，
可在“系统设置 → 隐私与安全性”中确认来源后选择“仍要打开”。

### 浏览器（WASM）

通过文件选择器读取本地 OFD，上限 128 MiB；刷新后需重新选择，不提供最近文件。
支持口令解锁，口令/私钥文件路径、导出和配置持久化尚未适配。
文件选择器受浏览器支持情况限制，取消选择在部分浏览器可能不会返回；
外部链接在新标签页打开，可能需要允许弹出窗口。

首次使用需联网下载 Noto Sans SC，成功后缓存到 IndexedDB，文档内嵌字体仍优先。
下载期间可选择文件，打开文档会等待字体就绪；失败后提示，刷新可重试。

### Android

使用系统文件选择器，文档读入内存，上限 128 MiB，不提供最近文件。
返回键依次关闭弹层、结束输入、关闭文档或退出；菜单“退出”关闭当前 Activity。
导出和外部链接尚未适配，其余功能仍需在设备上验证。

## 渲染范围与限制

正文、图形和 OFD 矢量印章按路径绘制，原图片保留原有分辨率。签章混合保留底下文字，
图片和 OFD 矢量印章均使用正片叠底，红章与黑字交叠处保持黑色；
图片显式声明厂商扩展 `BlendMode="Darken"` 时按变暗模式绘制。
页面缩放和重绘复用绘制记录，签章处理不生成整页合成位图。
签章热区使用 `StampAnnot.Boundary` 经 `Clip` 裁剪后的可见区域；骑缝章按每页可见条带分别命中。
印章预览只读取印章图像，OFD 印章渲染子文档第一页，长边最多 2048 像素，输入上限 8 MiB；
预览不代表验签通过。

常见线性渐变使用 GPU 矢量绘制；复杂渐变、径向渐变和图案可能局部栅格化，
默认 150 DPI、单个画笔上限 2048×2048 像素，放大后清晰度有限。
GPU 的渐变、透明合成与抗锯齿可能与 CPU/PDF 输出不同。
复杂页面首次显示可能短暂阻塞；含渐变页面在双指缩放期间可能暂有色差，松手后重绘。

显示结果需与原阅读器或 PNG/PDF 对照，不用于判断签名、印章或版式正确性。
实现细节见[渲染说明](../../internal/render/README.md)和 [GPU 差异说明](../../internal/render/backends/giogpu/README.md)。

## 退出码与诊断

`--help`/`-h`、`--version`/`-v` 输出到标准输出，无需图形环境；错误和诊断写标准错误。

| 退出码 | 含义 |
|---|---|
| 0 | 正常关闭，或帮助/版本输出完成 |
| 1 | 窗口事件循环失败 |
| 2 | 参数错误 |

打开或绘制失败在窗口中提示，程序保留运行以便重试。状态栏显示页码和具体错误；
捕获到异常时同时显示函数、源码行号，完整堆栈写入日志。Android 可用 `adb logcat`
收集包含“页面操作异常”的日志。

## 构建与打包

```sh
mkdir -p /tmp/ofd/viewer
go build -o /tmp/ofd/viewer/ofd-viewer ./cmd/ofd-viewer
```

发行版本来自根目录 Makefile，经 `internal/version.Version` 展示。
Linux/macOS 需要 CGO，Windows 可用 `CGO_ENABLED=0` 交叉编译。

| 命令 | 产物与依赖 |
|---|---|
| `make package-viewer` | `/tmp/ofd/dist/ofd-viewer-<系统>-<架构>.zip` |
| `make package-viewer-linux` | DEB 和 RPM；需要 nFPM、目标平台图形开发库，可分别用 `package-viewer-deb` / `package-viewer-rpm` |
| `make package-viewer-android` | APK；需要 gogio、Android SDK、NDK 和 JDK |

Android APK 仅包含 ARM64 / x86_64，不支持 32 位 Android 系统。
Android 显示名默认 `OFD Viewer`，可用
`make -B package-viewer-android ANDROID_VIEWER_NAME="OFD 阅读器"` 更改。
浏览器版用 `gogio -target js -o /tmp/ofd/viewer/web ./cmd/ofd-viewer` 打包，
通过 HTTP 服务访问生成目录，不直接打开 `index.html`。更多依赖见[构建指南](../../docs/BUILDING.md)。

macOS 发布及手工 DMG 工作流设置 `MACOSX_DEPLOYMENT_TARGET=13.0`，
在 `gogio` 构建后使用 `packaging/macos.py --app` 修正应用元数据并签名，
制作 DMG 后再用 `--dmg` 挂载校验签名、架构、版本、Mach-O 最低系统要求及 GUI 启动。
本地可用 `python3 -B cmd/ofd-viewer/packaging/macos_test.py` 检查打包脚本；
实际签名与启动检查需要 macOS。

## 验证

```sh
go test ./cmd/ofd-viewer -count=1
go test -race ./cmd/ofd-viewer -count=1
go vet ./cmd/ofd-viewer
```

签章模型、可见边界、页面热区和印章读取使用 `testdata/ofdrw/999.ofd` 等已跟踪样例；
样例缺失时对应测试跳过。

单元测试不创建原生窗口，编译仍需 Gio 开发依赖；实际显示需在桌面环境手工验证。
无头 GPU 测试缺少 EGL 时跳过，Linux Mesa 可尝试
`EGL_PLATFORM=surfaceless go test ./cmd/ofd-viewer -count=1`。

Linux 可指定 Chrome/Chromium 检查文档链接到 `xdg-open` 和浏览器的完整链路。
测试仅访问本地服务，使用临时配置，不更改默认浏览器；未设置环境变量时跳过：

```sh
OFD_VIEWER_TEST_BROWSER=/usr/bin/google-chrome go test ./cmd/ofd-viewer -run '^TestDesktopWebLinkRealBrowserIntegration$' -count=1
```

缩放基准为 `BenchmarkViewportCachedZoom` 和 `BenchmarkContinuousViewZoom`，
用 `go test ./cmd/ofd-viewer -run '^$' -bench 'Benchmark(ViewportCachedZoom|ContinuousViewZoom)' -benchmem`
运行；结果不包含 GPU 帧执行和显示延迟。
