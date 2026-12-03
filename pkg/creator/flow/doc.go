// Package flow 提供流式创作：按顺序添加内容，自动断行分页并生成标准 OFD。
//
// # 创建流程
//
// 使用 [New] 创建 [Document]，再调用 AddParagraph、AddHeading、AddTable 等方法
// 顺序添加内容。需要富文本、内容 ID 或分页控制时，可直接向 [Document.Blocks]
// 追加 [Block]；Kind 使用 [KindParagraph]、[KindHeading] 等常量，
// 留空表示正文段落，Text 与 Runs 互斥。
//
// 页面、主题和字体通过 [Options] 配置。定制普通文档时，先取得 [DefaultOptions]
// 再修改所需字段，最后传给 New；传入的选项不会与默认选项逐字段合并。
// [MaterialTheme]、[Material2Theme]、[Material3Theme]、[Fluent2Theme]、
// [CarbonTheme] 和 [Bootstrap5Theme] 提供印刷样式预设；
// [GBT9704Options] 提供 GB/T 9704—2012 常规公文基础版式。
//
// # 单位与字体
//
// 页面、缩进、段间距和图表尺寸使用毫米，TextStyle.Size 使用磅，行高使用倍率。
// [Fixed.Items] 中原始 creator 图元的长度与字号均使用毫米。
// [TextStyle] 的零数值默认继承上层样式，需要显式清除间距或缩进时使用 Set。
//
// 默认嵌入 Go 字体，中文需显式注册覆盖所用字符的实际字体，并配置主题或回退字体。
// 字体资源名用于文档内引用，不会按名称自动加载系统字体。
// 格式导入可显式启用 [Options.AllowLogicalFonts]，由阅读端匹配逻辑字体；
// 该模式的度量依赖运行环境，不保证跨环境版面一致。
//
// # 排版与写出
//
// [Document.Build] 返回已完成分页的固定版式模型，不修改创作输入。
// 目录、页码引用和跳转位置在排版过程中确定；预览和保存应复用同一份返回模型，
// 保存时调用 creator.CreateWithOptions。[Document.Write] 是排版后直接写出的便捷入口，
// 每次调用都会重新 Build。两者均要求非空 context.Context，取消错误可用 errors.Is 识别。
//
// 排版会在内存中生成整份文档的页面，不按页增量输出。
// 缺字、无效引用或无法容纳的内容会返回错误，块内容错误通常带有 blocks[n] 位置。
// 当前支持水平排列的中文、英文、合并表格、图片图注、列表、标题大纲与页底脚注；
// 复杂文字塑形、双向文字和浮动环绕暂不支持。
// 如需继续编辑，应保留 Document 或原始流式清单；OFD 保存的是最终固定页面。
package flow
