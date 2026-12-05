# OFD C 共享库

通过 C ABI 提供 OFD 能力，当前复用 `pkg/converter` 提供转换，供 Rust 或其他支持 C FFI 的语言调用。
这是共享库入口，使用状态码返回错误，没有命令行参数和进程退出码约定。

## 构建

预编译库随 [GitHub Release](https://github.com/zc310/ofd/releases) 提供，
文件名为 `gofd-native-<系统>-<架构>.zip`，支持 Linux、macOS、Windows 的
amd64/arm64。ZIP 附同名 `.sha256`，包含共享库、稳定头文件、许可证、使用说明和
版本清单；Windows 另含 GNU/LLVM MinGW 导入库。下载选择见
[发布包指南](../../docs/RELEASE-ASSETS.md#rustc-原生共享库)。

在仓库根目录执行：

```bash
make build-shared SHARED_DIR=/tmp/ofd/shared/lib
# 构建并打包 ZIP 与 SHA-256，默认输出到 /tmp/ofd/dist
make package-shared
```

输出为 `libofd.so`、`libofd.dylib` 或 `libofd.dll`，以及稳定接口头文件
[`ofd.h`](ofd.h)。Make 使用统一 `VERSION` 注入发行版本，强制启用 CGO。
需要 Go 和目标平台的 C 编译器；支持 Linux、macOS、Windows GNU 工具链。
共享库包含 Go runtime，部署时必须与调用方的系统和架构一致，按进程生命周期加载。
`make package-shared` 在与目标相同的本机上检查 ABI、版本和 CSV→PDF 调用后打包，
交叉构建只打包。Windows 包含 `libofd.dll.a`；macOS dylib 使用
`@rpath/libofd.dylib`，不会记录 CI 临时目录。

Rust 接入、示例和运行时库路径设置见 [Rust 转换接口](../../bindings/rust/README.md)；
Python 接入见 [Python 转换接口](../../bindings/python/README.md)，
Node.js 接入见 [Node.js 转换接口](../../bindings/nodejs/README.md)。
默认注册与转换 CLI 相同的导入器；外部工具要求见
[构建指南](../../docs/BUILDING.md#运行依赖)。

## 接口

| 函数 | 用途 |
|---|---|
| `ofd_abi_version()` | 查询独立于发行版本的 ABI 版本 |
| `ofd_capabilities()` | 查询能力位，目前包含 `OFD_CAP_CONVERTER` |
| `ofd_version()` | 返回发行版本的 UTF-8 字节 |
| `ofd_convert(input, len, from, to, options, call)` | 同步内存转换，返回单个二进制结果 |
| `ofd_convert_file(input, output, from, to, options, call)` | 同步文件转换，拒绝覆盖已有输出 |
| `ofd_result_free(result)` | 释放结果中的字节和错误信息 |
| `ofd_cancel_new()` | 创建取消令牌，0 表示失败 |
| `ofd_cancel(token)` | 取消使用此令牌的所有转换 |
| `ofd_cancel_free(token)` | 取消并释放令牌注册项 |

所有字符串均为 UTF-8 且以 NUL 结尾；二进制输入通过长度传递。
调用期间所有指针必须有效；返回前完成转换，不保留调用方指针。
不同调用允许并发执行。`from` 可以为 NULL 或空串，由引擎自动识别；
`to` 必须指定，格式名称及别名沿用 Go 注册表。

`options` 为转换专用配置，`call` 为各业务共用的超时和取消配置。
二者可独立传 NULL 使用默认值；非空时按下例初始化：

```c
#include "ofd.h"

ofd_convert_options options = {
    .struct_size = sizeof(ofd_convert_options),
    .abi_version = OFD_ABI_VERSION,
    .page = 1,
    .dpi = 150
};
ofd_call_options call = {
    .struct_size = sizeof(ofd_call_options),
    .abi_version = OFD_ABI_VERSION,
    .timeout_ms = 30000,
    .cancel_token = 0
};
```

`page` 为 0 表示全部页面。PNG/JPEG/WebP/SVG 及其别名在 `page=0` 时
一次解析后转换全部页面，成功结果为 ZIP（单页文档也如此）；
正页码返回单张图片。TIFF 始终返回单个文件，其他文档格式返回单个文档。
图片 ZIP 的条目按全局页序排列，名称为 `page-000001.png` 等，页码至少六位，
扩展名取格式注册表的首个扩展名（JPEG 使用 `.jpg`），不含目录或元数据条目。
ZIP 使用 Store，不重复压缩图片。输入、ZIP 和宿主复制的图片均需内存。
整次转换共用超时和取消令牌，任意失败都不返回部分 ZIP。
`ofd_convert_file` 使用相同规则，图片未选页时请使用 `.zip` 输出路径；
输出内容不根据输出文件扩展名改变。请部署当前源码构建的配套原生库。
`dpi` 为 0 时默认 96，其他值必须是有限正数；超时为 0 表示不设超时。
结构长度不足或 ABI 版本不匹配返回参数错误。

返回的 `ofd_result` 包含状态、二进制数据、长度和诊断。成功状态为 `OFD_OK`，
文件转换成功时不附带字节。失败时 `data == NULL`、`len == 0`，
`message` 是 NUL 结尾的诊断字符串（内存分配失败时可为 NULL）。
**成功和失败结果均须且只能释放一次**：

```c
ofd_result result = ofd_convert(input, input_len, "ofd", "pdf", NULL, NULL);
if (result.status == OFD_OK) {
    /* 在此使用 result.data 和 result.len，必要时复制到调用方内存。 */
} else {
    /* 使用 result.status 分类，result.message 显示诊断。 */
}
ofd_result_free(result);
```

释放后不得使用结果中的指针；不得直接用 Rust 分配器或宿主的 `free`
释放它们。令牌编号由库管理，不是 Go 指针；释放令牌会取消在途任务，
任务可继续安全收尾。新转换启动期间应保留令牌，取消后不可复位。

文件转换先在内存完成，再使用独占创建写入目标；拒绝已有文件及其链接。
写入失败会清理本次创建的文件。父目录须已存在，文件默认权限为 `0600`
（受平台权限语义影响）。

| 状态码 | 意义 |
|---|---|
| `OFD_OK = 0` | 成功 |
| `OFD_INVALID_ARGUMENT = 1` | 无效选项、缺失格式、路径参数或句柄 |
| `OFD_PROCESSING_FAILED = 2` | 文档解析、业务处理或外部工具失败 |
| `OFD_CANCELLED = 3` | 取消 |
| `OFD_DEADLINE_EXCEEDED = 4` | 超时 |
| `OFD_IO_ERROR = 5` | 文件系统操作失败，包括已有输出 |
| `OFD_INTERNAL_ERROR = 6` | 同步处理中捕获到 Go panic 或结果分配失败 |
| `OFD_UNSUPPORTED = 7` | 不支持的格式或能力 |

## 扩展约定

转换专用导出位于 `converter_export.go`，业务逻辑位于 `convert.go`；
取消令牌和上下文管理位于 `runtime.go`，结果分配、错误分类和版本查询由 `main.go` 共用。
后续业务增加独立导出及选项结构，复用 `ofd_call_options`、`ofd_result` 和释放规则。

同 ABI 版本不得移动已有字段或改变参数含义；选项结构携带 `struct_size`，
当前库接受更长结构并忽略未知尾部。未来增加字段时仍须保留已发布最小长度，
按长度检查新增字段是否存在，并为缺失字段使用默认值。破坏性布局调整须升级 ABI 版本。
能力位只增加、不重新分配，调用方忽略未知位。当前只声明转换能力。

使用与 Rust/Python/Node.js 包配套发行的原生库。ABI 版本检查用于判断布局兼容，
能力查询用于判断已加载库的功能范围；新增导出函数还需要相应版本的原生库，
不能仅凭 ABI 主版本相同就假设旧库含有新符号。

## 验证

```bash
go test -race ./cmd/ofd-shared ./internal/version -count=1
go vet ./cmd/ofd-shared ./internal/version
make test-rust
make check-shared-packaging
```

Go 测试使用内存创建的文档，Rust、Python 与 Node.js 测试通过 CSV 导入产生 OFD，
不需要下载 OFD/PDF fixture。覆盖格式调用链、图片选页、并发、取消、超时、
文件保护、两组选项的 ABI 与长度检查、未知尾部字段及跨语言内存释放。
