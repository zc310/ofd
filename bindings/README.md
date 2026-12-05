# 语言绑定

本目录提供 Go OFD 引擎的跨语言接口，共用 `cmd/ofd-shared` 的 C ABI、
`libofd` 共享库和 `gofd-native-*.zip` 原生包。

| 绑定 | 入口 | 原生库 |
|---|---|---|
| Rust | [`rust/`](rust/README.md)（`gofd`、`gofd-sys`） | 需自行下载并设置 `OFD_LIB_DIR` |
| Python | [`python/`](python/README.md)（`gofd`） | PyPI wheel 自动附带；源码安装需设置 `OFD_LIB_DIR` 或 `set_library_path()` |
| Node.js | [`nodejs/`](nodejs/README.md)（`gofd`） | npm 平台依赖自动附带；也可设置 `OFD_LIB_DIR` 或 `setLibraryPath()` |
| C | [`cmd/ofd-shared/`](../cmd/ofd-shared/README.md) | 直接链接共享库 |

各绑定的选项结构、状态码、超时和取消语义保持一致，详见
[C 接口说明](../cmd/ofd-shared/README.md)。包装层只负责加载库、复制结果和
把状态码映射为语言习惯的错误类型，不改变转换行为。
Python 的 `gofd.convert_pages` 与 Rust 的 `gofd::converter::convert_pages`
一次调用转换全部页面为 PNG/JPEG/WebP/SVG，返回按页序排列的图片字节列表；
共用 `ofd_convert`，未选页的图片结果为 ZIP，由包装层解包。
`convert`/`convert_file` 也可直接取得/保存此 ZIP，正页码仍输出单张图片。
Node.js 对应接口为异步的 `converter.convert`、`convertFile` 和 `convertPages`，
使用 `Buffer` / `Buffer[]`，支持 TypeScript、ESM、CommonJS 和 `AbortSignal`。
