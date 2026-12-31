# ofd-converter

OFD 文档转换命令行工具，支持将 OFD 文件转换为 PDF、PS（PostScript）、TeX（PGF）、DOCX（Word）、PPTX（PowerPoint）、纯文本、Markdown、单文件 HTML 和图像格式（包括多页 TIFF），也支持将 EML 邮件、SVG、CSV/TSV、PDF、XPS、Markdown、Office 文档（doc/docx/odt/rtf/wps/pptx/xlsx 等）和 HTML/MHTML 转换为 OFD 或 PDF。

使用本工具处理文档前，请阅读项目根目录的 [免责声明](../../DISCLAIMER.md)。转换结果不保证适用于特定业务、法律或合规场景。

## 编译

```bash
go build .
```

需要 Go 1.27 或更高版本。提交推送到 GitHub 后，可在仓库外安装 `main` 分支版本；也可在仓库根目录安装当前检出的源码：

```bash
# 远程 main 分支
go install github.com/zc310/ofd/cmd/ofd-converter@main
# 当前本地检出：在仓库根目录执行
go install ./cmd/ofd-converter
```

程序安装到 `GOBIN`，未设置时为 `$(go env GOPATH)/bin`；请确保该目录位于 `PATH` 中。Office、HTML、EML、SVG、XPS 和 OCR 转换仍需按对应格式安装外部工具，见下文。

## 用法

```
ofd-converter [选项] <输入文件> [输出文件或目录]

ofd-converter [选项] --input-dir <输入目录> --output-dir <输出目录>
```

查看命令帮助：

```bash
ofd-converter --help
```

## 选项

| 选项                   | 说明                                                                                                                                                  |
|------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------|
| `-o`, `-output`        | 输出文件路径或目录，多页图片时可为 `.zip` 文件或目录                                                                                                  |
| `-input-dir`           | 批量转换的输入目录；需要同时指定 `-output-dir`                                                                                                        |
| `-output-dir`          | 批量转换的输出目录；保留输入目录的相对路径结构                                                                                                        |
| `-format`              | 输出格式: `ofd`, `pdf`, `ps`, `tex`, `docx`, `pptx`, `txt`, `md`, `markdown`, `html`, `png`, `jpg`, `webp`, `tiff`, `svg` |
| `--pdf-lossy-images`   | OFD 转 PDF 时允许图片颜色使用有损 JPEG（质量 `75`），透明蒙版仍无损保存；默认关闭，不改变文字和矢量图形 |
| `--pdf-embed-external-fonts` | OFD 转 PDF 时嵌入系统或注册的回退字体；默认关闭，OFD 内嵌字体仍会嵌入 |
| `-from`                | 输入格式（可选）: `eml`, `svg`, `csv`, `tsv`, `png`, `jpg`, `tiff`, `pdf`, `xps`, `md`, `docx`, `doc`, `odt`, `rtf`, `wps`, `pptx`, `xlsx`, `mhtml`, `html` 等；缺省按输入文件扩展名推断 |
| `--config`            | 加载 YAML 配置，按输入扩展名调用外部命令生成 PDF 或 OFD |
| `-html-format`         | HTML 页面格式: `png`, `jpg`, `webp` 或 `svg`，默认 `png` |
| `-dpi`                 | 输出分辨率 (1-1200)，默认 150                                                                                                                         |
| `-png-compression-level` | PNG 无损压缩级别 `1-9`；`1` 优先速度，`9` 优先压缩率；默认 `0` 使用紧凑无损编码，自动选择压缩级别，并按需使用索引色和重复行复用 |
| `--parallel-rendering` | 并行渲染 PDF 和多页 PNG，按页序写出，默认关闭 |
| `-raster-backend`      | PNG/JPG/WebP 栅格后端：`canvas`（默认） |
| `-page`                | 指定全局页码 (从 1 开始)，0 表示全部文档体的页面；OFD 输入的 PDF/PS/TeX/文本/Markdown/图片等输出使用此页码                                                      |
| `-bg`                  | 背景颜色: `transparent`, `white`, `black`，默认 `white`                                                                                               |
| `-ocr`                 | 图片转 OFD 时启用 OCR 并生成不可见文字层；默认关闭，需要安装 Tesseract                                                                                |
| `-ocr-language`        | Tesseract OCR 语言，默认 `chi_sim+eng`；可指定单个语言或组合，需安装对应语言包                                                                        |
| `-csv-no-header`       | CSV/TSV 首行也是数据，不作为续页重复表头；默认关闭 |
| `-csv-encoding`        | CSV/TSV 输入编码：`utf-8`（默认，接受 BOM）、`gb18030`、`gbk` |
| `-csv-title`           | CSV/TSV 文档标题；默认输入文件名（不含扩展名） |
| `-csv-font`            | CSV/TSV 嵌入字体文件（TTF/OTF/TTC）；默认使用内置或系统中文字体 |
| `-dir`                 | 不压缩，将多页图片直接保存到输出目录下的多个文件                                                                                                      |
| `-workers`             | 批量转换并发数，默认 `4`                                                                                                                              |
| `-external-workers`    | 外部工具批量转换并发数，默认 `2` |
| `-soffice`             | LibreOffice 可执行文件路径；缺省按 `OFD_SOFFICE`、`PATH` 和常见安装路径查找；仅 Office 文档输入使用                                                   |
| `-xpstopdf`            | `xpstopdf` 可执行文件路径；缺省按 `OFD_XPSTOPDF`、`PATH` 查找；仅 XPS 输入使用                                                                       |
| `-chrome`              | Chrome/Chromium 可执行文件路径；缺省按 `OFD_CHROME`、`PATH` 查找，其余常见安装目录由 chromedp 处理；HTML/MHTML/EML/SVG 输入使用 |
| `-temp-dir`            | 外部工具临时文件目录，缺省使用系统临时目录 |
| `-office-timeout`      | 外部工具转换超时秒数，`0` 使用默认 120 秒，配置后端可单独指定 |
| `-paper`               | 打印纸张尺寸: `A4`, `A3`, `A5`, `Letter`, `Legal`, `B5`, `16开`；HTML/MHTML/EML/SVG、CSV/TSV 输入生效，默认 `A4` |
| `-landscape`           | 横向打印，交换纸张宽高；HTML/MHTML/EML/SVG、CSV/TSV 输入生效，可与 `-paper` 配合使用 |
| `-no-print-background` | 不打印背景颜色和图片；HTML/MHTML/EML 输入生效，不改变 SVG 图形本身的填充 |
| `-allow-remote`        | 允许 HTML/MHTML 加载外部资源、EML 正文加载 HTTP(S) 图片，或 Markdown 加载公网 HTTP(S) 图片；默认禁止。SVG 使用自包含资源 |
| `-chrome-no-sandbox`   | 禁用 Chrome 沙箱（容器或 root 环境可能需要）；HTML/MHTML/EML/SVG 输入生效 |
| `-password`            | 加密输入文档的打开口令；**目前仅 PDF 输入生效**，OFD 的包级加密尚不支持                                                                               |
| `-pdf-strict`          | PDF 导入遇到已报告的内容缺失或近似转换时失败，默认关闭 |
| `-pdf-save-repaired-fonts` | 将修复后的内嵌字体保存到 OFD，默认关闭；默认保存 PDF 解码后的原始字体程序 |
| `-pdf-image-mode`      | PDF 图片模式：`compatible`（默认，CMYK JPEG 转为 RGB PNG）、`compact`（无蒙版 CMYK JPEG 转为有损 RGB JPEG）或 `lossless`（与默认模式相同） |
| `-pdf-jpeg-quality`    | `compact` 模式的 JPEG 质量，范围 `1-100`；`0` 使用默认 `90`。带 Mask/SMask 的图片仍输出 PNG |
| `-pdf-max-input-bytes` | PDF 输入字节上限，支持 `B`、`KB`/`KiB`、`MB`/`MiB`、`GB`/`GiB`、`TB`/`TiB`；`0` 使用默认 512MiB |
| `-pdf-max-total-decoded-bytes` | PDF 累计解码字节上限，支持 `B`、`KB`/`KiB`、`MB`/`MiB`、`GB`/`GiB`、`TB`/`TiB`；`0` 使用默认 1GiB |
| `-pdf-max-image-pixels` | PDF 单图片像素上限，`0` 使用默认 100,000,000 |
| `-pdf-max-total-image-pixels` | PDF 累计图片解码与合成像素上限，`0` 使用默认 2,000,000,000 |
| `-pdf-max-operations` | PDF 转换处理量上限，`0` 使用默认 1,000,000,000 |
| `-md-tables`           | OFD 转 Markdown 时按文字位置识别无边框表格并输出 GFM 表格；默认关闭，双栏正文或公式排版可能误判                                                       |
| `-no-html-text-layer`  | OFD 转 HTML 时不输出透明文字层；默认输出，关闭后文字不可选中、不可浏览器内查找、不可朗读                                                              |
| `-no-docx-tables`      | OFD 转 DOCX 时不按文字位置识别表格，只输出纯文字段落；默认开启识别，双栏正文或公式排版可能误判                                                        |
| `-no-docx-images`      | OFD 转 DOCX 时不内嵌图片；默认内嵌，每页最多 64 张，SVG 等矢量图始终跳过                                                                              |
| `-docx-annotations`    | OFD 转 DOCX 时保留批注层文字；默认剔除水印与印章等叠加标记                                                                                            |
| `-recursive`           | 批量转换时递归扫描输入目录，默认开启；可使用 `-recursive=false` 关闭                                                                                  |
| `-overwrite`           | 批量转换时覆盖已有输出，默认开启；使用 `-overwrite=false` 将已有输出记为失败                                                                          |
| `-skip-existing`       | 批量转换时跳过已有输出，不计为失败；不能与 `-overwrite=false` 同时使用                                                                                |
| `-version`             | 输出工具版本后立即返回，不读取输入文件                                                                                                                |

