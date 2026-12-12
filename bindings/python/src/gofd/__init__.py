"""复用 Go OFD 转换引擎的 Python 接口。

当前提供格式转换模块，各功能共用 [`CallOptions`]、[`CancellationToken`] 和
[`OfdError`]。调用是同步的，在异步代码中请放入线程执行。
"""

from ._ffi import library_path, set_library_path, version
from ._types import (
    CallOptions,
    Capabilities,
    CancellationToken,
    ConvertOptions,
    capabilities,
)
from .converter import convert, convert_file, convert_pages
from .errors import AbiMismatchError, ErrorKind, LibraryNotFoundError, OfdError

# 与 Makefile 的 VERSION 一致，由 bindings/python/tests/test_converter.py 守住。
__version__ = "0.2.8"

__all__ = [
    "AbiMismatchError",
    "CallOptions",
    "Capabilities",
    "CancellationToken",
    "ConvertOptions",
    "ErrorKind",
    "LibraryNotFoundError",
    "OfdError",
    "capabilities",
    "convert",
    "convert_file",
    "convert_pages",
    "library_path",
    "set_library_path",
    "version",
]
