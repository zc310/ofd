# 更新日志

本文件只记录已发布接口的破坏性变更，包括 Go API、CLI 退出码、错误处理和输出契约，
每项说明升级时需要调整的内容。未发布周期内新增接口的调整不单独记录。

功能与用法见各组件的 `README.md`，完整历史见 `git log`。

## 未发布

## 已发布

### v0.3.3

- **流式排版与报告选项的位置字面量不再兼容**：按位置初始化 `flow.Options`、`flow.Table`、
  `flow.TextStyle`、`report.Options` 或 `report.TableOptions` 的代码需改用字段名。
  例如，将 `report.Options{"material"}` 改为 `report.Options{Theme: "material"}`。

- **`report.Builder.Document.Blocks` 不再预插入自动换行符**：依赖换行符判断实际行位置的代码
  需改为读取 `Build` 返回的分页结果。

- **`report.Builder.Table` 收紧选项校验**：传入多组 `TableOptions` 或
  `ColumnAlign` 长于表头时，`Build` 将返回错误。请合并为一组选项并移除多余列的对齐设置。

- **Go 代码块默认不再高亮**：需要原有高亮时，流式创作将
  `flow.Options.Highlighter` 设置为 `chroma.New()`；直接 Markdown 导入先取得
  `markdown.DefaultOptions()`，再设置其 `Highlighter`；通过 `converter.Convert`
  导入 Markdown 时传入 `converter.WithCodeHighlighter(chroma.New())`，高亮包路径为
  `github.com/zc310/ofd/pkg/creator/highlight/chroma`。
  CLI 默认行为不变。

### v0.3.2

- **移除实验性 Wails 阅读器**：不再提供 `ofd-viewer-wails` 及其构建目标和发行包；
  原先使用该阅读器的用户可改用 Gio 版 `ofd-viewer`，界面和功能可能不同。

### v0.3.1

- **OFD 转 PDF 日期语义调整**：`converter.PDF`、`reader.RenderPDF` 和相应 CLI
  不再将转换时刻写入 PDF 创建日期。输出页来自单个文档体时沿用其创建和修改日期；
  源日期缺失或输出页来自多个文档体时省略相应日期。需要转换时刻的调用方请单独记录。
- **`spec.DateTime` 的构造方式**：日期模型新增了 XML 时区声明状态；直接构造时请使用
  `spec.DateTime{Time: t}`，替换不带字段名的结构体字面量。

### v0.2.9

- **并行渲染选项更名**：Go 调用方请将 `converter.PDFParallel` 替换为
  `converter.ParallelRendering`；参数及行为不变。

- **OFD 转 PDF 默认不再嵌入外部回退字体**：OFD 内嵌字体仍会嵌入，系统或注册的
  回退字体改为引用 OFD 声明的字体，阅读器可查找或替换。需要沿用原字体嵌入方式时，CLI 设置
  `--pdf-embed-external-fonts`，Go 转换接口传入 `converter.PDFEmbedExternalFonts(true)`；
  `reader.RenderPDF` 使用 `RenderOptions{PDFEmbedExternalFonts: true}`。

### v0.2.8

- **`ofd-creator merge` 按输出格式合并**：默认 `--format auto` 遇到 `.pdf` 输出路径
  现在生成 PDF。此前若把 OFD 内容写入 `.pdf` 路径，请改用 `.ofd` 后缀或显式
  指定 `--format ofd`；纯 OFD 输入并输出 OFD 的默认打包方式不变。

### v0.2.5

- **调整 `compare.DocumentPair` 的选项参数**：最后一个参数由进度回调改为
  `*compare.DocumentPairOptions`，原回调请移入 `OnProgress`，例如
  `&compare.DocumentPairOptions{OnProgress: progress}`；传 `nil` 仍使用默认设置。
  跨格式报告的 `pdf` 现在也保存实际 PDF 后端及比较条件，判断是否跨格式请读取
  `cross_format`，不要通过 `pdf` 是否为空推断。

- **PDF 比较报告不再包含 `pdfinfo` 工具版本**：文档检查改用 pdfcpu；
  读取 JSON 报告中 `environment.tools.pdfinfo` 或 `pdf.tools.pdfinfo` 的调用方应移除该字段依赖。
  默认文字和视觉比较仍分别使用 `pdftotext` 与 `pdftoppm`。