输出格式可通过 `-format` 指定，也可根据输出文件扩展名自动推断（`.zip` 需要显式指定 `-format`）。输入默认为 OFD，PDF、XPS 等其它输入按文件扩展名识别为对应导入器，也可用 `-from` 显式指定。多个文档体按出现顺序合并，页码从所有文档体的第一张页面开始连续计算。

OFD 转图片时，页面宽高分别按毫米尺寸乘以 DPI 并换算为像素，结果向上取整以覆盖完整页面。

转换只解析签章声明及页面印章外观，不执行引用摘要或密码学验签。
需要验证原 OFD 签名时，单独调用 [`sign.Verify`](../../pkg/sign/README.md#完整验证)。

OFD 矢量印章在 PDF 中保存为可打印的印章注释：章内文字以矢量轮廓显示，
原文保存在注释说明中，避免小字影响正文提取时的列位置和换行。
阅读器若关闭注释显示或打印，可能不显示或打印这些印章。

OFD 转 PDF 默认不新增有损压缩。需要减小图片占用时可显式开启：

```sh
ofd-converter --pdf-lossy-images input.ofd output.pdf
```

此选项允许把 PNG 等图片的颜色数据转为 JPEG，已有 JPEG 尽量不重复压缩，
透明通道以无损 SMask 保存；不保证每张图片或整份文档一定变小。
它不控制 PDF 导入、外部工具直接生成的 PDF、PNG/JPG 输出，也不受 `--pdf-jpeg-quality`
影响（后者仅用于 PDF 导入）。新编码 JPEG 使用固定质量 `75`，暂不提供质量参数。
批量转换时必须通过 `-format` 指定统一的输出格式；默认使用 4 个并发任务，单个文件失败后会继续转换其他文件，全部任务完成后返回失败汇总。

### PostScript 输出

```sh
ofd-converter input.ofd output.ps
ofd-converter --format ps --page 2 input.ofd > page-2.ps
ofd-converter --format ps --dpi 300 --input-dir ./input --output-dir ./output
```

PS 为 PostScript Level 3 单个多页文档，保留原页面尺寸，多个文档体按全局页序合并。
生成 PS 使用 Go 实现，无需安装 Ghostscript；查看或打印需使用支持 PostScript 的软件或设备。
普通页面保留矢量路径，文字转为字形轮廓，不能搜索或复制文字。
包含连续透明度、渐变、图案或正片叠底/变暗混合的页面按 `--dpi` 整页合成后嵌入，
CLI 默认 `150` DPI；可用 `--dpi 300` 提高打印清晰度，代价是内存及文件体积增加。
`--bg` 控制背景色，`transparent` 在最终纸面上以白色为底合成。
PS 不保留链接、大纲、独立印章注释或原 OFD 签名；印章外观随页面一起输出。
当前不提供 EPS 输出。

Go 调用使用 `converter.Encode(ctx, "ps", input, output, converter.DPI(300))`；
支持 `converter.Page(n)`，库的默认合成分辨率为 `96` DPI。

### TeX / PGF 输出

```sh
ofd-converter input.ofd output.tex
ofd-converter --format tex --page 2 input.ofd > page-2.tex
ofd-converter --format tex --dpi 300 --input-dir ./input --output-dir ./output
pdflatex -no-shell-escape -halt-on-error output.tex
```

输出为完整的 LaTeX 文档，每个源页面对应一张 PGF 图，保留各页尺寸和全局页序。
图片以压缩数据内嵌，不需要附带资源文件；生成 `.tex` 不依赖 TeX 环境，
编译需要安装 PGF 包的 pdfLaTeX 或 LuaLaTeX，并使用 PDF 输出模式。
文字转为字形轮廓，不依赖 TeX 中文字体，也不能搜索、复制或作为文字段落编辑。
普通页面保留矢量路径；包含透明度、渐变、图案或正片叠底/变暗混合的页面按
`--dpi` 整页合成（CLI 默认 `150` DPI，库默认 `96` DPI）。
`--bg` 控制背景色，透明背景最终以白色纸面合成。
不保留链接、大纲、独立印章注释和原 OFD 签名；印章外观随页面输出。

Go 调用：`converter.Encode(ctx, "tex", input, output, converter.Page(2), converter.DPI(300))`。

### 选项作用范围

部分选项只在特定转换方向生效，容易误用。下表列出常见选项的适用范围：

| 选项                                                                     | 生效的转换方向                    | 说明                                                 |
|--------------------------------------------------------------------------|-----------------------------------|------------------------------------------------------|
| `-paper`、`-landscape`                                                   | HTML/MHTML/EML/SVG、CSV/TSV → PDF/OFD | 控制输出纸张尺寸和方向；CSV/TSV 由 Go 排版，其余由 Chrome 排版 |
| `-csv-no-header`、`-csv-encoding`、`-csv-title`、`-csv-font`                | CSV/TSV 导入                      | 控制表头、文本编码、标题和嵌入字体 |
| `-chrome-no-sandbox`、`-chrome`                                          | HTML/MHTML/EML/SVG → PDF/OFD      | 控制 Chrome 可执行文件和运行方式 |
| `-no-print-background`                                                  | HTML/MHTML/EML → PDF/OFD          | 控制背景 |
| `-allow-remote`                                                         | HTML/MHTML/EML → PDF/OFD、Markdown → OFD | 允许外部资源；EML 仅放行正文 HTTP(S) 图片，Markdown 仅允许公网 HTTP(S) 图片 |
| `-soffice`                                                               | Office 文档 → PDF/OFD             | 仅影响 LibreOffice 调用                              |
| `-xpstopdf`                                                              | XPS → PDF/OFD                     | 仅影响 xpstopdf 调用                                |
| `--config`                                                               | 配置的源格式 → PDF/OFD            | 新增输入扩展名或为已有格式指定外部命令 |
| `-office-timeout`                                                        | 使用外部工具的转换                | 超时秒数，默认 120。配置的 `timeout` 优先 |
| `-temp-dir`                                                              | 使用外部工具的转换                | 临时文件根目录 |
| `-page`                                                                  | OFD → PDF/PS/TeX/txt/md/图片等        | 选择要转换的页面                                     |
| `-md-tables`                                                             | OFD → Markdown                    | 识别无边框表格并输出 GFM 表格，默认关闭              |
| `-no-html-text-layer`                                                    | OFD → HTML                        | 关闭透明文字层                                       |
| `-no-docx-tables`                                                        | OFD → DOCX                        | 关闭表格识别，只输出文字段落                         |
| `-no-docx-images`                                                        | OFD → DOCX                        | 关闭图片内嵌                                         |
| `-docx-annotations`                                                      | OFD → DOCX                        | 保留批注层文字（默认剔除）                           |
| `-dpi`、`-bg`                                                            | OFD → 图片、HTML、PS、TeX              | PS/TeX 的 DPI 只影响复杂页面合成；PDF 为矢量输出，不受 `-dpi` 影响 |
| `-raster-backend`                                                        | OFD → PNG/JPG/WebP                | 选择页面栅格化后端                                  |
| `-png-compression-level`                                                 | OFD → PNG                         | 调整 PNG 编码速度与体积，像素保持无损；单页、目录、ZIP 和批量输出均生效 |
| `-ocr`、`-ocr-language`                                                  | 图片 → OFD                        | 启用 OCR 文字层并选择 Tesseract 语言                 |
| `-pdf-strict`、`-pdf-save-repaired-fonts`、`-pdf-image-*`、`-pdf-max-*` | PDF 导入及经外部工具生成 PDF 后导入 OFD | 每次转换独立计数。配置后端直接输出 PDF 时也应用文件大小与结构校验相关的预算 |
| `-html-format`                                                           | OFD → HTML                        | 选择内嵌 `png`/`jpg`/`webp`/`svg`                    |

需要注意：

- `-paper` 和 `-landscape` **不会**改变 OFD → PDF、Markdown → OFD、Office → OFD/PDF 的页面尺寸。OFD → PDF 保留原页面尺寸；Markdown → OFD 使用固定 A4 版式；Office → OFD/PDF 使用源文档自身的页面设置。
- 图片转 OFD 默认只嵌入图片；指定 `-ocr` 后才调用本机 Tesseract，默认语言为 `chi_sim+eng`，即简体中文与英文。
- 因此，例如把 `-landscape` 用在 `ofd-converter input.ofd output.pdf` 上不会有任何效果。

## 退出码

OFD导出默认按所选页面所属文档体检查 `Export` 和访问有效期，包括文字、PDF、HTML和图片。
权限拒绝属于文档处理失败（退出 `1`），初始预检拒绝不产生内容，处理中到期可能留下部分产物，
应以退出码判断成功并丢弃失败输出。CLI不提供忽略声明开关；Go授权诊断使用
`converter.WithPermissionPolicy`。预览/打印使用reader的用途接口，不把格式转换当作权限绕过。

| 退出码 | 含义                                                                                                                                                                     |
|--------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `0`    | 转换成功；`--version` 输出版本号也算成功                                                                                                                                 |
| `1`    | 转换失败；批量模式下表示至少有一个文件失败，具体失败文件与原因写入标准错误                                                                                               |
| `2`    | 命令写法或配置不对：未知选项、未指定输入文件、输入文件不存在、不支持的格式、`-dpi`/`-page`/`-html-format` 取值越界、输入与输出指向同一文件、批量目录缺失或与输出目录相同 |
| `130`  | 用户按 Ctrl-C 主动停止。转换在页与页之间检查该信号，不会跑完当前文件                                                                                                     |

`2` 与 `1` 的界线是「命令要不要改」：前者重试没有意义，后者可能是文档本身有问题，
批量任务里更需要靠这个区分判断是否该整体重跑。批量模式下**单个文件**转换失败仍
按 `1` 汇总，不会因为参数分层被记成 `2`。

PDF 预算参数的负值或超出允许范围返回 `2`；文档超过预算、严格模式遇到诊断返回 `1`。
外部转换配置无法读取或内容无效时返回 `2`。命令无法执行、超时或产物验证失败时返回 `1`。

### 加密文档

`-password` 提供打开口令，目前只作用于 PDF 输入。口令不对时转换直接失败并说明
原因，不重试：

```bash
ofd-converter -password 'secret' -format ofd enc.pdf out.ofd
```

口令会出现在进程命令行里，同主机其他用户可从 `ps` 读到。批量处理加密文档时应
确认执行环境可信。

OFD 的条目加密（GM/T 0099-2020）目前支持识别：存在解密入口的输入会明确报告
“已加密且未解锁”，`-password` 尚不能用于解锁 OFD。可通过
[`pkg/crypt.Inspect`](../../pkg/crypt/README.md) 检查加密元数据；库调用方也可先用
`pkg/crypt.Decrypt` 将单次加密操作恢复为明文 OFD，再交给转换 API。
命令行可先执行 `ofd-crypt decrypt --password-file password.txt -o plain.ofd encrypted.ofd`，
随后转换 `plain.ofd`，详见 [ofd-crypt](../ofd-crypt/README.md)。
Go 转换 API 可直接接收完整解锁的 `crypt.Open` 只读视图，无需先生成明文 ZIP；
部分视图仍返回 `crypt.ErrLocked`。

### 中断

转换按页推进，每渲染完一页就检查一次取消信号，因此 `Ctrl-C` 会在当前页结束后
立即停止，而不是跑完整个文件（批量模式同理）。停止时输出 `已取消。` 并以退出码
`130` 退出——这是用户主动停止，不是转换失败。

Office、HTML 转换期间的取消也会传给外部进程，并清理临时目录。转换在主要阶段的
读写边界检查取消；已经阻塞的底层 I/O 需要先返回。失败或取消后的部分输出应丢弃，
即使 PDF 已完成结构收尾，也应以命令退出码判断是否成功。

## 示例

### PDF 转 OFD

```bash
ofd-converter input.pdf output.ofd
ofd-converter -from pdf -format ofd input.pdf output.ofd
ofd-converter --pdf-strict --pdf-max-input-bytes 33554432 input.pdf output.ofd
ofd-converter --pdf-max-total-decoded-bytes 4GiB input.pdf output.ofd
ofd-converter --pdf-image-mode compact --pdf-jpeg-quality 75 input.pdf compact.ofd
ofd-converter --pdf-image-mode lossless input.pdf lossless.ofd
ofd-converter --pdf-save-repaired-fonts input.pdf repaired-fonts.ofd
```

PDF 的创建和修改时间按源时间的年月日写入 OFD 的 `DocInfo`；时分秒及
时区不会写入这两个日期字段。源日期缺失或无法解析时省略，不使用文件系统时间
或转换时间。PDF `/Info` 与 XMP 的元数据按 PDF 解析器的校验结果读取。
OFD 包内 ZIP 条目使用固定时间。

JPX 图片统一使用纯 Go 的 `seehuhn.de/go/jpx` 解码，无需 CGO、额外开发库或构建标签。
支持范围见 [PDF 支持清单](../../docs/PDF-SUPPORT.md)。

`compatible` 默认保留非 CMYK JPEG 的原始码流，将 CMYK JPEG 转为 RGB PNG，避免额外的
有损压缩；`lossless` 与默认模式的图片处理一致。`compact` 将无 `Mask` 或 `SMask` 的
CMYK JPEG 转为 RGB JPEG（默认质量 `90`），可能产生额外画质损失，可用
`--pdf-jpeg-quality` 调整质量。带遮罩或需要像素变换的 JPEG 仍输出 PNG。
PNG 不能消除源 JPEG 原有的压缩损失，也不能保留原始 CMYK 色彩空间。

PDF 转 OFD 默认保存解码后的原始内嵌字体字节。需要把修复结果直接存入包内时启用
`--pdf-save-repaired-fonts`；转换中的字形映射和度量始终使用修复后的字体。
原始裸 CFF 也会原样保存；需要 OpenType 包装及旧式 CFF 私有字段清理时使用该开关。
Type3 的语义字体和缺字体时生成的替代字体继续按转换结果保存。

PDF 导入默认限制输入、页数、对象数、解压流、图片像素、字体、输出图元、处理量与
递归深度。所有预算超限都会终止转换。CLI 可调整输入、累计解码字节和图片预算；完整默认值及库 API
见 [PDF 支持清单](../../docs/PDF-SUPPORT.md#资源预算与诊断)。

普通模式遇到已识别的内容缺失或近似转换，会继续生成 OFD，并向标准错误报告诊断码、
输入文件、页号、对象编号与资源名。`--pdf-strict` 在首条诊断后失败，已有输出文件保留。
严格模式针对已报告的转换缺口，不代表完整实现 PDF 规范。

### EML 邮件与 SVG 转 OFD

两种输入都需要本机 Chrome/Chromium，可通过 `-chrome` 或 `OFD_CHROME` 指定路径。

```bash
ofd-converter testdata/eml/project-update.eml /tmp/project-update.ofd
ofd-converter message.eml /tmp/message.pdf
ofd-converter --landscape testdata/svg/workflow.svg /tmp/workflow.ofd
ofd-converter --paper A3 --landscape drawing.svg /tmp/drawing.pdf
```

EML 解析邮件头、MIME 正文和 CID 内嵌图片，输出附件文件名、类型和大小清单；
HTML/纯文本备选正文只选一份。EML→OFD 同时把原附件写入 OFD 附件区，可由阅读器下载，
不把附件自动转换为页面；直接 EML→PDF 仅输出画面和附件清单。
SVG 使用自包含资源，按所选纸张等比放置，保留浏览器及 PDF 导入支持的矢量与文字。
直接输出 PDF 时使用浏览器产物；OFD 目标执行 PDF 导入，沿用 `-pdf-*` 预算和诊断。
未安装浏览器、损坏输入或不支持的内容返回转换失败（退出码 `1`），无效纸张名返回 `2`。

范围和限制见 [EML 支持清单](../../docs/EML-SUPPORT.md)、[SVG 支持清单](../../docs/SVG-SUPPORT.md)。

### CSV / TSV 转 OFD

首行默认作为表头，在续页重复；按内容分配列宽，单元格自动换行，长表自动分页。
所有字段按文本保留，编号 `0001` 和金额 `12.30` 不会被自动转换；支持带引号的分隔符和换行。
默认读取 UTF-8（可带 BOM），其他编码通过 `-csv-encoding` 明确选择。

```bash
ofd-converter data.csv /tmp/table.ofd
ofd-converter --paper A3 --landscape data.tsv /tmp/table.ofd
ofd-converter --csv-no-header --csv-title "设备台账" data.csv /tmp/table.ofd
ofd-converter --csv-encoding gb18030 --csv-font fonts/cjk.ttf data.csv /tmp/table.pdf
```

中文自动查找系统字体并嵌入输出；找不到时用 `-csv-font` 指定字体。纯拉丁文本使用内置字体。
输入列数不一致、损坏的引号或排版失败会报错，CLI 文件输出失败保留已有目标。
无有效记录时返回转换失败（退出码 `1`）；无效编码名或纸张名返回参数错误（退出码 `2`）。
输入范围、资源限制和 Go API 见 [CSV/TSV 支持清单](../../docs/CSV-SUPPORT.md)。

### Markdown 转 OFD

Markdown 输入通过 `creator/flow` 重新排版为 A4 固定版式，支持标题、段落、列表、引用、代码块、GFM 表格和本地图片。默认输出逻辑字体，代码按等宽字体度量并由阅读端回退；标注已知语言的代码块使用 GitHub 浅色语法高亮，未标注或未知语言默认灰底灰字，不自动猜测语言。行内代码不做语法高亮。出于安全考虑，**不会抓取远程图片**（`http`/`https` 地址会被跳过并记录警告）。相对图片路径以 Markdown 文件所在目录为基准。`-paper` 和 `-landscape` 对 Markdown 输入不生效。

表格使用自动列宽、换行和重复表头，不再自动旋转宽表格；超长代码行按面板宽度自动折行，保留高亮和原有空白。正文中不可断开的长词／URL、代码中无法放入版心的单个字素以及超高图片会返回错误，而不是溢出版心。公文 front matter 使用 flow 的基础公文布局，机关标志默认 32pt。详细限制与 Go 自定义字体入口见 [Markdown 导入说明](../../pkg/converter/import/markdown/README.md)。

支持 GitHub 风格 Alerts：引用块第一行独占 `> [!NOTE]`、`> [!TIP]`、`> [!IMPORTANT]`、
`> [!WARNING]` 或 `> [!CAUTION]`，转换后显示类型标题、同色矢量图标和左侧上下端向右微弯的色条，正文仍可包含列表、表格和代码块。图标由内嵌 SVG 轮廓转换，不依赖图标字体或网络。

行内链接与自动链接会写成文字图元上的 `CLICK` 动作，OFD 阅读器与 PDF 导出都能点。目标原样保留，相对路径不拼成绝对路径。空目标（`[文字]()`）与纯锚点（`[文字](#标题)`）只按链接配色、不生成动作——Markdown 标题不会被写成 OFD 大纲，锚点无处可跳。

```bash
ofd-converter input.md output.ofd
ofd-converter -from md -format ofd input.md output.ofd
```

### 图片转 OFD

图片按页面尺寸整幅嵌入，不做版面切分。默认只嵌图片，**不产生文字层**——文档体积最小，但既不能搜索也不能复制文字。

加 `-ocr` 后会调用本机 Tesseract 识别文字，生成一个**不可见文字层**盖在图片上：视觉仍是原图，但文字可选中、可被浏览器和 PDF 阅读器内查找。Tesseract 未安装或语言包缺失时会返回明确错误，不会静默降级。默认语言 `chi_sim+eng`（简体中文 + 英文），可用 `-ocr-language` 换成 `eng`、`chi_sim` 或其它已安装语言的组合。

扫描件要得到可搜索的 PDF 时，图片 → OFD（带 OCR）→ PDF 是比直接转 PDF 更可控的路径。

```bash
ofd-converter scan.png output.ofd
ofd-converter -ocr -ocr-language chi_sim+eng scan.png output.ofd
```

### Office 文档转 OFD / PDF

通过 LibreOffice 命令行转换 Office 文档：转 OFD 时先转 PDF 再复用 PDF→OFD（保留文字层），转 PDF 时直接输出。需要目标机器已安装 LibreOffice；未安装会返回明确错误。支持 `doc/docx/odt/rtf/wps`、`ppt/pptx/odp`、`xls/xlsx/ods` 等常见格式。页面尺寸沿用源文档设置，`-paper` 和 `-landscape` 在此方向不生效。

```bash
ofd-converter report.docx report.pdf
ofd-converter --from docx --format ofd report.docx report.ofd
ofd-converter report.doc report.ofd
ofd-converter --soffice /opt/libreoffice/program/soffice --office-timeout 300 report.pptx report.ofd
```

批量转换 Office 文档或 HTML/MHTML 时通过 `-external-workers`（默认 2）限制同时运行的 LibreOffice/Chrome 进程数，普通输入仍使用 `-workers`。

### 配置外部命令生成 PDF 或 OFD

通过 `--config` 加载本地 YAML 文件。`routes` 将扩展名指向 `providers` 中的命令。
例如，可用 Calibre 的 `ebook-convert` 接入 EPUB，在安装了 Microsoft Word 的 Windows
工作站上使用 JScript 导出 DOC 和 DOCX。将脚本保存到配置所指的位置。
[word-to-pdf.js](examples/word-to-pdf.js)

```yaml
providers:
  calibre:
    command: ebook-convert
    args: ['{input}', '{output}']
  msword:
    command: cscript.exe
    args: ['//nologo', 'C:\ofd-tools\word-to-pdf.js', '{input}', '{output}']
    timeout: 120s
    max_concurrency: 1

routes:
  .epub: calibre
  .doc: msword
  .docx: msword
```

```sh
ofd-converter --config converters.yaml book.epub book.pdf
ofd-converter --config converters.yaml book.epub book.ofd
ofd-converter --config converters.yaml report.docx report.ofd
ofd-converter --config converters.yaml --input-dir ./docs --output-dir ./ofd --format ofd
```

- 路由用于 PDF 和 OFD 目标，优先使用显式的 `--from`，缺省按文件的最后一个后缀匹配，
  大小写不敏感。未匹配时由内置转换器处理。`.pdf` 和 `.ofd` 是保留的输入格式。
- `command` 可用 `PATH` 中的程序名、绝对路径或相对于启动 CLI 目录的路径（如 `./convert`）。
  `args` 是参数数组，必须包含 `{input}` 和 `{output}`。程序直接接收替换后的参数，
  可写成 `--source={input}` 等形式。脚本和其他附加文件可用绝对路径。
- 每次运行使用独立临时工作目录。`{input}` 是源文件的绝对路径，工具可按源文件位置查找
  相邻资源。以只读方式打开源文件，向 `{output}` 指定的临时路径写入 PDF，写完后以 `0`
  退出。PDF 目标校验后原样输出，OFD 目标沿用 `--pdf-*` 导入选项。写文件时在转换成功后
  替换目标文件，命令及导入诊断通过标准错误报告。
- `timeout` 使用 `120s`、`2m` 等时长，缺省继承 `--office-timeout`。`max_concurrency`
  限制同一后端同时运行的命令数，`0` 或省略表示只受批量 `--external-workers` 的限制。
  命中后端后，命令失败会报告该后端和错误。

外部命令以 `ofd-converter` 的运行账户执行，请使用受信任的配置和脚本。
Word 示例以当前 Windows 用户身份启动 Word，正常结束时关闭文档和 Word。
无人值守环境的适用范围见[微软 Office 自动化说明](https://learn.microsoft.com/office/client-developer/integration/considerations-unattended-automation-office-microsoft-365-for-unattended-rpa)。

### XPS 转 OFD / PDF

XPS 输入通过系统的 `xpstopdf` 转换为 PDF，再由现有 PDF 导入器转换为 OFD。需要目标机器安装 libgxps；也可以通过 `-xpstopdf` 或 `OFD_XPSTOPDF` 指定可执行文件路径。XPS 转 PDF 时不会经过 OFD 中间格式。

```bash
ofd-converter input.xps output.pdf
ofd-converter input.xps output.ofd
ofd-converter -xpstopdf /usr/bin/xpstopdf input.xps output.ofd
```

XPS 与 Office/HTML 输入一样受 `-office-timeout` 和 `-temp-dir` 控制；批量转换时受 `-external-workers` 限制。

### HTML/MHTML 转 OFD / PDF

通过 Chrome/Chromium 打印引擎渲染 HTML/MHTML：转 OFD 时先转 PDF 再复用 PDF→OFD，转 PDF 时直接输出。需要目标机器已安装 Chrome/Chromium；未安装会返回明确错误。支持 `html/htm/xhtml` 与 `mhtml/mht`。默认禁止加载外部资源（仅本地与 `data:`），纸张默认 A4。

```bash
ofd-converter page.html page.pdf
ofd-converter --format ofd page.html page.ofd
ofd-converter --paper A3 --landscape page.html page.pdf
ofd-converter mail.mht mail.pdf
ofd-converter --chrome-no-sandbox --allow-remote page.html page.pdf
```

### OFD 转 PDF

输出页属于单个 OFD 文档体时，PDF 创建和修改日期沿用该文档体的 `DocInfo` 日期；
缺省字段省略。输出页跨多个文档体时省略这两个日期。源日期只有年月日；
若源日期显式包含时区，PDF 按日期当天零点及该时区编码，零点不表示源文档的实际创建时刻。
阅读器可能按自身时区显示日期。转换不会用文件系统时间或当前时间填充缺省日期。

OFD 与 PDF 互转时，相同输入在转换器版本、选项和所需字体等环境相同时以输出字节
可复现为目标；文件内容之外的工具版本、字体和外部转换程序可能影响结果。

默认只嵌入 OFD 中实际加载的内嵌字体。没有内嵌的字体，以及内嵌字体无法加载时
使用的系统或注册回退字体，不会作为字体程序写入 PDF。PDF 引用 OFD 声明的字体名，
阅读器可在目标机器查找字体；找不到时由阅读器替换。转换机使用回退字体计算的字宽
可能与目标字体不同，某些字形或布局因此可能变化。普通文字仍可搜索和复制。
阅读器对字体名和字符映射的支持也会影响查找结果；特殊字形的显示需在目标阅读器验证。
文字裁剪及部分渐变使用转换机的字形轮廓，目标字体不同也可能影响这些效果。
需要同时嵌入回退字体时：

```bash
ofd-converter input.ofd output.pdf
ofd-converter --pdf-embed-external-fonts input.ofd output.pdf
```

Go 调用方可使用 `converter.PDFEmbedExternalFonts(true)`；`reader.RenderPDF`
使用 `reader.RenderOptions{PDFEmbedExternalFonts: true}`。外部工具直接生成 PDF
时不使用此选项。

### OFD 转纯文本

只提取页面中的文字内容，不保留字体、颜色和页面布局。文字对象按 Y 坐标聚成行、行内按 X 坐标排序，并根据水平位置用空格补位对齐列（CJK 等全角字符按两列宽度计算）；不同页面之间使用分页符 `\f` 分隔。
同字体、同字号、同基线且几何上紧接的片段直接拼接，避免语法高亮的颜色边界引入额外空格。
字符坐标和聚行复用 `internal/textdoc`，与 PageDiff 的 OFD 比较使用同一提取入口；CTM 与模板、复合对象的位置变换会应用到片段。同一文字对象中的多个 TextCode 按各自位置处理，跨行片段分别输出；TXT 额外保留上述列对齐空格。

```bash
ofd-converter input.ofd output.txt
ofd-converter -format txt input.ofd output.txt
```

### OFD 转 Markdown

Markdown 转换只提取文字内容，不保留字体、颜色和页面布局：

- 首行一级标题使用 OFD 文档体的 `DocInfo.Title`；没有标题时使用 `OFD 文档`。
- 段落之间会补空行：按段首缩进、段落标记（`第 X 条`、`第 X 编`、`(一)`、`一、` 等）以及纵向段间距识别段落起点，避免 GFM 把多行软换行合并成同一段。
- 不同页面之间使用水平分隔线 `---` 分隔；若首个页面没有文字，不会在正文前输出多余分隔线。
- 以 `第 X 章` 开头的行（支持阿拉伯数字和中文数字）输出为二级标题 `##`。
- 其余标题根据字号比例以及编号（如 `1.`、`1.2.`、`1.2.3.`）识别为 `###` 及更深层级，最深不超过六级。
- 只有位于页面顶部或底部的纯页码行（如 `12`、`- 12 -`、`— 12 —`）会被过滤；页面中部的纯数字行（如代码行号、数据）会保留。
- 正文中的 Markdown 特殊字符（`\`、`` ` ``、`*`、`_`、`[`、`]`、`<`、`>`、`|`、`~` 及行首标记）会被转义。

## 输出格式说明

### OFD 转 Word（DOCX）

输出的是**可编辑的 Word 文本**，不是页面截图：OFD 的绝对坐标被转换成 Word 的标题、段落、列表、带框线表格与内嵌图片，文字可以直接改字、复制、重排。

代价是版面不再固定。换字体或改文字后 Word 会按自己的规则重排，所以发票、
证照这类依赖精确位置的版式会走形——这类需求请继续用 PDF 输出。

具体取舍：

- 字号与字体名按 OFD 原值写入 `w:sz` 与 `w:rFonts`，**不嵌入字体文件**，
  实际字形取决于打开方的系统字体。
- 纸张尺寸取首个有内容的页面；OFD 允许逐页不同尺寸，本转换不做逐页分节。
- **批注层的水印与印章默认剔除**。批注在 OFD 里承载的是叠加在正文上的标记：
  整页水印、电子印章、签章位置、阅读批注。实测保密宣传册首页的「保密资料」水印
  由 81 个批注文字对象组成，同页真实正文只有 5 个，不剔除时每个段落都会被水印
  文字淹没。用 `-docx-annotations` 可以保留。
- 页面模板层不作剔除：它常放页眉页脚与标题栏，是真内容。
- 行首带序号的行按列表条目输出（Word 自动编号，序号不在正文里重复显示）。
  只识别单段序号（「1.」「2)」「一、」「（三）」「· 」），且要求同段序号连续、
  从 1 开始。多段序号（「1.2.」）一律不识别——实测几乎都是章节号或带点前导符的
  目录条目，做成自动编号会丢掉前导符与页码并改写序号。跨页延续的列表（每页只有
  一条）也会漏判。
- 图片按页面上的纵向位置穿插进文字之间，栅格格式（PNG/JPEG/GIF/BMP/TIFF/EMF/WMF）
  按原始字节内嵌。每页最多 64 张，避免整版图片类的文档产出体量失控的文件。
- **SVG 等矢量图片会被跳过**。DOCX 没有等价的矢量内嵌表示，转成位图会损失清晰度，
  不如不输出。
- 图片图元的裁剪（`Clips`）与边框（`Border`）暂不还原，输出的是原始矩形。

用 `-no-docx-tables` 关闭表格识别（双栏正文、公式排版容易被误判成表格），
用 `-no-docx-images` 关闭图片内嵌。

```bash
ofd-converter 文档.ofd 文档.docx
ofd-converter -docx-annotations 文档.ofd 文档.docx
```

### Markdown 的表格识别

使用 `-md-tables` 时，还会根据文字的水平位置和空白间隔识别**无边框表格**（OFD 没有表格语义，表格只是文字对象的位置组合），输出 GFM 表格：第一行作为表头，跨多行的单元格会按纵向位置合并到同一行。该识别依赖版面位置，双栏正文、公式排版等可能被误判，因此默认关闭。

```bash
ofd-converter input.ofd output.md
ofd-converter -format markdown input.ofd output.md
ofd-converter -format markdown -md-tables input.ofd output.md
```

### 转换为指定格式的图片

```bash
ofd-converter -format png input.ofd output.png
ofd-converter -format jpg -bg white input.ofd output.jpg
ofd-converter -format webp -page 1 input.ofd output.webp
ofd-converter -format tiff -dpi 300 input.ofd output.tiff
ofd-converter -format svg input.ofd output.svg
```

SVG 默认按页将字体子集化后 base64 内嵌，仅保留该页文字使用的字形及其依赖，避免嵌入完整字体；字体无法子集化时保留原字体以避免缺字。

WebP 使用固定质量 90 的有损编码并保留透明通道，宽高单边最多 16383 像素。
体积和清晰度取决于页面内容；要求无损时可选择 PNG。

### OFD 转单文件 HTML

HTML 默认将每页渲染为内嵌 PNG；使用 `-html-format jpg`、`-html-format webp` 或 `-html-format svg` 可选择其他页面格式。各种格式都不依赖外部资源，并保留页面尺寸和浏览器打印分页。WebP 使用固定质量 90 的有损编码，可能减小 HTML 体积，实际效果取决于页面内容。HTML 的 `<title>` 优先使用 OFD 第一个文档体的非空 `DocInfo.Title`，没有标题时使用 `OFD 文档`。

页面上叠有一层**透明文字层**：视觉由页面图像承担，文字层让页面里的文字可选中、可被浏览器内查找（Ctrl+F）、可被屏幕阅读器朗读。它不内嵌字体，字号用容器查询单位随页面缩放，对产物体积影响可忽略（两页文档约 210 字节、0.2%）。代价是文字度量由浏览器用系统字体完成，与 OFD 版面可能有细微偏差，用 `-no-html-text-layer` 可关掉。

`-html-format svg` 与直接输出 SVG 共用按页字体子集化，字体和图片均内嵌，不依赖外部资源。

```bash
ofd-converter -format html input.ofd output.html
ofd-converter -format html -html-format jpg input.ofd output.html
ofd-converter -format html -html-format webp input.ofd output.html
ofd-converter -format html -html-format svg input.ofd output.html
ofd-converter -format html --no-html-text-layer input.ofd output.html
```

### 转换指定页面

```bash
ofd-converter -format png -page 3 input.ofd page3.png
```

### 多页输出为 zip 包或目录

```bash
ofd-converter -format png -o pages.zip input.ofd
ofd-converter -format png -o pages/ input.ofd
ofd-converter -format png -dir -o pages input.ofd
```

TIFF 输出为单个 TIFF 文件；多页 OFD 会写成多页 TIFF，支持 `.tif` 和 `.tiff` 扩展名。TIFF 使用 Deflate 压缩；背景默认为白色，DPI 由 `-dpi` 控制。

### 批量转换

批量模式递归查找输入目录中的 `.ofd` 和已注册导入格式。PDF 或 OFD 目标也会查找
`--config` 中配置的扩展名。扩展名大小写不敏感。文档输出保留输入目录的相对路径，
PNG/JPEG/WebP/SVG 等逐页图像格式每个输入使用独立目录保存页面图像。

```bash
# 默认使用 4 个并发任务，递归转换为 PDF
ofd-converter --input-dir ./ofd --output-dir ./pdf --format pdf

# 使用 8 个并发任务转换为 Markdown
ofd-converter --input-dir ./ofd --output-dir ./markdown --format md --workers 8

# 多页 OFD 转换为 PNG，每个 OFD 一个页面目录
ofd-converter --input-dir ./ofd --output-dir ./images --format png

# 只扫描输入目录的第一层
ofd-converter --input-dir ./ofd --output-dir ./pdf --format pdf --recursive=false

# 批量把 Office 文档转换为 OFD，限制 LibreOffice 并发为 2
ofd-converter --input-dir ./docs --output-dir ./ofd --format ofd --external-workers 2
```

例如，`input/nested/demo.ofd` 会生成 `output/nested/demo.pdf`；转换为 PNG 时会生成
`output/nested/demo/page-0001.png` 等页面文件。批量转换不会覆盖输入目录中的同名文件；如果有文件转换失败，
命令会在所有任务完成后返回退出码 `1`，并列出失败文件及错误原因。默认直接覆盖已有输出；使用
`-overwrite=false` 时，已有输出会记为失败且不会覆盖；使用 `-skip-existing` 时，已有输出会跳过且不计为失败。

### PNG 压缩和 PDF、PNG 并行渲染

PNG 输出保持像素无损。默认设置下，适合的少色不透明页面会使用索引色；在支持 AVX2 和
SSSE3 的 amd64 平台上，宽度 `256-16384`、高度 `64-1048576` 的不透明 RGBA 页面可使用
4 级压缩，采样到大面积浅色细微底纹时可改用 6 级压缩。普通行按内容选择滤波方式，
大面积同色且重复行较多的页面优先使用 None。
连续相同行使用 Up 滤波，每 32 个重复行复用一个以 7 级压缩生成的 DEFLATE 块。
其他平台或尺寸回退到通用编码路径。显式指定 `1-9` 时
跳过压缩块复用，使用对应压缩级别与通用页面策略；除 1 级外，适合的少色不透明页面还会
使用索引色。需要优先转换速度时可使用 1 级。

OFD 转 PDF 或多页 PNG 时可用 `--parallel-rendering` 并行渲染，最多同时处理 4 页。
PNG 仅在默认渲染后端启用并行，支持目录和 ZIP 输出，大页回退到串行处理。
并行渲染会增加内存占用，批量转换时每个 `--workers` 任务单独计算。

```bash
ofd-converter --format png --page 1 --png-compression-level 1 input.ofd output.png
ofd-converter --format png --parallel-rendering input.ofd pages.zip
ofd-converter --format pdf --parallel-rendering input.ofd output.pdf
```

### 输出到标准输出

```bash
ofd-converter input.ofd - > output.pdf
ofd-converter -format txt input.ofd - > output.txt
ofd-converter -format md input.ofd - > output.md
ofd-converter -format png -page 1 input.ofd - > page1.png
ofd-converter -format png -page 1 --png-compression-level 1 input.ofd - > page1-fast.png
ofd-converter -format tiff input.ofd - > pages.tiff
```

多页 PNG/JPEG 等图像输出时文件名格式为 `page-0001.png` 等；TIFF 输出为单个多页文件。
