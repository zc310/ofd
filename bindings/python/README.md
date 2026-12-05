# gofd：Python SDK

Python 包复用本仓库的 Go 转换引擎。它通过 ctypes 加载与 Rust 绑定相同的
`libofd` 共享库和 C ABI（`cmd/ofd-shared/ofd.h`），不编译扩展、不依赖第三方库。

## 安装

PyPI 为以下平台提供 wheel，`pip install gofd` 会自动取得配套共享库：

| 平台 | wheel 标签 | 要求 |
|---|---|---|
| Linux x86_64 | `manylinux_2_34_x86_64` | glibc 2.34+，不适用于 musl |
| Linux ARM64 | `manylinux_2_34_aarch64` | glibc 2.34+，不适用于 musl |
| macOS Intel | `macosx_13_0_x86_64` | macOS 13+ |
| macOS Apple Silicon | `macosx_13_0_arm64` | macOS 13+ |

Windows 运行时 DLL 依赖尚未验证，暂不提供 wheel；Windows 请从源码安装并设置
`OFD_LIB_DIR`。其他平台也可从源码安装后自行提供共享库。

```bash
pip install gofd
```

## 原生库

从源码安装或自行部署时，需要与包同版本的原生共享库。预编译包见
[GitHub Release](https://github.com/zc310/ofd/releases)：

| 平台 | 原生包 |
|---|---|
| Linux x86_64，glibc | `gofd-native-linux-amd64.zip` |
| Linux ARM64，glibc | `gofd-native-linux-arm64.zip` |
| macOS Intel | `gofd-native-darwin-amd64.zip` |
| macOS Apple Silicon | `gofd-native-darwin-arm64.zip` |
| Windows x86_64 GNU | `gofd-native-windows-amd64.zip` |
| Windows ARM64 GNU/LLVM | `gofd-native-windows-arm64.zip` |

官方 Linux 包基于 Ubuntu 24.04/glibc，不适用于 musl；macOS 包要求 macOS 13 或以上；
Windows 当前使用 GNU 工具链，不支持 MSVC。

解压后设置 `OFD_LIB_DIR`：

```bash
mkdir -p /tmp/ofd/gofd-native
unzip /path/to/gofd-native-linux-amd64.zip -d /tmp/ofd/gofd-native
export OFD_LIB_DIR=/tmp/ofd/gofd-native
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
```

也可以在代码中指定文件或目录：

```python
import gofd

gofd.set_library_path("/tmp/ofd/gofd-native/libofd.so")
```

查找顺序为 `set_library_path()` 指定的路径、`OFD_LIB_PATH`、`OFD_LIB_DIR`、
包内 `native/` 目录、系统库。找不到时抛出 `LibraryNotFoundError`。

## 快速开始

```python
from gofd import convert, convert_file, convert_pages, ConvertOptions

# 内存转换：CSV -> OFD -> PDF
ofd = convert(b"Name,Value\nHello,42\n", "csv", "ofd")
pdf = convert(ofd, "ofd", "pdf")
assert pdf.startswith(b"%PDF-")

# 选页和 DPI
png = convert(ofd, "ofd", "png", ConvertOptions(page=1, dpi=150))

# 一次转换全部页面，每项是一页独立的 PNG 字节
pages = convert_pages(ofd, "ofd", "png", ConvertOptions(dpi=150))

# 也可直接取得或保存包含全部 PNG 页面的 ZIP
images_zip = convert(ofd, "ofd", "png", ConvertOptions(dpi=150))
convert_file("input.ofd", "pages.zip", "ofd", "png", ConvertOptions(dpi=150))

# 文件转换，拒绝覆盖已有输出
convert_file("input.ofd", "output.pdf", "ofd", "pdf")
```

`from_format` 为 `None` 或空串时由 Go API 按扩展名或内存内容识别；
内存自动识别主要用于 OFD/PDF，CSV、Office 等输入建议显式指定格式。
格式名和 `txt`、`md`、`jpg` 等别名复用 Go 注册表，范围见
[格式支持清单](../../docs/README.md#支持清单)。

## API

```python
convert(input: bytes | bytearray | memoryview,
        from_format: str | None,
        to_format: str,
        options: ConvertOptions | None = None,
        call: CallOptions | None = None) -> bytes

convert_file(input: str | os.PathLike[str],
             output: str | os.PathLike[str],
             from_format: str | None,
             to_format: str,
             options: ConvertOptions | None = None,
              call: CallOptions | None = None) -> None

convert_pages(input: bytes | bytearray | memoryview,
              from_format: str | None,
              to_format: str,
              options: ConvertOptions | None = None,
              call: CallOptions | None = None) -> list[bytes]

@dataclass(frozen=True)
class ConvertOptions:
    page: int = 0      # 全局页码，从 1 开始；0 表示全部
    dpi: float = 0.0   # 0 使用默认 96

@dataclass(frozen=True)
class CallOptions:
    timeout: datetime.timedelta | None = None
    cancellation: CancellationToken | None = None

class CancellationToken:
    def cancel(self) -> None: ...
    def close(self) -> None: ...
    # 同时支持 with CancellationToken() as token:

def version() -> str: ...
def capabilities() -> Capabilities: ...
def library_path() -> str | None: ...
def set_library_path(path: str | os.PathLike[str] | None) -> None: ...
```

- `page` 为 0 表示全部页面；`convert`/`convert_file` 输出 PNG/JPEG/WebP/SVG
  时，`page=0` 返回/保存图片 ZIP（单页文档也如此），正页码输出单张图片。
  TIFF 始终输出单个文件，PDF 等文档格式的全部页输出仍是单个文档。
  文件输出类型由参数决定，输出 ZIP 时请使用 `.zip` 文件名。
- `convert_pages` 支持 PNG/JPEG/WebP/SVG 及别名（如 `jpg`），按全局页序返回
  图片字节列表；默认转换全部页，指定正页码时返回只有该页的列表。
  文档仅解析一次，超时和取消作用于整次转换；失败不返回部分页面。
  输入、内部图片 ZIP 和返回的全部图片暂存在内存中，大文档需预留内存。
  文件输入可使用 `Path("input.ofd").read_bytes()`，返回字节可由调用方逐页保存。
  批量图片沿用 `ofd_convert`，请使用当前源码构建的配套原生库。
- `dpi` 为 0 时默认 96；必须是有限非负数。
- 超时按毫秒向上取整，`timedelta(0)` 无效；`timeout=None` 表示不设超时。
- 文件路径使用 UTF-8；父目录须已存在。输出已存在时返回 `IO_ERROR`，
  包括输出是输入本身、符号链接或硬链接的情况。
- 文件转换先在内存完成，再创建新文件；转换失败不会创建输出，写入失败会清理本次文件。
- 所有调用同步执行；`ctypes` 调用期间释放 GIL，不同线程可以并发调用。
  在 asyncio 中请放入 `asyncio.to_thread` 或线程池。

## 超时和取消

```python
from datetime import timedelta
from gofd import CallOptions, CancellationToken, ErrorKind, OfdError, convert

with CancellationToken() as token:
    call = CallOptions(timeout=timedelta(seconds=30), cancellation=token)
    try:
        convert(data, "ofd", "pdf", call=call)
    except OfdError as error:
        if error.kind != ErrorKind.CANCELLED:
            raise
        ...
```

令牌取消后不能复位；同一令牌会取消所有使用它的操作。令牌对象释放时自动
`ofd_cancel_free`，也可以显式 `close()`；调用在途时不要释放令牌。
令牌只能用于创建它的共享库；切换到另一个库后传入旧令牌会返回 `INVALID_ARGUMENT`。

## 错误

`OfdError` 携带稳定的 `kind`、数值 `status` 和底层诊断 `message`：

| `ErrorKind` | 值 | 含义 |
|---|---|---|
| `INVALID_ARGUMENT` | 1 | 无效选项、缺失格式、路径参数或句柄 |
| `PROCESSING_FAILED` | 2 | 文档解析、业务处理或外部工具失败 |
| `CANCELLED` | 3 | 取消 |
| `DEADLINE_EXCEEDED` | 4 | 超时 |
| `IO_ERROR` | 5 | 文件系统操作失败，包括已有输出 |
| `INTERNAL_ERROR` | 6 | 共享库内部错误或返回无效缓冲区 |
| `UNSUPPORTED` | 7 | 不支持的格式或能力 |
| `INCOMPATIBLE_ABI` | 8 | 包装层发现 ABI 或符号不兼容 |

共享库找不到或无法加载时抛出 `LibraryNotFoundError`；ABI 不符时抛出
`AbiMismatchError`。失败不返回部分字节产物。

`version()` 返回共享库发行版本；`capabilities().supports_conversion` 查询实际能力。
C ABI 另有独立版本号，调用前检查兼容性；能力查询不能代替新接口所需的原生库版本要求。

## 从源码构建与测试

需要 Python 3.9+，不安装第三方依赖：

```bash
make test-python
```

该命令构建当前平台的共享库并运行 `bindings/python/tests`。
默认共享库位于 `/tmp/ofd/.build/shared/<GOOS>-<GOARCH>`；
可用 `SHARED_DIR` 覆盖。手动运行测试：

```bash
make build-shared SHARED_DIR=/tmp/ofd/python-bindings/lib
export OFD_LIB_DIR=/tmp/ofd/python-bindings/lib
export LD_LIBRARY_PATH="$OFD_LIB_DIR${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
PYTHONPATH="$PWD/bindings/python/src" python3 -B -m unittest discover \
  -s bindings/python/tests -t bindings/python/tests
```

打包当前平台 wheel：

```bash
make package-python
```

也可手动指定平台、共享库和输出目录（`pypi.py` 优先使用 `build`，缺少时回退到
setuptools）：

```bash
release_version=$(sed -n 's/^VERSION ?= //p' Makefile)
python3 -B .github/ci/pypi.py check --tag "v${release_version}"
python3 -B .github/ci/pypi.py package --tag "v${release_version}" --platform linux-amd64 \
  --library /tmp/ofd/.build/shared/linux-amd64/libofd.so \
  --output-dir /tmp/ofd/pypi-wheels
```

## 发布说明

PyPI 发布由 [Publish PyPI package](../../.github/workflows/pypi.yml) 在 GitHub
Release 的原生包公开后执行：下载所选平台的原生 ZIP，构建带平台标签的 wheel
并上传，已存在的 wheel 跳过。发布前检查 Makefile、`pyproject.toml` 和
`gofd.__version__` 一致。仓库需配置 Actions Secret `PYPI_API_TOKEN`。
上传启用 Twine 详细日志；遇到 HTTP 400 等错误时，查看响应正文定位拒绝原因。
补发已有 tag 时，从包含修复的 `main` 新建运行该工作流，`release_tag` 填原 tag；
发布工具使用本次工作流提交，绑定源码和原生库仍取自原发行版本。
构建时会在临时副本中将旧分类 `Topic :: Multimedia :: Graphics :: Conversion`
修正为 PyPI 接受的 `Topic :: Multimedia :: Graphics :: Graphics Conversion`，
无需修改原 tag 或提升版本。

当前发布 Linux amd64/arm64 和 macOS amd64/arm64；Windows wheel 待运行时 DLL
依赖在 CI 中验证后启用。