### v0.2.4

- **精简文档比较 API 命名**：将 `compare.CompareFiles` 改名为 `compare.Files`。
  Go 调用方请更新函数调用及函数值引用；参数、返回值和比较行为不变。

### v0.2.3

- **移除 OpenJPEG JPX 解码后端**：移除 `converter.PDFJPXBackend`、
  `PDFJPXBackendGo`、`PDFJPXBackendOpenJPEG` 和 `PDFImportOptions.JPXBackend`；
  Go 调用方请删除该字段，CLI 请移除 `--pdf-jpx-backend`，构建时移除 `-tags openjpeg`。
  JPX 统一由纯 Go 的 seehuhn 解码，普通 JPX 忽略 PDF `Decode` 数组；
  原先显式选择 OpenJPEG 并依赖其应用 `Decode` 的文档，显示结果可能变化。

- **调整 PNG 默认压缩级别**：移除 `converter.DefaultPNGCompressionLevel`；
  引用该常量的调用方请改用 `converter.PNGCompressionLevel(7)` 保留原有压缩级别，
  或使用 `converter.PNGCompressionLevel(0)` 采用编码器默认值。
  CLI 如需保留原有压缩级别，请设置 `--png-compression-level 7`。

- **移除实验性 pdfcpu PDF 写入后端**：从源码构建时请移除 `-tags pdfcpu`；
  PDF 导出统一使用默认 canvas 写入器。PDF 导入及其 pdfcpu 依赖不受影响。

### v0.2.2

- **最低 Go 版本升至 1.27**：从源码构建或将本项目作为 Go 模块依赖时，需将本地与 CI
  工具链升级到 Go 1.27 或更高版本；使用预编译发行包无需安装 Go。

- **图片图注创作统一到 flow**：移除 `creator.Figure`、`creator.CaptionStyle` 及固定页清单
  `items[].type: figure` 和专属字段。普通图片图注改用 `flow.Image`／`flow.blocks[].image`，
  旧 `ImageWidth/ImageHeight` 改为 `Width/Height`，为保留旧默认等比适配须显式设置
  `Fit: "contain"`，为保留旧默认左对齐须显式设置 `Align: "left"`；
  位置改由流式版心、缩进和对齐确定，比例宽度先换算为毫米。
  图注样式使用 `Options.Theme.Caption`，字号改用磅；逐图定制、资源引用及复杂图片外观
  使用 `flow.Fixed` 内的 `creator.Image` 和 `creator.Text`，底层图片 API 保留。

- **表格创作统一到 flow**：移除 `creator.Table`、`TableRow`、`TableCell`、`TableStyle`、
  `TextRun`、`TableHeight` 及固定页清单 `items[].type: table`；改用 `pkg/creator/flow`
  的 `Table`／`TableCell` 与 `flow.blocks[].table`。单元格 `Value/value` 改为 `Text/text`，
  字号从毫米换算为磅，旧表格样式改用文字样式、单元格外观和列设置；位置、行高与续表题
  按流式版心和主题重新配置，不再手工分页。Markdown 单元格保留 `format: markdown`，
  链接使用行内片段的 `Href/Target`，不再接受任意单元格动作。

- **桌面阅读器改为 Gio 实现**：`ofd-viewer` 的界面、快捷键、设置和导出行为可能与原 Fyne 版不同；
  原有 Fyne 偏好不会自动迁移。Gio 版功能及平台限制见 `cmd/ofd-viewer/README.md`。

- **OFD 图片输出尺寸取整调整**：页面宽高换算像素时由四舍五入改为向上取整，
  部分 PNG、JPEG 等栅格输出的宽或高会增加 1 像素；依赖固定尺寸的调用方需调整预期。

### v0.2.1

- **移除 ftgg 栅格后端**：`ofd-converter --raster-backend ftgg` 和
  `converter.RasterBackend("ftgg")` 不再可用；请移除该选项或改用默认的 `canvas`。

- **清单导出独立保留标引 TypeID**：`ofd-creator export/export-all` 不再把
  `CustomTag@TypeID` 转写成 `name_space`，而是输出 `type_id`；同时存在两个属性时分别保留。
  读取导出清单的程序需支持 `resources.custom_tags[].type_id`，不能再仅依赖 `name_space`
  判断标引业务类型。历史已导出清单不会自动恢复丢失的 TypeID。

