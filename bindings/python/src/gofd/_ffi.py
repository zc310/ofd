"""共享库加载、C ABI 声明和运行时查询。

本模块只负责把 `cmd/ofd-shared/ofd.h` 的契约映射到 ctypes，
业务类型与调用入口位于 `_types.py` 和 `converter.py`。
"""

from __future__ import annotations

import ctypes
import ctypes.util
import os
from pathlib import Path
import sys
import threading

from .errors import AbiMismatchError, ErrorKind, LibraryNotFoundError, OfdError

__all__ = [
    "OfdCallOptions",
    "OfdConvertOptions",
    "OfdResult",
    "capabilities_bits",
    "cancel",
    "cancel_free",
    "cancel_new",
    "convert_file_raw",
    "convert_raw",
    "library_path",
    "set_library_path",
    "version",
]

# 与 cmd/ofd-shared/ofd.h 的 OFD_ABI_VERSION、能力位一致。
OFD_ABI_VERSION = 1
OFD_CAP_CONVERTER = 1

_FILENAMES = {
    "win32": "libofd.dll",
    "darwin": "libofd.dylib",
}
_DEFAULT_FILENAME = _FILENAMES.get(sys.platform, "libofd.so")


class OfdResult(ctypes.Structure):
    """对应 ofd_result，按值返回。"""

    _fields_ = [
        ("status", ctypes.c_int32),
        ("data", ctypes.c_void_p),
        ("length", ctypes.c_size_t),
        ("message", ctypes.c_void_p),
    ]


class OfdCallOptions(ctypes.Structure):
    """对应 ofd_call_options。"""

    _fields_ = [
        ("struct_size", ctypes.c_uint32),
        ("abi_version", ctypes.c_uint32),
        ("timeout_ms", ctypes.c_uint64),
        ("cancel_token", ctypes.c_uint64),
    ]


class OfdConvertOptions(ctypes.Structure):
    """对应 ofd_convert_options。"""

    _fields_ = [
        ("struct_size", ctypes.c_uint32),
        ("abi_version", ctypes.c_uint32),
        ("page", ctypes.c_int32),
        ("dpi", ctypes.c_double),
    ]


_KIND_BY_STATUS = {
    1: ErrorKind.INVALID_ARGUMENT,
    2: ErrorKind.PROCESSING_FAILED,
    3: ErrorKind.CANCELLED,
    4: ErrorKind.DEADLINE_EXCEEDED,
    5: ErrorKind.IO_ERROR,
    6: ErrorKind.INTERNAL_ERROR,
    7: ErrorKind.UNSUPPORTED,
}

_lock = threading.Lock()
_cached_library: ctypes.CDLL | None = None
_cached_path: str | None = None
_library_override: str | None = None


def set_library_path(path: str | os.PathLike[str] | None) -> None:
    """指定共享库文件或目录；传 None 清除覆盖，改用环境变量和默认搜索。

    调用方不得在转换在途时更改正在使用的库。
    切换到其他库后，已有的取消令牌不能传给该库。
    """
    global _cached_library, _cached_path, _library_override
    with _lock:
        _library_override = None if path is None else os.fspath(path)
        _cached_library = None
        _cached_path = None


def library_path() -> str | None:
    """返回当前已加载共享库的路径；未加载时触发加载。"""
    _library()
    return _cached_path


def _resolve_candidates() -> tuple[list[Path | str], bool]:
    """返回候选项和是否为显式指定；Path 表示文件路径，str 交给系统加载器。"""
    if _library_override is not None:
        return [Path(_library_override)], True
    override = os.environ.get("OFD_LIB_PATH")
    if override:
        return [Path(override)], True
    candidates: list[Path | str] = []
    directory = os.environ.get("OFD_LIB_DIR")
    if directory:
        candidates.append(Path(directory) / _DEFAULT_FILENAME)
    # 平台 wheel 把共享库放在包内的 native 目录。
    candidates.append(Path(__file__).resolve().parent / "native" / _DEFAULT_FILENAME)
    found = ctypes.util.find_library("ofd")
    if found:
        candidates.append(found)
    candidates.append(_DEFAULT_FILENAME)
    return candidates, False


def _declare(library: ctypes.CDLL) -> None:
    library.ofd_abi_version.argtypes = []
    library.ofd_abi_version.restype = ctypes.c_uint32
    library.ofd_capabilities.argtypes = []
    library.ofd_capabilities.restype = ctypes.c_uint64
    library.ofd_version.argtypes = []
    library.ofd_version.restype = OfdResult
    library.ofd_result_free.argtypes = [OfdResult]
    library.ofd_result_free.restype = None
    library.ofd_convert.argtypes = [
        ctypes.c_void_p,
        ctypes.c_size_t,
        ctypes.c_char_p,
        ctypes.c_char_p,
        ctypes.POINTER(OfdConvertOptions),
        ctypes.POINTER(OfdCallOptions),
    ]
    library.ofd_convert.restype = OfdResult
    library.ofd_convert_file.argtypes = [
        ctypes.c_char_p,
        ctypes.c_char_p,
        ctypes.c_char_p,
        ctypes.c_char_p,
        ctypes.POINTER(OfdConvertOptions),
        ctypes.POINTER(OfdCallOptions),
    ]
    library.ofd_convert_file.restype = OfdResult
    library.ofd_cancel_new.argtypes = []
    library.ofd_cancel_new.restype = ctypes.c_uint64
    library.ofd_cancel.argtypes = [ctypes.c_uint64]
    library.ofd_cancel.restype = None
    library.ofd_cancel_free.argtypes = [ctypes.c_uint64]
    library.ofd_cancel_free.restype = None


