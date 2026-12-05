"""OFD 绑定的稳定错误分类。"""

from __future__ import annotations

from enum import IntEnum

__all__ = [
    "AbiMismatchError",
    "ErrorKind",
    "LibraryNotFoundError",
    "OfdError",
]


class ErrorKind(IntEnum):
    """错误分类；数值与 C ABI 的 ofd_status 一致。

    INCOMPATIBLE_ABI 由包装层使用，不对应 C 状态码。
    """

    INVALID_ARGUMENT = 1
    PROCESSING_FAILED = 2
    CANCELLED = 3
    DEADLINE_EXCEEDED = 4
    IO_ERROR = 5
    INTERNAL_ERROR = 6
    UNSUPPORTED = 7
    INCOMPATIBLE_ABI = 8


class OfdError(Exception):
    """处理失败，包含稳定分类和底层诊断。"""

    def __init__(self, kind: ErrorKind | None, message: str) -> None:
        super().__init__(message)
        self.kind = kind
        self.message = message
        self.status = int(kind) if isinstance(kind, ErrorKind) else None


class LibraryNotFoundError(OfdError):
    """找不到或无法加载共享库。"""

    def __init__(self, message: str) -> None:
        super().__init__(None, message)


class AbiMismatchError(OfdError):
    """共享库 ABI 或符号与包装层不兼容。"""

    def __init__(self, message: str) -> None:
        super().__init__(ErrorKind.INCOMPATIBLE_ABI, message)
