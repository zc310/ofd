# PageDiff

Linux 的窗口、任务栏和“关于”使用同一份 [SVG 图标](share/io.github.zc310.pagediff.svg)，窗口管理器使用启动时生成的 PNG。安装包将 SVG 放到 `/usr/share/icons/hicolor/scalable/apps/io.github.zc310.pagediff.svg`，菜单入口为 `/usr/share/applications/io.github.zc310.pagediff.desktop`，中文名称为「文档与图片对比」。应用 ID 和窗口类别统一使用 `io.github.zc310.pagediff`，用于桌面关联启动菜单和任务栏。

在 Linux、Windows 和 macOS 桌面比较 TXT 文本、OFD/PDF 文档或 PNG/JPEG/WebP 图片，支持文本之间、文本与文档、文档之间、图片之间，以及图片与文档指定页之间的双向比较。文档之间默认整篇按页序配对，在 144 DPI 下比较画面，也可选择两侧页范围或指定页对；图片保持原始像素。窗口与报告全部使用 MyGo 原生界面，不加载系统 WebView。窗口直接读取比较结果，点击导出时才从同一份结果生成离线 HTML。

两份输入都是 PDF/OFD 时，左右文件之间的交换图标下方提供「比较设置」图标，悬停可查看名称和当前条件：

- 「整份文档」保留原有检查：OFD 包内文件/XML、PDF 内部结构，以及页面文字和画面；跨格式仍只比较页面。
- 「页范围」分别填写「基准页范围」「对比页范围」，支持 `1-10,15,20-25`，留空表示该侧全部页面。范围按原始页码排序、去重后依次配对，例如 `10-20` 对 `12-22` 为 `10↔12、11↔13……`。数量不同时，多出的选中页列为新增或删除，未选页不参与。
- 「指定页对」逐行填写两侧原始页码，可添加、删除；只比较列出的页对，不自动补配其他页面。两侧各自的页码不能重复。交换文件时同时交换范围和页对方向。
- 文档渲染 DPI 可设为 10–300，默认 144。设置弹层在后台读取两侧总页数，显示实际比较数量和前 8 组对应关系；越界、重复、无效范围或未填完的页对会报错。开始时按本次独立快照重新校验。

页范围和指定页对只提取、渲染选中页面，并比较文字、可见尺寸和画面，跳过整包文件、XML 和 PDF 内部结构；报告明确记录这项范围。主动指定的对应关系不因两侧原始页码不同而标为移动。修改设置只更新待比较条件，旧报告继续显示和导出；失败或取消保留旧结果。「新一组」恢复整篇、144 DPI。

选页可减少累计渲染像素、预览和报告体积，但原文件仍受单份 512 MiB、10000 页以及解析器资源限制。单页像素超限时降低 DPI；累计像素或预览超限时缩小页范围。选页不能绕过文件加载限制，程序不会自动降低 DPI 或跳过页面。

TXT 全文比较支持 `.txt`（扩展名不区分大小写），默认使用「严格」规则：按行对齐、显示双方原始行号，并在修改行内按 Unicode 字符标出增删内容。连续相同行超过 8 行时默认保留首尾各 3 行上下文，中间可以展开；支持上一处／下一处连续差异导航、选择复制、复制任一侧全文和离线 HTML。`↵` 表示换行，复制全文不包含行号或标记。严格规则只去掉文件开头的编码 BOM，并将 CRLF、CR、LF 统一为 LF；空格、大小写、标点、空行和末尾换行均参与比较。

TXT 编码默认 `auto`：识别 UTF-8（可带 BOM）及带 BOM 的 UTF-16LE/BE；不猜测其他编码。可在页头「基准编码」「对比编码」分别选择 `utf-8`、`utf-16le`、`utf-16be` 或 `gb18030`，其中 GB18030 兼容常见 GBK 文本。编码控件只显示在 TXT 一侧，解码错误、编码与 BOM 冲突或含 NUL 字符时明确报错，不用乱码生成报告。编码选择只更新待比较条件，点击开始才运行，失败或取消保留旧报告；交换两侧同时交换编码，「新一组」恢复 `auto`。TXT 对 TXT 或 OFD 不使用 PDF 后端；涉及 PDF 时才显示后端控件。文本比较始终隐藏渲染 DPI，不支持文本与图片比较、粘贴输入或忽略大小写。