### v0.2.0

- **可选布尔类型更名**：`spec.OptionalBool` 和 `spec.NewOptionalBool` 分别更名为
  `spec.Bool` 和 `spec.NewBool`；调用方需替换类型和构造函数引用。
  未设置、显式 true/false 及 XML/JSON 编解码行为不变。

### v0.1.9

- **Markdown 导入改用 flow 排版**：默认主题、分页、公文装饰和图片对齐改为 flow 的行为；
  公文版头、落款或版记启用基础公文版式，机关标志默认由 56pt 改为 32pt。
  宽表格改为自动列宽与换行，不再自动旋转，超长代码行改为自动折行；超宽不可断正文、超高图片及
  无法容纳的公文要素现在报错，而非溢出或缩放。依赖旧页数、坐标或自动缩放的调用方
  需调整输入、字号和尺寸；直接入口可传入完整 `flow.Options`。默认逻辑字体契约不变。
  `Convert`/`ConvertFile` 增加可变参数；将它们赋给固定签名函数变量的调用方需使用包装闭包。

- **字体使用页统计支持取消**：`reader.Reader.FontUsage` 和 `FontUsageAll` 新增首个
  `context.Context` 参数；调用方应传入请求上下文，不需要取消时可传 `context.Background()`。
  取消时不返回部分统计结果。

- **阅读器结果 JSON 字段名调整**：直接序列化 `pkg/reader` 的页面、文档信息、权限、
  字体声明及使用统计、资源统计、附件及多媒体资源清单、注解、图层、页面链接、大纲、显示偏好、文字和搜索结果时，字段名由 Go 导出名改为
  JSON tag 指定的网页字段名（例如 `PrintScreen` 改为 `print_screen`）。依赖旧 JSON
  字段名的调用方需同步调整；Go 字段名和方法不变。

- **收敛 PDF 直接导入接口**：`pkg/converter/import/pdf` 移除 `ConvertWithOptions` 和
  `ConvertFileWithOptions`，统一为 `Convert(ctx, input, writer, options)` 与
  `ConvertFile(ctx, pdfPath, ofdPath, options)`。原独立口令参数改为 `Options.Password`；
  预算等配置放入 `Options.PDFImportOptions`（类型为 `converter.PDFImportOptions`）。
  零配置传 `pdf.Options{}`；通用 `converter.Convert` 的选项用法不变。

- **收敛转换入口**：移除参数依赖 `internal/render` 的 `EncodeDocuments`、
  `PDFDocuments`、`HTMLDocuments`、`DOCXDocuments`、`ImageDocument/ImageDocuments`，
  以及参数依赖 `internal/parser` 的 `TextDocument/TextDocuments`、
  `MarkdownDocument/MarkdownDocuments`。调用方改用 `Encode`、`PDF`、`HTML`、`DOCX`、
  `Image`、`Text`、`Markdown`；外部项目传入 OFD 路径、
  字节或 `io.Reader`。仓库内的已解析文档可直接传给同一入口，转换借用而不关闭它们。
  图像输出应显式提供 `Writer` 或 `ImageWriter`，不能依赖旧专用入口的无输出静默成功。

- **HTML 文字层及比较快照保留文字加载错误**：模板等文字来源加载失败时不再静默
  输出不完整文字。调用方应处理转换/比较错误，不能把失败结果当作完整文字快照。

- **移除 EPS 与 TeX/PGF 导出**：不再注册 `eps`、`tex` 编码器，移除 Go API
  `converter.EPS()`、`converter.TeX()` 及阅读器对应导出选项。CLI 的这两个输出格式
  现在按不支持的格式拒绝；调用方请改用 SVG 或 PDF。

- **模型级拼页与清单导出默认执行权限**：`merge.Pages` 通过 `PageOptions.PermissionPolicy`
  检查全部输入文档体的Export和有效期（选页仍携带全部文档级资源），清单导出通过对应Options
  检查目标文档体，批量导出预检全部文档体并在目录发布前复查。拒绝发生在用户回调及内容写出
  前；处理中到期须丢弃部分资源/产物。creator的merge --pages/--compose、export/export-all
  权限拒绝退出4；授权Go诊断程序可显式选择IgnoreDeclarations。

