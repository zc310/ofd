# gofd

通过 Go OFD 引擎转换文档的安全 Rust 接口。支持内存和文件转换、页码、DPI、
超时和跨线程取消，自动释放跨语言结果。

```bash
cargo add gofd
```

**本包依赖原生 `libofd` 共享库。** 安装 crate 不会自动下载或编译 Go 引擎。
构建 Rust 应用前，须准备同版本、同系统及同架构的共享库，并设置 `OFD_LIB_DIR`。
运行时也须让系统找到该共享库。

## 准备原生库

可从 [GitHub Releases](https://github.com/zc310/ofd/releases) 下载预编译包：
在与 crate 同版本的 Release 的 **Assets** 中，选择对应系统和架构的
`gofd-native-<系统>-<架构>.zip`，并使用同名 `.zip.sha256` 文件校验。
解压后将 `OFD_LIB_DIR` 指向共享库所在目录，同时配置运行时库加载路径；
使用预编译库无需安装 Go。Windows 包中的 `libofd.dll.a` 导入库须与 DLL 一起保留。

也可使用包含 `cmd/ofd-shared` 的配套 OFD 源码，在仓库根目录执行以下 Linux 示例：

```bash
make build-shared SHARED_DIR=/tmp/ofd/gofd/lib
export OFD_LIB_DIR=/tmp/ofd/gofd/lib
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export CARGO_TARGET_DIR=/tmp/ofd/gofd/target
```

源码构建需要项目 `go.mod` 指定的 Go 工具链及 C 编译器。
预先准备好共享库后，Rust 应用编译和运行无需安装 Go。
Linux 使用 `libofd.so`；macOS 使用 `libofd.dylib` 和相应库加载路径；
Windows 当前使用 GNU 工具链，将 `libofd.dll` 放到程序旁或加入 `PATH`，暂不支持 MSVC。
当前跨语言测试在 Linux x86_64 GNU 环境验证，其他平台仍需实际验证。
共享库包含 Go runtime，按进程生命周期加载，不能在运行期间卸载。

## 内存转换

```rust
use gofd::{
    converter::{convert, ConvertOptions},
    CallOptions,
};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let options = ConvertOptions::default();
    let call = CallOptions::default();
    let input = std::fs::read("input.ofd")?;
    let pdf = convert(&input, "ofd", "pdf", &options, &call)?;
    assert!(pdf.starts_with(b"%PDF-"));
    Ok(())
}
```

也可使用 `converter::convert_file` 写入新文件。输出已存在时返回错误，
不会覆盖输入或已有文件。默认处理全部页面、96 DPI；PNG/JPEG/WebP/SVG
在 `page=0` 时返回/保存图片 ZIP（单页文档也如此），
通过 `ConvertOptions::default().with_page(1)` 选页后输出单张图片。
TIFF 支持单文件多页输出；输出 ZIP 时使用 `.zip` 文件名。
文件路径使用 UTF-8，父目录须已存在，文件转换结果暂存在内存中。

全部页面图片使用 `converter::convert_pages`：

```rust
use gofd::{converter::{convert_pages, ConvertOptions}, CallOptions};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let input = std::fs::read("input.ofd")?;
    let pages = convert_pages(&input, "ofd", "png",
        &ConvertOptions::default().with_dpi(150.0), &CallOptions::default())?;
    assert!(pages.iter().all(|png| png.starts_with(b"\x89PNG\r\n\x1a\n")));
    Ok(())
}
```

返回 `Vec<Vec<u8>>`，按全局页序排列；支持 PNG/JPEG/WebP/SVG 及别名，
默认转换全部页，正 `page` 只返回对应页。文档只解析一次，
超时和取消作用于整次转换；失败不返回部分页面。输入、内部图片 ZIP
和返回图片暂存在内存中。底层沿用 `ofd_convert`，请同步更新配套原生库。

## 超时、取消与错误

```rust
use gofd::{CallOptions, CancellationToken};
use std::time::Duration;

fn main() -> Result<(), gofd::Error> {
    let token = CancellationToken::new()?;
    let call = CallOptions::default()
        .with_timeout(Duration::from_secs(30))
        .with_cancellation(token.clone());
    // 可将 token 克隆交给其他线程，在需要结束调用时执行 token.cancel()。
    Ok(())
}
```

各模块共用 `CallOptions`、`CancellationToken` 和 `ErrorKind`；当前提供
`converter` 模块。不同调用可以并发执行。调用是同步的，异步运行时中应使用
`spawn_blocking`。取消由 Go 引擎的检查点协作处理，不强行中断阻塞的底层调用。
`Error::kind()` 区分参数错误、不支持、处理失败、取消、超时、I/O、内部错误和 ABI 不兼容。

共享库注册现有 PDF、CSV/TSV、Markdown、图片、Office、HTML/MHTML、EML、
SVG 和 XPS 导入器。Office、HTML、EML、SVG、XPS 仍需要对应外部工具，
字体行为和支持范围沿用 Go 引擎。

[完整接入指南](https://github.com/zc310/ofd/blob/main/bindings/rust/README.md) ·
[格式与运行依赖文档](https://github.com/zc310/ofd/tree/main/docs) ·
[API 文档](https://docs.rs/gofd) ·
[源码仓库](https://github.com/zc310/ofd)