TXT 与 PDF/OFD 可双向比较，默认文档全文，也可在「文档页范围」输入 `1-3,5` 或使用 `--text-pages`。页码是原始全局页码，仅应用于文档；TXT 始终使用全文。默认使用「内容」规则：统一连续空白并去掉首尾空白；中日韩字符或中文标点旁的换行、分页直接连接，其他换行连接为一个空格，空行不作为段落差异。词间空格、数字、标点、大小写和连字符仍参与比较，不推断断词或自动去连字符。两份 TXT 也可手动选择内容规则。内容规则按句界组织对照，显示来源 TXT 行号范围或文档原始页码；计数单位是整理后的文本段，不是源文件物理行。「查看原始文字」可切回未整理的原文，复制全文始终保留原始文字及提取折行。

原始文字双栏随窗口可用高度调整，各自独立滚动；内容超出时保持滚动条可见，可拖动到全文末尾。长行随栏宽自动换行，缩小窗口后仍可完整查看。

选择「严格」或 `--text-mode strict` 可检查实际提取行边界和页间 LF，末尾换行也参与比较。内容比较可用 `--text-mode content` 显式指定；混合比较的严格规则不代表编辑源稿格式。PDF/OFD 使用已有坐标聚行提取正文与模板，保留页眉页脚；复杂分栏、表格或混排的阅读顺序需结合原件复核。报告结论只覆盖所选文字，不检查画面、版式或结构，也不执行 OCR。所选文档页均无可提取文字时返回错误；部分页面无文字时在报告中列出原始页码，文字相同不能说明这些页面相同。

文本与 PDF 使用固定的 Poppler 或 PDFium 后端；Poppler 只发现并调用 `pdftotext`，不要求 `pdftoppm`。启动时的自动后端检测仍检查两项工具。PDFium 可在没有外部 PDF 工具时工作，不自动切换失败后端。文本与 OFD 无需 PDF 工具。修改文本规则或页范围只改变待比较条件；未完成的无效页范围不会静默使用旧值，开始比较时明确报错并保留旧报告。交换两侧保留文档页范围，「新一组」清空范围并恢复按输入组合决定的默认规则。

每份 TXT 先读取独立快照，原始输入与解码后的 UTF-8 文字分别最多 8 MiB，每侧最多 100000 行；文档原始输入沿用 512 MiB／10000 页限制，选定页提取全文同样最多 8 MiB／100000 行。内容模式每侧最多 100000 个比较单元及 200000 段来源映射。行对齐与行内字符搜索共用 400 万工作量预算，单次搜索最多 512 步编辑距离；达到上限时显示粗粒度替换提示并保留双方完整原文，不截断结论。HTML 与原生窗口共用结果、实际规则、选页范围和来源位置；离线浏览器禁止剪贴板写入时提供完整文字供手动复制。

WebP 支持有损、无损和透明静态图片，扩展名 `.webp` 不区分大小写；可与 PNG/JPEG/WebP 图片或 PDF/OFD 指定页比较。无需安装额外图片工具或原生库。动画 WebP 暂不支持，不能解码时返回错误并保留上次报告。预览和 HTML 中的图片仍统一为 PNG，浏览器离线审阅无需 WebP 解码支持。有损压缩可能引入像素差异。

图片按左上角对齐，透明像素合成到白底后比较 RGB，尺寸变化和多出的像素范围也计入差异；不自动缩放或旋转，不使用图片文件 DPI。JPEG 按存储像素方向解码，不应用 EXIF 方向。文件编码、压缩方式、元数据和原始文件摘要不同，不会单独判定画面不同。含图片的比较没有文字提取、OCR 或结构比较，报告只显示实际像素尺寸和画面差异；支持并排、叠加（可调对比版不透明度）、差异图、缩放、区域导航及 HTML 导出。两张原始图片之间的比较无需 Poppler、PDFium 或系统字体，选齐后隐藏 PDF 后端选择和自动选择提示。