- **ZIP级合并与拆分默认执行导出权限**：`merge.Files/Bytes/Sources/Marshal` 在输出前检查
  全部输入文档体的 `Export` 及有效期；`split.Session.Write` 只检查当前分卷来源文档体，
  同时覆盖页面和完整文档体分卷。流式处理中到期会返回拒绝，已写出的部分结果必须丢弃。
  获明确授权的Go调用方可在对应Options.PermissionPolicy中显式设置IgnoreDeclarations；
  CLI拒绝归入处理失败（退出4）。

- **编辑、签名及转换默认执行权限声明**：`replace.Files/Paths` 和 `sign.Remove` 检查全部
  原始文档体的 `Edit` 及有效期，`sign.Sign` 检查 `Signature`，水印操作独立检查 `Watermark`。
  converter 的 OFD 导出（包括已解析文档入口）按实际选页检查 `Export` 及有效期，拒绝可由
  `errors.Is(err, permission.ErrDenied)` 识别。获明确授权的 Go 诊断流程可设置各入口的
  `PermissionPolicy`（converter 使用 `WithPermissionPolicy`）为 `IgnoreDeclarations`。
  水印旧 `SkipPermissionsCheck` / CLI `--skip-permissions-check` 只跳过水印布尔声明，
  不再代表全部权限豁免；物理签署若无法读取加密权限声明，须由 Go 调用方明确授权忽略。

- **阅读器默认执行访问有效期**：`reader.Open` 拒绝未生效、已过期以及空/倒置的
  `ValidPeriod`；已打开Reader的预览、文字/搜索、元数据/资源缓存和版本切换也重新检查
  有效期，批量渲染逐页复查。调用方需处理可由 `errors.Is(err, reader.ErrPermissionDenied)`
  识别的拒绝；获明确授权的Go诊断/修复流程可在 `OpenOptions.PermissionPolicy` 设置
  `permission.IgnoreDeclarations`，WASM不开放此绕过。已交付的内容无法撤回。

- **注解清单不再忽略解析错误**：`Reader.Annotations()` 和 WASM `ofd.annotations()` 遇到
  注解文件读取或解析失败时返回错误，不再把损坏注解当作缺失。调用方应处理失败，
  不应把错误结果展示为“没有注解”；需要仅加载目标页时使用 `AnnotationsForPage`。

### v0.1.8

- **阅读器 API 调整导入路径**：将 `github.com/zc310/ofd/pkg/webreader` 改为
  `github.com/zc310/ofd/pkg/reader`，包名从 `webreader` 改为 `reader`。调用方需更新
  import 路径及包标识符。

- **阅读器渲染接口改为 writer 与逐页消费回调**：`reader.Reader.RenderPage` 改为
  `RenderPage(ctx context.Context, output io.Writer, index int, options RenderOptions) error`；
  `RenderPageWithReport` 同样接收 output writer；`RenderPDF` 接收 writer 并取代原
  `RenderPDFTo`；`RenderPages` 改为逐页调用
  `RenderPageConsumer(ctx context.Context, position, pageIndex int, data []byte) error`，不再返回
  `[][]byte`，且移除 Reader API 的64页批量上限。
  多页回调中的页面字节只在回调期间有效，需保留时必须复制；回调在 Reader 读锁内执行，
  不得重入同一 Reader。调用方需传入上下文及对应 writer 或消费回调；取消返回原始
  `ctx.Err()`，失败时 writer 可能含部分数据，且多页回调已经消费的数据不会回滚。

### v0.1.7

- **阅读器打开入口统一为 Open**：将 `webreader.OpenWithOptions(data, options)` 和
  `webreader.OpenInput(input, options)` 改为 `webreader.Open(input, options)`。
  省略选项时使用 `webreader.Open(input)`；输入支持 OFD 字节、文件路径、`io.Reader`
  和已完全解锁的 `crypt.View`。原有 `Open(data)` 调用方式继续可用。

- **创建编辑与长期保存包调整导入路径**：将 `github.com/zc310/ofd/pkg/merge`、
  `pkg/replace`、`pkg/watermark` 分别迁入 `pkg/creator/merge`、`pkg/creator/replace`、
  `pkg/creator/watermark`，将 `pkg/preserve` 迁入 `pkg/archive/preserve`。
  调用方需更新 import；包名、导出 API 和 CLI 命令保持一致，旧路径不再提供入口。

