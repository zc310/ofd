# gofd 原生共享库

本包供 Rust `gofd`、`gofd-sys`、Python `gofd` 和 C FFI 使用。发行版本、系统、架构及
推荐的 Rust 目标见 `manifest.json`。与同版本 Rust crate 或 Python 包配套使用，
**本包不是命令行工具**。

包内包含 `libofd.so`、`libofd.dylib` 或 `libofd.dll`，以及稳定接口头文件
`ofd.h`、`LICENSE` 和本说明。ZIP 旁的 `.sha256` 文件用于校验下载内容。
Windows 包另附 `libofd.dll.a` 导入库，编译时与 DLL 放在同一链接目录。

## 在 Rust 中使用

先将本包完整解压到独立目录，`OFD_LIB_DIR` 指向包含共享库文件的目录，然后执行
`cargo add gofd`。无需安装 Go 来编译或运行使用预编译库的 Rust 应用。

Linux 示例：

```bash
# 将下载的 ZIP 解压到这个目录；库文件直接位于目录内。
mkdir -p /tmp/ofd/gofd-native
export OFD_LIB_DIR=/tmp/ofd/gofd-native
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
```

macOS 使用 `DYLD_LIBRARY_PATH` 或应用的库加载配置。Windows 使用 GNU 工具链，
将共享库所在目录加入 `PATH`，或在部署时把 DLL 放到程序旁；当前不支持 MSVC。
Windows ARM64 对应 Rust `aarch64-pc-windows-gnullvm`，x86_64 对应
`x86_64-pc-windows-gnu`。

`OFD_LIB_DIR` 是编译时链接目录，部署后仍须让操作系统找到共享库。
共享库包含 Go runtime，按进程生命周期加载，不能在运行期间卸载。
官方 Linux 包在 Ubuntu 24.04、glibc 环境构建，不适用于 musl；
较旧的 Linux 系统可从源码在本机编译。官方 macOS 包要求 macOS 13 或以上。
Windows 使用系统运行库；所用工具链额外需要的 DLL 须随应用部署。

Office、HTML、EML、SVG、XPS 等转换仍需对应的外部工具，字体行为与 Go 引擎一致。

## 在 Python 中使用

先将本包完整解压到独立目录，`OFD_LIB_DIR` 指向包含共享库文件的目录，然后安装
Python 包。发布后的 `gofd` 平台 wheel 已附带共享库，直接 `pip install gofd` 即可；
源码安装可从仓库根目录执行 `pip install bindings/python`。无需安装 Go：

```bash
mkdir -p /tmp/ofd/gofd-native
unzip /path/to/gofd-native-linux-amd64.zip -d /tmp/ofd/gofd-native
export OFD_LIB_DIR=/tmp/ofd/gofd-native
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
```

也可以在代码中调用 `gofd.set_library_path()` 指定库文件或目录。
Python 调用是同步的，`ctypes` 调用期间释放 GIL，可在线程中并发执行。

## 在 C 中使用

包含 `ofd.h` 并链接 `ofd`。所有返回结果，包括失败结果，
均须且只能通过 `ofd_result_free` 释放一次；不能使用宿主分配器释放。
完整布局、超时、取消和所有权约定见头文件。
`ofd_convert`/`ofd_convert_file` 在 PNG/JPEG/WebP/SVG 的 `page=0` 时，
一次解析后返回/保存按页序排列的图片 ZIP（单页文档也如此）；
正页码输出单张图片。Python/Rust 的 `convert_pages` 会解包为图片字节列表，
需配套版本的原生库。

[Rust 接入指南](https://github.com/zc310/ofd/blob/main/bindings/rust/README.md) ·
[Python 接入指南](https://github.com/zc310/ofd/blob/main/bindings/python/README.md) ·
[C ABI 说明](https://github.com/zc310/ofd/blob/main/cmd/ofd-shared/README.md) ·
[运行依赖](https://github.com/zc310/ofd/blob/main/docs/BUILDING.md#运行依赖)
