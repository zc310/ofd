# PageDiff

Linux 的窗口、任务栏和“关于”使用同一份 [SVG 图标](share/io.github.zc310.pagediff.svg)，窗口管理器使用启动时生成的 PNG。安装包将 SVG 放到 `/usr/share/icons/hicolor/scalable/apps/io.github.zc310.pagediff.svg`，菜单入口为 `/usr/share/applications/io.github.zc310.pagediff.desktop`，中文名称为「OFD / PDF 文档对比」。应用 ID 和窗口类别统一使用 `io.github.zc310.pagediff`，用于桌面关联启动菜单和任务栏。

在 Linux、Windows 和 macOS 桌面比较 OFD 和 PDF。两侧可任意组合，按页序配对，在 144 DPI 下比较画面。MyGo 窗口使用系统 WebView 显示与导出文件相同的 HTML。

- OFD 对 OFD 同时比较文字、页面内容、包内文件、资源与 XML 结构。
- PDF 对 PDF 同时比较文字、尺寸、旋转、绘图指令和引用资源。
- OFD 与 PDF 使用各自的引擎提取文字并渲染原件，比较可见尺寸、文字与像素。尺寸容差为 0.001 毫米。换行、字体替换和抗锯齿差异都可能出现在报告中。

```sh
# 在有图形会话的 Linux 桌面，从仓库根目录启动
go run ./cmd/pagediff
go run ./cmd/pagediff -- before.pdf after.pdf
go run ./cmd/pagediff -- before.ofd after.ofd
go run ./cmd/pagediff -- before.ofd after.pdf
```

使用 `make build-pagediff` 构建带版本号的程序。默认输出到 `/tmp/ofd/.build/bin/linux-<架构>/pagediff`。运行时需要 GTK 3、OpenGL、WebKitGTK 4.1 和中文字体。点击按钮选择输入文件需要系统安装 `zenity`。比较 PDF 还需要 `poppler-utils` 提供的 `pdfinfo`、`pdftotext` 和 `pdftoppm`。可通过 `make build-pagediff CGO_ENABLED=0` 构建。

## Windows 和 macOS

Windows 下载 `pagediff-windows-amd64.zip` 或 `pagediff-windows-arm64.zip`，解压后运行 `PageDiff/pagediff.exe`；也可使用对应的 `-setup.exe` 安装到当前用户目录并添加开始菜单快捷方式。需要 Microsoft Edge WebView2 Runtime。比较 PDF 时还需安装 Poppler，将包含 `pdfinfo.exe`、`pdftotext.exe` 和 `pdftoppm.exe` 的目录加入 PATH。

macOS 下载对应架构的 `pagediff-darwin-amd64.dmg` 或 `pagediff-darwin-arm64.dmg`，打开后将 PageDiff 拖入 Applications；ZIP 也包含同一应用。比较 PDF 时可运行 `brew install poppler`，或将 Poppler 加入启动应用的 PATH。Finder 启动时也会查找 `/opt/homebrew/bin` 和 `/usr/local/bin`。应用包未进行 Apple 签名或公证，系统可能阻止直接打开。

构建 ZIP 和 Windows 安装器需要 Go、Python 3；安装器还需要 NSIS。macOS 的 ZIP 和 DMG 需要在 macOS 上制作，并使用系统 `sips`、`iconutil` 和 `hdiutil`：

```sh
make GOOS=windows GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
make GOOS=windows GOARCH=arm64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
make GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 package-pagediff-dmg
make GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 package-pagediff-dmg
```

Windows 安装器和 macOS 应用未签名。文件选择使用系统对话框；Linux 以外的平台不需要安装 Zenity 程序。

## 制作和安装 DEB / RPM

先运行 `make install-nfpm` 并将 `$(go env GOPATH)/bin` 加入 PATH，或设置 `NFPM=/path/to/nfpm`。

```sh
# 同时生成 DEB 和 RPM，也可单独使用 package-pagediff-deb / package-pagediff-rpm
make package-pagediff-linux GOOS=linux GOARCH=amd64
make package-pagediff-linux GOOS=linux GOARCH=arm64
```

版本统一读取 Makefile 的 `VERSION`。包默认输出到 `/tmp/ofd/dist`，可以用 `BUILD_DIR`、`DIST_DIR` 覆盖；两种架构均单独以 `CGO_ENABLED=0` 构建，仍需系统提供图形运行库。

