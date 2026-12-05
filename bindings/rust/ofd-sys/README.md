# gofd-sys

Go OFD 引擎的原始 C ABI 绑定。一般应用应使用自动管理资源的
[`gofd`](https://crates.io/crates/gofd) 包。

**需要单独准备 `libofd` 原生共享库。** 本 crate 不下载或构建 Go 引擎；
编译时通过 `OFD_LIB_DIR` 指定包含共享库的目录，运行时由系统加载对应库。

可从 [GitHub Releases](https://github.com/zc310/ofd/releases) 下载预编译包：
在与 crate 同版本的 Release 的 **Assets** 中，选择对应系统和架构的
`gofd-native-<系统>-<架构>.zip`，并使用同名 `.zip.sha256` 文件校验。
解压后将 `OFD_LIB_DIR` 指向共享库所在目录，同时配置运行时库加载路径；
使用预编译库无需安装 Go。Windows 包中的 `libofd.dll.a` 导入库须与 DLL 一起保留。

也可在包含 `cmd/ofd-shared` 的配套 OFD 源码仓库根目录构建，Linux 示例：

```bash
make build-shared SHARED_DIR=/tmp/ofd/gofd/lib
export OFD_LIB_DIR=/tmp/ofd/gofd/lib
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
```

共享库必须与应用的系统、架构和发行版匹配，包含 Go runtime，按进程生命周期加载。
Linux 使用 `libofd.so`，macOS 使用 `libofd.dylib`；Windows 当前使用 GNU
工具链与 `libofd.dll`，不支持 MSVC。当前实测平台为 Linux x86_64 GNU。
源码构建需要项目 `go.mod` 指定的 Go 工具链和目标 C 编译器。

crate 内的 `include/ofd.h` 声明布局、状态码、所有权和调用约定。
`OfdCallOptions` 承载通用超时、取消，`OfdConvertOptions` 承载转换参数；
非空选项均须填写 `struct_size` 和 `abi_version`。
`ofd_convert` 和 `ofd_convert_file` 都是同步调用。
`ofd_convert`/`ofd_convert_file` 在 PNG/JPEG/WebP/SVG 的 `page=0` 时返回/保存
按全局页序排列的图片 ZIP（单页文档也如此），正页码输出单张图片。
请使用配套原生库；结构布局与 ABI 版本保持不变。
所有返回结果，包括失败结果，均须且只能使用 `ofd_result_free` 释放一次，
不可交给 Rust 分配器。不要跨 ABI 传递或保留 Go 指针。

docs.rs 构建时跳过原生链接探测，仅生成接口文档。

[完整接入指南](https://github.com/zc310/ofd/blob/main/bindings/rust/README.md) ·
[C ABI 说明](https://github.com/zc310/ofd/blob/main/cmd/ofd-shared/README.md) ·
[API 文档](https://docs.rs/gofd-sys)