图片与文档比较时，页头显示「文档页码」和「文档渲染 DPI」，默认第 1 页、144 DPI。页码为从 1 开始的原始全局页码，范围 1–10000，且须存在于文档中；DPI 范围 10–300。文档只渲染所选页，图片不缩放、不根据尺寸猜测 DPI；输出像素尺寸不同也算差异。修改页码或 DPI 只更新待比较条件，点击「开始比较」才运行；旧报告继续显示和导出，并标为上次结果，失败或取消保留旧报告。「新一组」恢复默认页码和 DPI；交换两侧后，页码仍应用到文档一侧。HTML 保存本次实际页码、DPI、渲染器与像素尺寸，画面一致只表示图片与所选页一致，不代表整份文档相同。

涉及 OFD 时使用内置渲染器，涉及 PDF 时固定使用所选后端，不自动切换。图片与文档混合比较跳过文字提取，手动选择 Poppler 时只需 `pdftoppm`，无需 `pdftotext`；启动时的自动后端检测仍按两项 Poppler 工具是否齐全选择。PDFium 无需外部 PDF 工具。字体替换和抗锯齿差异可能影响文档的渲染像素。

每张图片先复制为独立快照，再检查编码和像素尺寸后解码。单份输入最多 512 MiB，单张及两侧共同覆盖范围最多 1000 万像素，并受累计像素、预览及报告预算约束。差异区域按单像素八邻域聚合，最多展示 200 处，其他变化仍计入统计。原始图片的毫米尺寸不适用，不从图片 DPI 推断文档物理尺寸。

页头的「PDF 后端」可选择 Poppler 或 PDFium。启动时优先选择 Poppler；若 PATH 中缺少 `pdftotext` 或 `pdftoppm`，自动选择内嵌 PDFium，并在状态栏提示缺少的工具。检测只检查工具路径，不执行工具。PDFium 随程序内嵌，无需安装外部 PDF 工具；选择后同时用于 PDF 文字提取与渲染，一次比较固定后端，失败不会自动切换。比较期间不能修改选择。手动选择后端后清除自动选择提示；切换后端会将当前报告标为上次结果，点击「开始比较」才使用新后端重新计算，导出仍使用显示中的报告。

主窗口会记住上次关闭时的尺寸、位置及最大化或全屏状态，下次启动时恢复；如果保存的位置不在当前连接的显示器上，则使用默认窗口设置。

页头左上角显示应用图标，主界面和历史页均保留。Windows 单击图标打开系统窗口菜单，菜单语言跟随系统；Linux 优先打开桌面环境的窗口菜单，不支持时显示提供最小化、最大化／还原和关闭的原生菜单。图标支持键盘聚焦后按 Enter 或空格打开菜单，比较期间也可使用。macOS 图标仅用于展示，窗口操作使用原生红黄绿按钮。

「关于」直接在主窗口内显示弹层，可点击「关闭」、按 Esc 或点击遮罩关闭，不创建额外系统窗口。

- OFD 对 OFD 同时比较文字、页面内容、包内文件、资源与 XML 结构。
- PDF 对 PDF 同时比较文字、尺寸、旋转、绘图指令、引用资源和字体。字体覆盖页面 `/Resources/Font`（含未被操作符引用）、批注外观 `/AP`（含 `/N`、`/D`、`/R` 状态子字典）、以及这些作用域内 Form XObject 和平铺图案的资源字体；按规范化名称和内嵌程序摘要配对，检查名称、子集前缀、是否内嵌、内嵌文件类型、解码字节数和 SHA-256。六位大写字母子集前缀单独记录，仅前缀变化也算修改。未引用、批注或图案字体的变化同样计入结构不同；忽略区域只隐藏明细，不改变字体结论。Type3 字形过程和 AcroForm 默认资源不在字体清单范围内。
- OFD 与 PDF 使用各自的引擎提取文字并渲染原件，比较可见尺寸、文字与像素。尺寸容差为 0.001 毫米。文字使用共同的坐标聚行规则，按从上到下、同行从左到右排列并合并同行片段，去掉行首尾的排版填充空白，保留片段内部空白。复杂分栏或混排的阅读顺序仍需结合画面复核；实际换行、字体替换和抗锯齿差异都可能出现在报告中。