- **模型选页明确限制文档类型和表达式规模**：`merge.Pages` 和 `ofd-creator merge --pages`
  保留输入的 `DocType`，不同类型输入现在返回错误。需要混合处理时先分别生成并校验
  相同类型文档，或用 ZIP 级多文档打包；`ParsePages/ParsePageSelection` 的单段页码列表
  最多展开 100000 项，超过时应缩小范围或分批处理。

- **PDF 导入默认保存原始字体**：PDF→OFD 默认将解码后的原始内嵌字体程序写入包内。
  需要保持此前保存修复结果的行为时，CLI 添加 `--pdf-save-repaired-fonts`，Go API 设置
  `converter.PDFImportOptions{SaveRepairedFonts: true}`；同样适用于经 PDF 的 Office/HTML 等导入。
  转换中的字形映射和度量仍使用修复后的数据。

- **创建器默认资源文件名改用短编号**：自动生成的字体、图片、媒体、颜色配置、封面、
  附件、标签和扩展文件不再使用完整内容摘要命名。读取资源的程序应按 XML 中的路径引用
  定位文件；支持显式文件名的资源可通过对应字段固定路径。字体名称和附件显示名称保留。

- **图片边框线宽改为可选值**：`creator.ImageBorder.LineWidth` 从 `float64` 改为
  `*float64`。调用方将 `LineWidth: 0.5` 改为先声明 `width := 0.5`，再设置
  `LineWidth: &width`；`nil` 沿用标准默认值 0.353mm，指向 `0` 明确关闭边框。
  JSON/YAML 的 `border.line_width: 0` 也会写出零线宽，不再被当作省略。

### v0.1.6

