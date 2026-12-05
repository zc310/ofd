"""公开业务类型：选项、取消令牌、能力和查询入口。"""

from __future__ import annotations

import ctypes
from dataclasses import dataclass
from datetime import timedelta
import math
import operator
import weakref

from . import _ffi
from .errors import ErrorKind, OfdError

__all__ = [
    "CallOptions",
    "Capabilities",
    "CancellationToken",
    "ConvertOptions",
    "capabilities",
]

INT32_MAX = 2**31 - 1
# 与 Go 侧 math.MaxInt64/time.Millisecond 的溢出检查一致。
MAX_TIMEOUT_MS = (2**63 - 1) // 1_000_000


@dataclass(frozen=True)
class Capabilities:
    """共享库实际提供的能力集合；未知能力位保留。"""

    bits: int

    @property
    def supports_conversion(self) -> bool:
        return bool(self.bits & _ffi.OFD_CAP_CONVERTER)


@dataclass(frozen=True)
class ConvertOptions:
    """转换专用配置，默认处理全部页面、96 DPI。"""

    page: int = 0
    dpi: float = 0.0

    def _raw(self) -> _ffi.OfdConvertOptions:
        try:
            page = operator.index(self.page)
        except TypeError:
            raise OfdError(ErrorKind.INVALID_ARGUMENT, "page 必须是整数") from None
        if page < 0 or page > INT32_MAX:
            raise OfdError(ErrorKind.INVALID_ARGUMENT, "page 必须在 0 到 2147483647 之间")
        try:
            dpi = float(self.dpi)
        except (TypeError, ValueError):
            raise OfdError(ErrorKind.INVALID_ARGUMENT, "dpi 必须是数字") from None
        if not math.isfinite(dpi) or dpi < 0:
            raise OfdError(ErrorKind.INVALID_ARGUMENT, "dpi 必须是有限的非负数")
        return _ffi.OfdConvertOptions(
            struct_size=ctypes.sizeof(_ffi.OfdConvertOptions),
            abi_version=_ffi.OFD_ABI_VERSION,
            page=page,
            dpi=dpi,
        )


@dataclass(frozen=True)
class CallOptions:
    """各业务共用的调用配置，默认无超时且不绑定取消令牌。"""

    timeout: timedelta | None = None
    cancellation: CancellationToken | None = None

    def _raw(self) -> _ffi.OfdCallOptions:
        timeout_ms = 0
        if self.timeout is not None:
            if not isinstance(self.timeout, timedelta):
                raise OfdError(ErrorKind.INVALID_ARGUMENT, "timeout 必须是 datetime.timedelta")
            microseconds = (
                (self.timeout.days * 86_400 + self.timeout.seconds) * 1_000_000
                + self.timeout.microseconds
            )
            if microseconds <= 0:
                raise OfdError(ErrorKind.INVALID_ARGUMENT, "超时时间必须大于 0")
            timeout_ms = (microseconds + 999) // 1000
            if timeout_ms > MAX_TIMEOUT_MS:
                raise OfdError(ErrorKind.INVALID_ARGUMENT, "超时时间过大")
        token = 0
        if self.cancellation is not None:
            if not isinstance(self.cancellation, CancellationToken):
                raise OfdError(ErrorKind.INVALID_ARGUMENT, "cancellation 必须是 CancellationToken")
            if self.cancellation._library._handle != _ffi.library()._handle:
                raise OfdError(ErrorKind.INVALID_ARGUMENT, "取消令牌不属于当前共享库")
            token = self.cancellation.id
        return _ffi.OfdCallOptions(
            struct_size=ctypes.sizeof(_ffi.OfdCallOptions),
            abi_version=_ffi.OFD_ABI_VERSION,
            timeout_ms=timeout_ms,
            cancel_token=token,
        )


def _release_token(library: ctypes.CDLL, token: int) -> None:
    library.ofd_cancel_free(token)


class CancellationToken:
    """可跨线程共享的取消令牌；取消会影响使用它的所有操作，不能复位。"""

    def __init__(self) -> None:
        self._library = _ffi.library()
        self._id = int(self._library.ofd_cancel_new())
        if self._id == 0:
            raise OfdError(ErrorKind.INTERNAL_ERROR, "无法创建取消令牌")
        self._closed = False
        self._finalizer = weakref.finalize(self, _release_token, self._library, self._id)

    @property
    def id(self) -> int:
        return self._id

    def cancel(self) -> None:
        """取消使用此令牌的所有转换；关闭后调用为空操作。"""
        if not self._closed:
            self._library.ofd_cancel(self._id)

    def close(self) -> None:
        """取消并释放令牌注册项；可重复调用。"""
        if self._closed:
            return
        self._closed = True
        self._finalizer()

    def __enter__(self) -> CancellationToken:
        return self

    def __exit__(self, exc_type, exc, traceback) -> None:
        self.close()

    def __repr__(self) -> str:
        state = "closed" if self._closed else "active"
        return f"CancellationToken({self._id}, {state})"


def capabilities() -> Capabilities:
    """查询共享库实际提供的能力，转换模块也会在调用前检查。"""
    return Capabilities(bits=_ffi.capabilities_bits())