```sh
# 在有图形会话的 Linux 桌面，从仓库根目录启动
go run ./cmd/pagediff
go run ./cmd/pagediff -- before.pdf after.pdf
go run ./cmd/pagediff -- before.ofd after.ofd
go run ./cmd/pagediff -- before.ofd after.pdf
# 两侧独立选页，按选中页顺序配对；只比较这些页的文字和画面
go run ./cmd/pagediff --pages-before 10-20 --pages-after 12-22 --dpi 96 -- before.pdf after.ofd
# 严格只比较指定的两对原始页面
go run ./cmd/pagediff --page-pairs 2:5,3:6 --dpi 72 -- before.ofd after.pdf
go run ./cmd/pagediff -- before.png after.jpg
go run ./cmd/pagediff -- before.webp after.png
go run ./cmd/pagediff -- before.txt after.txt
go run ./cmd/pagediff --encoding-before gb18030 --encoding-after utf-8 -- before.txt after.txt
go run ./cmd/pagediff -- manuscript.txt published.pdf
go run ./cmd/pagediff --text-pages 2-3 --text-mode content -- published.ofd manuscript.txt
go run ./cmd/pagediff --text-mode strict --encoding-before gb18030 -- manuscript.txt published.pdf
# --page 仅用于图片与文档混合比较，选项放在文件名前
go run ./cmd/pagediff --page 2 --dpi 144 -- reference.png actual.pdf
go run ./cmd/pagediff --page 3 --dpi 96 -- reference.ofd actual.jpg
go run ./cmd/pagediff --page 2 --dpi 144 -- reference.webp actual.pdf
```

使用 `make build-pagediff` 构建带版本号的程序。默认输出到 `/tmp/ofd/.build/bin/linux-<架构>/pagediff`。在 Linux 或 macOS 上运行 `make pagediff` 可一次生成 Linux 和 Windows 的 amd64、arm64 ZIP，以及 Linux、Windows、macOS 通用架构 ZIP，默认写入 `/tmp/ofd/dist`；Linux 上构建的 macOS 应用需在 macOS 上签名。需要 Go、Python 3，首次运行可能下载 MyGo CLI 和 Windows 资源工具。Linux 运行时需要 GTK 4、图形运行库和中文字体，不需要 WebKitGTK。MyGo 优先使用 GPU，也可通过 `MYGO_GPU=0` 使用软件绘制。点击按钮选择输入文件需要系统安装 `zenity`。默认 Poppler 后端比较 PDF 需要 `poppler-utils` 提供的 `pdftotext` 和 `pdftoppm`；PDFium 后端无需此依赖。可通过 `make build-pagediff CGO_ENABLED=0` 构建。

Linux 免安装 ZIP 使用以下命令制作，需要 Go 和 Python 3：

```sh
make linux-universal
make GOOS=linux GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip
make GOOS=linux GOARCH=arm64 CGO_ENABLED=0 package-pagediff-zip
```

`make linux-universal` 同时生成 `/tmp/ofd/dist/pagediff-linux-universal.zip` 和两个单架构 ZIP。通用包解压后根据 `uname -m` 输出选择运行：

- `x86_64`：`./PageDiff/pagediff-amd64`。
- `aarch64`：`./PageDiff/pagediff-arm64`。

单架构包为 `/tmp/ofd/dist/pagediff-linux-<架构>.zip`，解压后运行 `./PageDiff/pagediff`。两种包均包含 README 和许可文件，仍需准备上述运行依赖；ZIP 不安装系统菜单入口。ZIP 打包回归测试运行 `python3 -B cmd/pagediff/packaging/package_test.py`。

## Windows 和 macOS

Windows 可下载 `pagediff-windows-universal.zip`，解压后按系统架构选择运行：

- Intel / AMD 64 位电脑：`PageDiff/pagediff-amd64.exe`。
- Windows ARM64 电脑：`PageDiff/pagediff-arm64.exe`。