- **阅读器内容操作开始执行文档权限**：`webreader.Reader.Text()`、`RenderPDF/RenderPDFTo()`、
  `AttachmentData()` 在 `Permissions/Export=false` 时返回可用 `errors.Is` 判断的
  `webreader.ErrPermissionDenied`；混合选页导出在输出前整体检查。WASM 的文字、附件、
  资源下载及流式导出对应返回 `permission_denied`，调用方需处理同步错误或 Promise 拒绝。
  保存图片、准备打印时应分别设置 `RenderOptions.Purpose`（JS 为 `purpose`）为
  `export` / `print`；文档内媒体播放需向 `ofd.mediaData` 传第四个参数 `'preview'`。
  默认图片渲染仍用于页面预览，详见 [文档权限](cmd/ofd-wasm/web/README.md#文档权限)。
  受限页面的搜索结果 `Text` 仅包含查询词，`Start/End` 相对该词，命中坐标仍保留；
  调用方应使用坐标定位，不再依赖受限页面的完整上下文。

- **校验器 PDF 报告 API 移至报告子包**：`validator.RenderPDF` 和 `validator.PDFOptions`
  移至 `pkg/validator/report`，改用
  `report.RenderPDF(ctx, writer, result, report.Options{Font: fontPath})`。
  OFD/PDF 统一使用 flow 排版，PDF 由 OFD 转换；调用方需要更新导入路径并传入上下文。

- **阅读器搜索 API 改用上下文、选项和报告**：`webreader.Reader.Search` 从
  `Search(query string) ([]SearchResult, error)` 改为
  `Search(ctx context.Context, query string, options SearchOptions) (SearchReport, error)`。
  调用方需传入上下文及 `webreader.SearchOptions{}`，并从 `report.Results` 取得命中列表。
  `MaxPages`、`MaxResults` 为 `0` 时不限制；设置上限后需检查 `report.Truncated` 和
  `report.Scanned`，不能将截断结果当作完整搜索结果。取消或超时返回原始 `ctx.Err()`。

- **WASM 搜索改为异步报告**：`ofd.search(query, requestID?)` 现在返回 Promise，解析值从
  命中数组改为 `{results, scanned, truncated}`；Worker 的 `search` 响应也采用该报告结构。
  直接调用方需使用 `await`，从 `report.results` 读取命中并处理 Promise 拒绝。
  单次搜索最多扫描 `2000` 页、返回 `5000` 个命中，需通过 `truncated` 判断结果是否完整；
  提供请求 ID 时可通过 `ofd.cancelRender(requestID)` 取消搜索。

- **阅读器读取失败不再作为空结果返回**：文字、搜索、链接和页面动作、字体及媒体资源查询、
  统计和 PDF 链接导出会传播页面、模板、注释或资源读取错误。调用方需处理返回错误，
  不再依赖空列表或缺项来判断读取失败；PDF 导出失败后应丢弃部分输出。

- **移除 TinySkia 栅格后端**：`ofd-converter --raster-backend tinyskia` 和
  `converter.RasterBackend("tinyskia")` 不再可用。请改用 `canvas`（默认）或 `ftgg`；
  删除该参数可恢复默认 Canvas 渲染。

- **Markdown 独立转换入口增加上下文参数**：`pkg/converter/import/markdown` 的
  `Convert` 改为 `Convert(ctx context.Context, input any, output io.Writer) error`，
  `ConvertFile` 改为 `ConvertFile(ctx context.Context, mdPath, ofdPath string) error`。
  调用方需在首参传入上下文；不需要取消控制时可用 `context.Background()`。

- **转换失败与取消错误**：Text、Markdown、DOCX 遇到损坏或缺失的页面时返回包含页码
  的错误，原先依赖空结果判定读取失败的调用方应处理返回错误。Office、HTML 的取消与
  超时返回标准上下文错误，依赖错误文案的调用方应改用 `errors.Is` 判断
  `context.Canceled` 或 `context.DeadlineExceeded`。

- **WASM 页面渲染改为异步**：直接调用 `ofd.renderPage`、`ofd.renderPages` 和单页
  `ofd.renderStream` 时，调用方需使用 `await` 获取结果，并处理渲染失败时的 Promise
  拒绝。Worker 协议保持原有结果格式，已运行的页面请求也会在渲染阶段边界响应取消。
  内部取消控制接口统一为 `ofd.cancelRender(requestID)`，替代 `cancelStream`。

- **签署 API 增加上下文参数**：`sign.Sign` 改为
  `Sign(ctx context.Context, input any, output io.Writer, options Options) error`。
  调用方需在首个参数传入上下文；不需要取消控制时可用 `context.Background()`。
  外部签名进程现在随上下文取消，调用方可用 `errors.Is` 判断取消或超时错误。

- **加密输入的错误与报告**：具有根目录解密入口的 OFD 在解析/转换/验签或引用闭包分析时
  返回可用 `errors.Is(err, crypt.ErrLocked)` 判断的错误，不再将占位明文当成原文处理。
  analyzer 对可见加密元数据返回 `partial` 报告及该错误；validator 对未解锁内容报告
  `incomplete`，没有其他错误时总状态为 `partial`，CLI 退出 `1`。依赖旧解析错误文本、
  `invalid/failed` 状态或成功处理占位内容的调用方需改用锁定诊断，详见
  [`pkg/crypt`](pkg/crypt/README.md)。

### v0.1.5

- **缩略图输出约束**：`ofd-thumbnailer` 的长边像素限定为 `1` 到 `4096`，输出始终为
  PNG 编码。原先传入更大尺寸的脚本需降低尺寸；使用 `.jpg` 等输出文件名的脚本需
  按 PNG 内容调整文件名及后续处理。OFD 页面尺寸或比例无法在像素预算内渲染时返回失败。

- **回退字体注册额度**：canvas 后端的全局回退字体注册最多保留 64 个字体族，
  各样式当前源数据合计最多 256 MiB。`webreader.RegisterFallbackFont`、WASM
  `ofd.addFallbackFont` 等入口超限时返回错误，已有注册继续可用；长会话按需调用
  `webreader.UnregisterFallbackFont` 注销不再使用的字体，仍被文档持有时等最后一个
  引用释放后归还额度。OFD 内嵌字体不受此注册额度限制。
  WASM `ofd.removeFallbackFont` 现在也注销全局来源以归还额度，重新启用需再次提供字体数据。

- **创建器验签报告文本**：`--verify-signatures` 将「摘要有效」改为「摘要匹配」，
  将「密码学签名有效」改为「两层密码学签名通过」，并追加完整验签状态及失败或
  未完成原因。解析标准错误文本的脚本需调整匹配规则；业务接受签章应使用
  [`sign.Verify`](pkg/sign/README.md#完整验证) 的 `Result.FullyValid()`。

- **创建器移除 TOML**：`ofd-creator` 的输入、`export` 和 `export-all` 仅支持 JSON、
  YAML，`--format toml` 及自动识别的 `.toml` 清单路径会返回参数错误（退出码 `2`）。
  原有 TOML 清单需转换为 YAML 或 JSON；渐变示例已改为
  [`gradients.yaml`](cmd/ofd-creator/examples/gradients.yaml)。导出时未指定格式且输出文件
  使用其他扩展名也会报错；请使用 `.json`、`.yaml`、`.yml` 或显式指定格式。

- **转换命令退出码**：`ofd-converter` 的参数、输入路径、输出格式及取值范围错误
  从退出码 `1` 改为 `2`。依赖退出码的脚本需区分参数错误与转换失败；单个文件
  转换失败仍为 `1`，用户取消为 `130`。详见
  [CLI 说明](cmd/ofd-converter/README.md)。

- **发票错误与 JSON 输出**：`invoice.Extract` 对“有附件但不是发票”的文档改为返回
  `ErrNotInvoice`，不再返回空壳 `Invoice`。调用方需用 `errors.Is` 区分
  `ErrNotInvoice` 与表示缺少附件的 `ErrNoAttachment`。
  `ofd-invoice` 的单输入 JSON 输出仍为 `Invoice`；多个输入或启用 `--skip-broken`、
  `--dedup` 时改为 `{items, skipped, summary}`。详见
  [发票工具说明](cmd/ofd-invoice/README.md)。

- **PDF 导入资源限制**：PDF 导入默认启用输入大小、页数、对象数、解压数据、图片、
  字体、输出图元及处理量预算，超过限制会返回错误。需要处理更大文档时，通过
  `converter.WithPDFImportOptions`、PDF 包的 `ConvertWithOptions` 或 CLI 对应选项
  调整；当前默认值与配置方式见 [PDF 支持说明](docs/PDF-SUPPORT.md)。

- **XML 写入前缀**：`pkg/creator` 自建元素、`pkg/creator/merge` 生成的主入口和重写的签名、资源 XML，
  以及 `pkg/archive/preserve` 重写的 XML 中，OFD 元素统一输出 `ofd:` 前缀，并声明
  `xmlns:ofd="http://www.ofdspec.org/2016"`。按 XML 字节或标签前缀匹配的调用方
  需调整，建议按命名空间 URI 与本地名匹配。扩展 `DataXML` 和直接提供的资源 XML
  保留原有前缀与命名空间。

- **多版本文件路径**：`pkg/creator` 生成的版本 `BaseLoc`、文件清单和 `DocRoot`
  改为包内绝对路径，例如 `/Doc_0/Document.xml`。读取这些字段的调用方需支持
  从包根目录解析；校验器现在也会检查版本入口和文件引用，旧产物可能新增缺失引用
  错误。详见 [签名与版本说明](pkg/creator/README.md#签名与版本)。

### v0.1.4

- **转换 API 增加上下文**：`pkg/converter` 的转换入口增加首个参数
  `context.Context`，涉及 `Convert`、`Encode`、`EncodeDocuments`，以及各格式的
  `PDF`、`Text`、`Markdown`、`HTML`、`Image` 和对应的 `*Document(s)` 变体。
  原有调用需补入上下文，例如：

  ```go
  // 之前
  converter.Convert("ofd", "pdf", input, output, opts...)
  // v0.1.4 起
  converter.Convert(context.Background(), "ofd", "pdf", input, output, opts...)
  ```

- **PDF 导入 API 增加上下文和口令**：`pkg/converter/import/pdf` 的 `Convert`、
  `ConvertFile` 增加首个参数 `context.Context` 和末位参数 `password string`。
  不需要取消或口令时分别传 `context.Background()` 和 `""`：

  ```go
  // 之前
  pdf.Convert(input, output)
  pdf.ConvertFile(pdfPath, ofdPath)
  // v0.1.4 起
  pdf.Convert(context.Background(), input, output, "")
  pdf.ConvertFile(context.Background(), pdfPath, ofdPath, "")
  ```

- **取消退出码**：`ofd-converter` 在用户按 `Ctrl-C` 时以 `130` 退出，原为 `0` 或 `1`。
  脚本需将 `130` 识别为用户取消。
