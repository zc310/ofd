# gofd：Rust SDK

Rust 包复用本仓库的 Go 转换引擎。`gofd-sys` 声明底层 C ABI，`gofd`
提供安全接口，自动释放输出内存和取消令牌。两个 crate 分别为 `gofd`、`gofd-sys`。

## 模块与共用接口

目前提供 `gofd::converter` 转换模块。页码和 DPI 属于 `converter::ConvertOptions`，
超时和取消属于根模块的 `CallOptions`。根模块还提供 `Error`、`ErrorKind`、
`CancellationToken`、`version()` 和 `capabilities()`。

```rust
use gofd::{converter::{convert, ConvertOptions}, CallOptions};
```

后续比较、阅读等能力在 `gofd` 下增加独立模块及业务选项，继续复用上述通用接口、
`gofd-sys` 和同一个原生共享库。当前不引入其他业务模块或额外 crate。
配置类型标记为 `non_exhaustive`，通过 `Default` 和 `with_*` 方法构造，方便后续增加字段。

Rust 源码按 `converter.rs`、`call.rs`、`error.rs`、`ffi.rs` 分工；
Go 侧的转换入口和通用取消运行时也分别维护。

## 构建和运行

Rust 需要 1.74 或更高版本。推荐先从与 Rust crate 同版本的
[GitHub Release](https://github.com/zc310/ofd/releases) 下载预编译原生包。
解压后将 `OFD_LIB_DIR` 指向包含共享库的目录，Rust 项目编译和运行无需安装 Go。

| 平台 | 原生包 |
|---|---|
| Linux x86_64，glibc | `gofd-native-linux-amd64.zip` |
| Linux ARM64，glibc | `gofd-native-linux-arm64.zip` |
| macOS Intel | `gofd-native-darwin-amd64.zip` |
| macOS Apple Silicon | `gofd-native-darwin-arm64.zip` |
| Windows x86_64 GNU | `gofd-native-windows-amd64.zip` |
| Windows ARM64 GNU/LLVM | `gofd-native-windows-arm64.zip` |

包内是共享库、`ofd.h`、`LICENSE`、独立使用说明和 `manifest.json`；
Windows 另附 `libofd.dll.a` 导入库。每个 ZIP 均有同名 `.zip.sha256` 校验文件。
`manifest.json` 记录发行版本、ABI、系统、架构及推荐 Rust 目标。
预编译 Linux 包基于 Ubuntu 24.04/glibc，不适用于 musl；macOS 包要求 macOS 13 或以上。

解压后的 Linux 使用示例：

```bash
mkdir -p /tmp/ofd/gofd-native
unzip /path/to/gofd-native-linux-amd64.zip -d /tmp/ofd/gofd-native
export OFD_LIB_DIR=/tmp/ofd/gofd-native
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
```

### 从源码构建

自行构建原生库需要项目 [go.mod](../../go.mod) 指定的 Go 工具链和目标 C 编译器。

在仓库根目录执行，以下为 Linux 示例：

```bash
make build-shared SHARED_DIR=/tmp/ofd/rust-bindings/lib
export OFD_LIB_DIR=/tmp/ofd/rust-bindings/lib
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export CARGO_TARGET_DIR=/tmp/ofd/rust-bindings/target

cargo test --manifest-path bindings/rust/Cargo.toml --workspace

mkdir -p /tmp/ofd/rust-bindings
printf 'Name,Value\nHelloRust,42\n' > /tmp/ofd/rust-bindings/input.csv
cargo run --manifest-path bindings/rust/Cargo.toml -p gofd --example convert -- \
  /tmp/ofd/rust-bindings/input.csv /tmp/ofd/rust-bindings/output.ofd ofd
```

也可在仓库根目录直接执行 `make test-rust`，自动构建共享库并设置测试环境。
默认共享库位于 `/tmp/ofd/.build/shared/<GOOS>-<GOARCH>`，Rust 编译缓存位于
`/tmp/ofd/.build/rust`；可用 `SHARED_DIR`、`RUST_TARGET_DIR` 覆盖。

`OFD_LIB_DIR` 用于编译时链接，运行时仍需让系统找到共享库：

| 平台 | 共享库 | 运行时查找路径 |
|---|---|---|
| Linux | `libofd.so` | `LD_LIBRARY_PATH` 或系统库目录 |
| macOS | `libofd.dylib` | `DYLD_LIBRARY_PATH` 或应用的库加载配置 |
| Windows GNU | `libofd.dll` | 放在可执行文件旁或加入 `PATH` |

共享库必须与 Rust 目标的系统和架构一致。Windows 当前使用 MinGW-w64 和
`x86_64-pc-windows-gnu` 或 ARM64 的 `aarch64-pc-windows-gnullvm` Rust 目标，
暂不支持 MSVC。交叉构建共享库必须准备目标 C 工具链；
`make build-shared` 始终启用 CGO，包括 Linux ARM64。共享库按进程生命周期加载，
宿主不要调用 `dlclose`/`FreeLibrary` 卸载。

## 接入项目

从 crates.io 安装 Rust 包，并按上面设置共享库路径：

```bash
cargo add gofd
```

crate 不会自动下载或编译原生库，需单独准备配套共享库。
在同一源码检出中开发时，也可以在调用项目的 `Cargo.toml` 使用路径依赖：

```toml
[dependencies]
gofd = { path = "/path/to/ofd/bindings/rust/ofd" }
```

### 内存转换

```rust
use gofd::{converter::{convert, ConvertOptions}, CallOptions};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let options = ConvertOptions::default();
    let call = CallOptions::default();
    let document = convert(b"Name,Value\nHelloRust,42\n", "csv", "ofd", &options, &call)?;
    let pdf = convert(&document, "ofd", "pdf", &options, &call)?;
    assert!(pdf.starts_with(b"%PDF-"));
    Ok(())
}
```

`from` 为空时由 Go API 按文件扩展名或内存内容识别；内存自动识别主要用于
OFD/PDF，CSV、Office 等输入建议显式指定格式。格式名和 `txt`、`md`、`jpg`
等别名复用 Go 注册表。

共享库注册与转换 CLI 相同的导入器，支持 PDF、CSV/TSV、Markdown、图片、
Office、HTML/MHTML、EML、SVG、XPS 等输入，具体范围见
[格式支持清单](../../docs/README.md#支持清单)。Office、HTML、EML、SVG、XPS
仍需对应的[外部工具](../../docs/BUILDING.md#运行依赖)，字体加载也遵循 Go 引擎的规则。
第一版暴露页码、DPI、超时和取消配置，其余转换选项使用 Go 默认值。

### 文件和图片

```rust
use gofd::{converter::{convert_file, ConvertOptions}, CallOptions};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let call = CallOptions::default();
    convert_file("input.ofd", "output.pdf", "", "pdf", &ConvertOptions::default(), &call)?;
    let options = ConvertOptions::default().with_page(1).with_dpi(150.0);
    convert_file("input.ofd", "page1.png", "", "png", &options, &call)?;
    Ok(())
}
```

- `page` 为全局页码，从 1 开始；0 表示全部页面。
- PNG/JPEG/WebP/SVG 的 `page=0` 返回/保存包含全部页面的 ZIP，单页文档也返回 ZIP；
  正页码输出单张图片。TIFF 始终输出单个文件。输出 ZIP 时使用 `.zip` 文件名。
- 默认 DPI 为 96，背景及其他行为沿用 Go API 默认值。
- 文件路径使用 UTF-8，父目录须已存在。输出已存在时返回 `ErrorKind::Io`，
  包括输出是输入本身、符号链接或硬链接的情况。
- 文件转换先在内存完成，再创建新文件；转换失败不会创建输出，写入失败会清理本次文件。
  大文档需要为中间结果预留内存。

### 一次转换全部页面图片

```rust
use gofd::{converter::{convert_pages, ConvertOptions}, CallOptions};

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let input = std::fs::read("input.ofd")?;
    let options = ConvertOptions::default().with_dpi(150.0);
    let pages = convert_pages(&input, "ofd", "png", &options, &CallOptions::default())?;
    let output = std::path::Path::new("/tmp/ofd/rust-pages");
    std::fs::create_dir_all(output)?;
    for (index, png) in pages.iter().enumerate() {
        std::fs::write(output.join(format!("page-{}.png", index + 1)), png)?;
    }
    Ok(())
}
```

`convert_pages` 返回 `Vec<Vec<u8>>`，每项为一页独立图片，按全局页序排列。
支持 PNG/JPEG/WebP/SVG 及别名（如 `jpg`）；默认 `page=0` 转换全部页，
正页码只返回对应页。文档只解析一次，超时和取消覆盖整次转换；失败不返回部分页。
输入、内部图片 ZIP 和返回的全部图片暂存在内存中，大文档需预留内存。
底层沿用 `ofd_convert`，未选页时返回不压缩的 ZIP，Rust 包负责解包。
也可以直接用 `convert` 取得 ZIP，或用
`convert_file("input.ofd", "pages.zip", "ofd", "png", &options, &call)` 保存 ZIP。
请同时更新 crate 与当前源码构建的配套原生库。

### 超时和取消

```rust
use gofd::{converter::{convert, ConvertOptions}, CallOptions, CancellationToken, ErrorKind};
use std::time::Duration;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let token = CancellationToken::new()?;
    let call = CallOptions::default()
        .with_timeout(Duration::from_secs(30))
        .with_cancellation(token.clone());
    // 可把克隆交给其他线程，在需要中止时调用 cancel。
    token.cancel();
    let error = convert(b"unused", "ofd", "pdf", &ConvertOptions::default(), &call).unwrap_err();
    assert_eq!(error.kind(), ErrorKind::Cancelled);
    Ok(())
}
```

令牌取消后不能复位；同一令牌会取消所有使用它的操作。克隆令牌或 `CallOptions`
会延长句柄生命周期。超时以毫秒向上取整，`Some(Duration::ZERO)` 返回参数错误。
同一个 `CallOptions` 可复用，每次调用独立计算超时；同一令牌的取消状态则跨调用共享。
取消和超时由 Go 转换链的检查点协作处理，无法强行中断已阻塞的底层调用。

所有转换调用均为同步调用，在 Tokio 等异步运行时中使用 `spawn_blocking`。
不同调用可以并发执行，输入和错误信息彼此独立。

## 错误与版本

`Error::kind()` 区分 `InvalidArgument`、`Unsupported`、`ProcessingFailed`、`Cancelled`、
`DeadlineExceeded`、`Io`、`Internal`、`IncompatibleAbi`；`Display`
保留底层诊断。失败不返回部分字节产物。
未支持的输入或输出格式返回 `Unsupported`；未指定输出格式返回 `InvalidArgument`。

`gofd::version()` 返回共享库发行版本，来自 Makefile 的 `VERSION`。
Rust 包版本与之保持一致，部署时使用配套发行版的共享库。
`gofd::capabilities()?.supports_conversion()` 查询共享库实际提供的转换能力。
C ABI 另有独立版本号，调用前检查兼容性；能力查询不能代替新接口所需的原生库版本要求。
各业务选项和通用调用选项均携带结构长度与 ABI 版本，同 ABI 允许忽略未知尾部字段。
底层接口、内存所有权和 C 状态码见 [C 接口说明](../../cmd/ofd-shared/README.md)。

## 发布维护

发行版本由 Makefile 的 `VERSION` 统一维护，Rust workspace、`gofd-sys`
依赖声明和锁文件须同步。先发布 `gofd-sys`，确认注册表可用后再发布 `gofd`。
每个发布包独立附带 README 和许可证，`gofd-sys` 还附带与共享库一致的 C 头文件。
源码只维护仓库根目录的 `LICENSE`。发布脚本会在运行 Cargo 打包前临时准备两个
crate 的许可证副本，结束后清理；这些临时文件已忽略，不提交到 Git。
`Cargo.toml` 保留标准 SPDX 声明 `Apache-2.0`。
脚本先检查 Git 工作区干净，再为临时许可证向 Cargo 传入 `--allow-dirty`；
不会用该选项绕过源码提交检查，默认的解包编译验证仍然执行。
`DOCS_RS` 环境下跳过原生链接，仅构建接口文档。

本地在干净的源码检出中运行
`python3 -B .github/ci/crates.py package --tag v<版本>` 生成并验证包含许可证的包；
CI 的 `dry-run` 和 `publish` 也自动处理许可证。
脚本的各子命令均支持 `--root <发行源码目录>`，可使用当前发布工具处理另一份
干净的 tag 检出；省略时使用脚本所在仓库的源码。
直接执行原始 `cargo package` 不会生成许可证副本，维护发布应使用上述脚本。
发布前检查包内文件，并验证解包后的文档和实际转换。
原生库的分发独立于 crates.io；用户仍需配置 `OFD_LIB_DIR`
及运行时加载路径。已发布版本不能覆盖，修复后应使用新版本。

### tag 自动发布

推送 `v*` tag 后，[Release](../../.github/workflows/release.yml) 会在 Linux/macOS
原生 runner 及 Windows 交叉工具链中构建上述六种共享库包，并将 ZIP 和校验文件上传
GitHub Release。完成后调用 [Publish Rust crates](../../.github/workflows/crates.yml)
发布两个 Rust 包，避免 crate 已发布而原生包尚不可下载。
Rust 工作流也支持通过 `workflow_dispatch` 的 `release_tag` 输入重跑已有 tag。
补发时在 Actions → **Publish Rust crates** → **Run workflow** 中选择包含工具修复的
分支，并将 `release_tag` 填为已有 tag（如 `v0.2.5`）。发布工具来自所选分支的
本次工作流提交，发行源码仍从指定 tag 单独检出，无需删除 tag 或重建 Release。
旧任务的 **Re-run jobs** 沿用旧工作流提交，应用工具修复应新建一次手动运行。

首次启用时，在仓库 **Settings → Secrets and variables → Actions** 添加
`CARGO_REGISTRY_TOKEN`，内容为具有 `gofd`、`gofd-sys` 发布权限的 crates.io Token。
该凭据只传给正式上传步骤，不写入源码，也不交给构建、测试或试打包步骤。
工作流在试打包和正式发布步骤中另传入自动提供的只读 GitHub Token，用于查询
Release，避免匿名 GitHub API 请求限流，无需新增 Secret。本地执行 `dry-run` 或
`publish` 时可设置 `GH_TOKEN`（优先）或 `GITHUB_TOKEN` 来认证 Release 查询；
未设置时使用匿名查询。

发布前同步 Makefile `VERSION`、`internal/version.Version`、Rust workspace 版本、
`gofd` 的 `gofd-sys` 依赖版本和 `Cargo.lock`，再提交并推送对应 `v<版本>` tag。
工作流从该 tag 检出发行源码，使用本次工作流提交中的发布工具校验上述版本，
构建共享库并运行转换测试、静态检查、
docs.rs 文档构建和试打包，最后按依赖顺序发布。
正式上传前还会核对对应 GitHub Release 已公开，并包含六种原生 ZIP 和校验文件；
手动重跑同样执行此检查。

已存在的 crate 版本会跳过；某次只有底层包发布成功时，重跑会继续发布上层包。
注册表查询的网络、限流或服务端错误会使任务失败，不会当作“尚未发布”继续上传。
已发布版本不会覆盖，tag 也不能用于修改已有 crate 的内容。