可在“设置 → 系统 → 关于 → 系统类型”查看系统架构。通用包由用户选择程序，不自动判断；也可下载对应的 `pagediff-windows-amd64.zip` 或 `pagediff-windows-arm64.zip`，解压后运行 `PageDiff/pagediff.exe`。对应的 `-setup.exe` 可安装到当前用户目录并添加开始菜单快捷方式。不需要 Microsoft Edge WebView2 Runtime。未安装 Poppler 时启动后自动选择内嵌 PDFium；如需使用 Poppler，将包含 `pdftotext.exe` 和 `pdftoppm.exe` 的目录加入 PATH。

运行 `make windows-universal` 会同时生成 Windows 两个单架构 ZIP 和通用 ZIP，默认写入 `/tmp/ofd/dist`。

macOS 下载对应架构的 `pagediff-darwin-amd64.dmg` 或 `pagediff-darwin-arm64.dmg`，打开后将 PageDiff 拖入 Applications；ZIP 也包含同一应用。当前 Go 1.27 构建要求 macOS 13 或以上。界面使用 MyGo 原生绘制，不创建 WKWebView。默认后端比较 PDF 时可运行 `brew install poppler`，或将 Poppler 加入启动应用的 PATH；也可选择内嵌 PDFium。Finder 启动时也会查找 `/opt/homebrew/bin` 和 `/usr/local/bin`。应用包采用本地 ad-hoc 签名，未进行 Developer ID 签名或 Apple 公证，下载后的首次启动仍可能受到 Gatekeeper 限制。

在 Linux 或 macOS 上运行 `make macos-universal` 可生成 `/tmp/ofd/dist/pagediff-darwin-universal.zip`，其中的应用同时支持 Intel 和 Apple Silicon。打包会校验两个架构；macOS 上还会对完整应用进行 ad-hoc 签名并校验。Linux 交叉构建的应用没有完整 bundle 签名，需在 macOS 上签名后使用；可在 macOS 用 `verify_macos.py --arch universal` 检查解压后的包。

Windows ZIP 和安装器可直接在 Linux 上交叉编译和打包，需要 Go、Python 3；安装器还需要 NSIS。`make package-tools` 统一包含 PageDiff ZIP，`package-desktop`、`package-arm64` 和两个 `package-windows-*` 入口复用它；从 Linux 交叉打包 macOS 命令行工具时自动跳过 PageDiff 应用包。Windows 整体入口仍需 MinGW；PageDiff 在整体打包时单独以 `CGO_ENABLED=0` 构建，无需 MinGW。macOS 单架构 ZIP 和 DMG 需要在 macOS 上制作，Makefile 通过 `go run github.com/egoist/mygo/cmd/mygo@<版本> build` 构建、签名和制作 DMG，CLI 版本自动读取 `go.mod` 的 MyGo 依赖，无需另行安装。macOS 校验和 ZIP 归档使用系统 `codesign`、`plutil`、`lipo`、`hdiutil` 和 `ditto`：

```sh
make windows-universal
make GOOS=windows GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
make GOOS=windows GOARCH=arm64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
make GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 package-pagediff-dmg
make GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 package-pagediff-dmg
```

macOS 打包将临时 MyGo 配置和 workspace 写入输出目录下的临时目录，版本由 Makefile 的 `VERSION` 注入程序，同时写入应用元数据。MyGo 负责图标、完整应用签名和带 Applications 拖拽入口的 DMG；README 和许可文件位于 `PageDiff.app/Contents/Resources/Documentation`，随应用一起安装。ZIP 用 `ditto` 归档同一个已签名应用，保留权限及资源信息；应用包内的程序入口由 MyGo 命名为 `Contents/MacOS/PageDiff`。打包后校验 plist、Mach-O 架构和完整 bundle 签名；DMG 还会校验镜像、只读挂载并再次验证应用签名及 Applications 入口。打包回归测试在 Release 和手工 DMG 工作流中执行，本地也可运行 `python3 -B cmd/pagediff/packaging/package_test.py`。本地可在 macOS 检查解压 ZIP 的签名、版本及 GUI 启动，`RELEASE_TAG` 使用该包对应的发布标签：