| 架构 | DEB | RPM |
|---|---|---|
| Intel / AMD 64 位 | `pagediff_<版本>-1_amd64.deb` | `pagediff-<版本>-1.x86_64.rpm` |
| ARM64 | `pagediff_<版本>-1_arm64.deb` | `pagediff-<版本>-1.aarch64.rpm` |

将文件名中的 `版本` 替换为实际版本，在下载目录中执行：

```sh
sudo apt install ./pagediff_版本-1_amd64.deb
# RPM 发行版使用
sudo dnf install ./pagediff-版本-1.x86_64.rpm
```

安装包声明 GTK 3、WebKitGTK 4.1、OpenGL/EGL、Zenity、Poppler、Fontconfig 和桌面工具依赖，并推荐中文字体。安装后可从应用菜单启动，或运行 `pagediff`；菜单入口不注册单文件关联。安装、升级和卸载会刷新菜单及图标缓存。卸载使用 `sudo apt remove pagediff` 或 `sudo dnf remove pagediff`。

打包测试运行 `go test ./cmd/pagediff -run '^TestPageDiff' -count=1`。需要 nFPM，内容检查另需 `dpkg-deb`、`rpm`／`rpmkeys`；可选 `desktop-file-validate` 校验菜单入口。测试使用临时目录，不安装系统包。

## 使用

1. 同时拖入两份 OFD 或 PDF，或点击「基准版」「对比版」分别选择文件。选齐后自动比较。可交换两侧，或在生成器更新文件后点「重新比较」。只有涉及 PDF 的比较需要 Poppler。
2. 先看首页结论。点「下一处差异」或在「跳到页」选一对页面。在同一页点「画面」「文字」「结构」切换。画面有变化时可查看叠加及同步局部放大。画面一致时显示一张基准缩略图。
3. 点「导出 HTML 报告」，发送保存的 `.html` 文件。收件人用浏览器离线打开即可复核。报告包含双方文件名、比较条件、文字和预览图。

成功比较后，「历史记录」在主窗口显示两份文件的绝对路径和最近比较时间，可点「返回对比」或按 Esc 返回报告。点击记录会重新读取当前文件并比较；文件不存在时需重新选择。相同顺序的文件对只保留最近一次记录，可在列表中删除。历史不保存报告，需要留存当时结果时请导出 HTML。Linux 记录保存在 `$XDG_DATA_HOME/pagediff/history.json`，未设置绝对路径时使用 `~/.local/share/pagediff/history.json`；macOS 使用 `~/Library/Application Support/PageDiff/history.json`，Windows 使用 `%AppData%\PageDiff\history.json`。

报告的“渲染环境”显示平台、Go 版本、实际渲染器版本和可用的构建提交信息。涉及 PDF 时记录 Poppler 工具版本；系统安装 `fc-list` 时，还包含 Fontconfig 版本、可展开的字体家族／样式清单及 SHA-256。系统字体信息不可用时会注明原因。字体清单不等于页面实际使用记录，摘要不覆盖字体文件字节或匹配配置；复现时还应固定原始输入、字体文件和比较条件。

重比同一组文件会恢复正在查看的页对和视图。若该页的差异已修复，窗口会显示相同页，方便核对；若页对已不存在，则从报告首页开始。重比失败或取消时仍可查看和导出上次成功的报告。更换文件或交换基准版后从新报告首页开始。

OFD 和 PDF 都先复制为独立临时快照，解析和渲染共用该副本。复制完成后，即使生成器覆盖或替换源文件，本次比较仍读取已复制的内容；再次点击「重新比较」会读取最新文件。成功、失败或取消后均清理快照。

引擎能定位活动 Info 字典首字段中常见的直接 `/CreationDate` 日期串。只有核对两份文件其余字节完全相同时，才显示「仅创建时间变化」。其他布局或额外字节变化会保留「文件字节不同」的结果。扫描页按画面比较，无 OCR。比较范围、预算及结构规范化规则见 [pdf-compare](../pdf-compare/README.md)。

Linux 和 macOS 可在终端运行 `pagediff --help`、`pagediff --version` 和 `pagediff -v`，无需打开窗口。正常关闭或查看帮助、版本返回 0，输入文件或启动失败返回 1，参数用法错误返回 2。Windows 包使用图形程序子系统，版本可在「关于」中查看。发现差异后可继续在窗口中审阅。