def _bind(path: Path | str) -> ctypes.CDLL:
    if sys.platform == "win32" and isinstance(path, Path):
        # Python 3.8+ 的 DLL 搜索规则；MinGW 依赖库与 libofd.dll 放在同一目录。
        os.add_dll_directory(str(path.parent))
    try:
        library = ctypes.CDLL(str(path))
    except OSError as error:
        raise LibraryNotFoundError(f"无法加载共享库 {path}：{error}") from error
    try:
        _declare(library)
    except AttributeError as error:
        raise AbiMismatchError(f"共享库缺少所需符号：{error}") from error
    actual = library.ofd_abi_version()
    if actual != OFD_ABI_VERSION:
        raise AbiMismatchError(
            f"共享库 ABI 版本为 {actual}，需要 {OFD_ABI_VERSION}",
        )
    return library


def _load() -> tuple[str, ctypes.CDLL]:
    candidates, explicit = _resolve_candidates()
    searched: list[str] = []
    for candidate in candidates:
        if isinstance(candidate, Path):
            path = candidate / _DEFAULT_FILENAME if candidate.is_dir() else candidate
            searched.append(str(path))
            if path.is_file():
                return str(path), _bind(path.resolve())
        else:
            searched.append(candidate)
            try:
                return candidate, _bind(candidate)
            except LibraryNotFoundError:
                continue
    if explicit:
        raise LibraryNotFoundError(f"找不到共享库：{searched[0]}")
    raise LibraryNotFoundError(
        "找不到 OFD 共享库。请下载与系统架构匹配的 gofd-native-*.zip，"
        "解压后设置 OFD_LIB_DIR，或调用 gofd.set_library_path()。\n"
        f"已查找：{', '.join(searched)}",
    )


def _library() -> ctypes.CDLL:
    global _cached_library, _cached_path
    if _cached_library is not None:
        return _cached_library
    with _lock:
        if _cached_library is None:
            _cached_path, _cached_library = _load()
        return _cached_library


def library() -> ctypes.CDLL:
    """返回已加载的共享库句柄，供包内其他模块持有。"""
    return _library()


def _read_message(pointer: ctypes.c_void_p) -> str:
    if not pointer:
        return "共享库未返回错误详情"
    return ctypes.string_at(pointer).decode("utf-8", errors="replace")


def decode_result(result: OfdResult) -> bytes:
    """复制结果字节并按状态抛出分类错误；结果始终只释放一次。"""
    try:
        if result.status != 0:
            kind = _KIND_BY_STATUS.get(result.status, ErrorKind.INTERNAL_ERROR)
            raise OfdError(kind, _read_message(result.message))
        if result.length == 0:
            return b""
        if not result.data:
            raise OfdError(ErrorKind.INTERNAL_ERROR, "共享库返回无效的缓冲区")
        return ctypes.string_at(result.data, result.length)
    finally:
        _library().ofd_result_free(result)


def convert_raw(
    data: bytes,
    from_format: bytes | None,
    to_format: bytes,
    options: OfdConvertOptions,
    call: OfdCallOptions,
) -> OfdResult:
    """调用 ofd_convert；data 和编码后的字符串须在返回前保持有效。"""
    pointer = ctypes.cast(ctypes.c_char_p(data), ctypes.c_void_p)
    return _library().ofd_convert(
        pointer,
        len(data),
        from_format,
        to_format,
        ctypes.byref(options),
        ctypes.byref(call),
    )


def convert_file_raw(
    input_path: bytes,
    output_path: bytes,
    from_format: bytes | None,
    to_format: bytes,
    options: OfdConvertOptions,
    call: OfdCallOptions,
) -> OfdResult:
    """调用 ofd_convert_file；路径字节须在返回前保持有效。"""
    return _library().ofd_convert_file(
        input_path,
        output_path,
        from_format,
        to_format,
        ctypes.byref(options),
        ctypes.byref(call),
    )


def cancel_new() -> int:
    return int(_library().ofd_cancel_new())


def cancel(token: int) -> None:
    _library().ofd_cancel(token)


def cancel_free(token: int) -> None:
    _library().ofd_cancel_free(token)


def capabilities_bits() -> int:
    return int(_library().ofd_capabilities())


def version() -> str:
    data = decode_result(_library().ofd_version())
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError:
        raise OfdError(ErrorKind.INTERNAL_ERROR, "版本号不是 UTF-8") from None