```sh
python3 cmd/pagediff/packaging/verify_macos.py \
  --zip /tmp/ofd/dist/pagediff-darwin-arm64.zip \
  --arch arm64 --version "${RELEASE_TAG#v}"
```

Windows 安装器未签名。文件选择使用系统对话框；Linux 以外的平台不需要安装 Zenity 程序。

Windows 的 `build-pagediff`、ZIP 和安装器均将 [`app.manifest`](packaging/app.manifest) 嵌入 EXE，声明 Windows 7/8/8.1/10（含 Windows 11）、普通用户权限、Common Controls v6，以及 `true/pm` 和 `PerMonitorV2,PerMonitor` 两代 DPI 设置。资源处理沿用项目已有的 `go-winres` 工具，固定为 v0.3.3，首次构建需要下载；可通过 `PAGEDIFF_WINRES` 指定本机工具。生成资源直接写入构建目录中的 EXE，不在源码目录生成 `.syso`。

旧版 Windows 还需要兼容 Go 工具链；manifest 不会降低官方 Go 运行时的最低系统要求。Windows 7/8/8.1 的 amd64 包可使用满足 `go.mod` 版本要求的 [go-legacy-win7](https://github.com/thongtech/go-legacy-win7) 构建，并固定工具链：

```sh
GOTOOLCHAIN=local make GO=/path/to/go-legacy-win7/bin/go GOOS=windows GOARCH=amd64 CGO_ENABLED=0 package-pagediff-zip package-pagediff-installer
```

完整界面、图形驱动和 Poppler 仍需在目标系统验证；Windows ARM64 包面向 Windows on ARM，不表示支持 Windows 7。manifest 嵌入回归测试运行 `python3 cmd/pagediff/packaging/windows_test.py`，会实际交叉编译 amd64 和 arm64 程序。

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

安装包声明 GTK 4、OpenGL/EGL、Zenity、Poppler、Fontconfig 和桌面工具依赖，并推荐中文字体，不依赖 WebKitGTK。安装后可从应用菜单启动，或运行 `pagediff`；菜单入口不注册单文件关联。安装、升级和卸载会刷新菜单及图标缓存。卸载使用 `sudo apt remove pagediff` 或 `sudo dnf remove pagediff`。

打包测试运行 `go test ./cmd/pagediff -run '^TestPageDiff' -count=1`。需要 nFPM，内容检查另需 `dpkg-deb`、`rpm`／`rpmkeys`；可选 `desktop-file-validate` 校验菜单入口。测试使用临时目录，不安装系统包。

## 使用

再次选择文件时，文件选择框默认打开当前侧已选文件所在的目录；当前侧还没有文件时，使用另一侧文件的目录。两侧都没有文件时使用系统默认位置。

页头的交换、比较设置、重新比较任务列表和关于按钮仅显示图标，悬停时显示文字提示。较矮窗口的新一组和导出也收为图标，保留主比较按钮的文字，给审阅画面留出空间；当前选页及 DPI 显示在状态行。

界面及离线 HTML 报告支持简体中文、繁体中文和英文，默认自动跟随系统首选语言；台湾、香港、澳门的中文语言设置自动匹配繁体中文，没有匹配语言时回退到简体中文。首页中间的欢迎区提供居中的「跟随系统 / 简体中文 / 繁體中文 / English」选项，页头和历史页不显示语言列表。手动选择立即生效，由 MyGo 保存并在下次启动时恢复；选择「跟随系统」清除手动选择。完成比较后可点「新一组」回到首页。导出使用点击导出时的界面语言，包括报告内离线交互提示；文档原文和文件名保持原样。

原生界面与 HTML 导出共用 MyGo i18n 消息目录。导出使用点击导出时的界面语言，无需重新比较；HTML 正文、按钮及离线交互提示均使用该语言，之后切换界面语言不改变已有导出文件。文档原文、文件名、XML、字体名称及底层工具原始诊断保留原样。

可通过 MyGo 的 `MYGO_LOCALE` 为本次运行指定语言，不覆盖已保存的选择，例如：

```sh
MYGO_LOCALE=en go run ./cmd/pagediff
MYGO_LOCALE=zh-Hans go run ./cmd/pagediff
```

翻译资源统一位于 [`internal/localization/compare/locales`](../../internal/localization/compare/locales)，采用 ICU MessageFormat。桌面与报告直接复用 MyGo `i18n.Catalog`；新增或修改消息时同步维护两个 JSON 的键和占位参数。运行 `go test ./internal/localization/compare ./cmd/pagediff ./pkg/compare` 检查消息完整性、语言切换、导出与离线交互。

1. 同时拖入两份 TXT/OFD/PDF/PNG/JPEG/WebP 文件，或点击「基准版」「对比版」分别选择文件。文档和图片可以混合选择；TXT 可以与 TXT 或 PDF/OFD 比较。选齐后点击「开始比较」；选择、替换或交换文件不会立即运行比较。比较另一组文件时，可直接依次替换两侧，或点「新一组」清空文件和报告后重新选择。文件更换后仍显示并可导出上次成功的报告，页头会注明「当前显示上次比较结果」；完成新比较后才替换报告。同一组文件更新内容后点击「重新比较」。涉及 PDF 时按页头所选后端处理，启动时优先 Poppler，缺少工具则自动选择 PDFium，也可手动选择。命令行启动时传入两份文件会直接开始比较。
2. 先看「概况」的结论，再点「下一处差异」、从概况中的「页面清单」打开页对，或通过顶部页选择框跳转。「只看变化页面」可筛选页面；同一页通过「画面」「文字」「结构」切换。画面支持并排、叠加、差异图、同步缩放与拖动；叠加模式可用滑杆调整对比版不透明度（默认 50%），便于观察两张页面的叠放效果。点击变化框或使用差异导航可定位并放大局部。Ctrl＋滚轮或触控板捏合缩放，滚动与拖动平移。画面一致时显示一张基准缩略图。文字左右对照显示删除和新增内容，可分别选择复制；OFD 的文件、资源与 XML 对照在「内部文件」中查看。较矮窗口自动收紧页头与页面工具区，变化区域使用顶部「上一处差异」「下一处差异」导航。
3. 点「导出 HTML 报告」，发送保存的 `.html` 文件。收件人用浏览器离线打开即可复核。报告包含双方文件名、比较条件、文字和预览图，页脚标明 PageDiff 版本和项目地址。

原生界面与 HTML 共用同一份比较结果。HTML 仍保留网页报告中的页映射与忽略区域参数草稿编辑器；这些草稿不修改当前比较结果。原生视图仅解码当前页的预览图片，切换页对后释放旧页缓存。HTML 写入或预算检查失败时保留已有导出文件。

文档、图片及图片与文档的画面比较均可在页头「比较设置」中调整「差异框显示」：

| 参数 | 默认值 | 作用 |
|---|---|---|
| 最小区域变化像素数 | 1 | 过滤变化像素较少的碎框 |
| 最小区域密度 | 5% | 按区域变化像素数 ÷ 外接框面积过滤大而稀疏的框；范围 0–100%，0% 关闭密度过滤 |

两项条件同时满足才展示该区域；需要减少碎框时可试用 512 像素＋5%。过滤发生在每页前 200 个区域的选择之前，不改变 `changed_pixels`、变化比例、全部变化范围、差异图或相同判定。设置修改后点击「开始比较」才生效，旧报告继续保留并标为上次结果；HTML 导出和历史重新比较使用成功报告的实际条件。「新一组」恢复 1 像素、5%。

报告主体随窗口宽度扩展，概况、画面对照、文字双栏和结构明细均使用可用空间。画面保持页面比例，文字随栏宽重新换行；左右文字栏之间的分隔线可拖动调整比例。

结构视图中的 PDF 绘图指令和内部 XML 使用只读的行对齐差异视图，支持选择复制和展开相同行；结构字段与资源明细仍单独列出。PDF 结构概览另展示整份文档的字体清单：状态、规范化名称、子集前缀、内嵌文件类型/字节数/SHA-256 与引用页；修改项可展开 `/Name`、`/SubsetTag`、`/Embedded`、`/FileSHA256` 等字段差异，字体条目超过 200 项时折叠并标注。

成功比较后，可从首页或页头时钟图标打开「重新比较」任务列表，查看两份文件的绝对路径、最近成功时间及比较条件摘要；点「返回对比」或按 Esc 返回报告。每条任务保存实际使用的页范围或指定页对、DPI、PDF 后端，以及适用的文档页码、TXT 编码和文本规则。只保存成功比较的条件，编辑草稿、失败和取消不会更新记录。

「重新比较」恢复该任务的原条件并读取最新文件；「调整后比较」恢复文件和条件，打开设置，点击「开始比较」后才运行。原先只比较前 5 页的任务不会自动改成整篇；文件更新导致页码越界时会报错，保留上次报告。同顺序文件与相同条件只更新时间，不同范围或条件分别保留；删除只移除该任务。旧记录标注「未记录比较条件」，只提供「设置后比较」：加载文件并恢复默认条件，确认设置后再开始。文件不存在时保持原会话并提示错误。

历史不保存报告，需要留存当时结果时请导出 HTML。Linux 记录保存在 `$XDG_DATA_HOME/zc310/pagediff/history.json`，未设置绝对路径时使用 `~/.local/share/zc310/pagediff/history.json`；macOS 使用 `~/Library/Application Support/zc310/pagediff/history.json`，Windows 使用 `%AppData%\zc310\pagediff\history.json`。

报告的“渲染环境”按平台、渲染器、工具和字体分组，显示平台与具体系统版本（Windows、macOS 或 Linux 发行版）、Go 版本、实际渲染器版本和可用的构建提交信息。涉及 PDF 时记录所选后端实现版本，PDFium 使用 go-pdfium 模块版本标识；比较条件另列实际后端。系统安装 `fc-list` 时包含 Fontconfig 版本；Windows 没有 Fontconfig 时从字体注册表列出字体，macOS 没有 Fontconfig 时从系统字体文件读取名称表。字体家族／样式清单可展开并附 SHA-256，系统字体信息不可用时会注明原因。字体清单不等于页面实际使用记录，摘要不覆盖字体文件字节或匹配配置；复现时还应固定原始输入、字体文件和比较条件。

重比同一组文件会恢复正在查看的页对和视图。若该页的差异已修复，窗口会显示相同页，方便核对；若页对已不存在，则从报告首页开始。重比失败或取消时仍可查看和导出上次成功的报告。更换文件或交换基准版后从新报告首页开始。

TXT、OFD、PDF 和图片都先复制为独立临时快照，解码、解析和渲染共用该副本。复制完成后，即使生成器覆盖或替换源文件，本次比较仍读取已复制的内容；再次点击「重新比较」会读取最新文件。成功、失败或取消后均清理快照。

引擎能定位活动 Info 字典首字段中常见的直接 `/CreationDate` 日期串。只有核对两份文件其余字节完全相同时，才显示「仅创建时间变化」。其他布局或额外字节变化会保留「文件字节不同」的结果。扫描页按画面比较，无 OCR。比较范围、预算及结构规范化规则见 [pdf-compare](../pdf-compare/README.md)。

Linux 和 macOS 可在终端运行 `pagediff --help`、`pagediff --version` 和 `pagediff -v`，无需打开窗口。`--page` 和 `--dpi` 仅接受图片与文档的文件组合；`--encoding-before` 和 `--encoding-after` 用于对应侧 TXT，编码值为 `auto`、`utf-8`、`utf-16le`、`utf-16be`、`gb18030`。`--text-mode strict|content` 仅用于含 TXT 的比较，`--text-pages 1-3,5` 仅用于 TXT 与文档。非法参数、选项不适用或文件数量错误在打开窗口前返回用法错误。正常关闭或查看帮助、版本返回 0，输入文件或启动失败返回 1，参数用法错误返回 2。实际页码不存在或 TXT 解码失败等比较错误会在窗口显示并保留上次报告。Windows 包使用图形程序子系统，版本可在「关于」中查看。发现差异后可继续在窗口中审阅。
