"""文档格式转换入口；格式名称、别名和输入自动识别复用 Go 转换注册表。"""

from __future__ import annotations

import os
from io import BytesIO
import zipfile

from . import _ffi
from ._types import CallOptions, ConvertOptions, capabilities
from .errors import ErrorKind, OfdError

__all__ = ["convert", "convert_file", "convert_pages"]


def _options(value: ConvertOptions | None) -> ConvertOptions:
    if value is None:
        return ConvertOptions()
    if not isinstance(value, ConvertOptions):
        raise TypeError("options 必须是 ConvertOptions")
    return value


def _call(value: CallOptions | None) -> CallOptions:
    if value is None:
        return CallOptions()
    if not isinstance(value, CallOptions):
        raise TypeError("call 必须是 CallOptions")
    return value


def _encode_format(value: str | None, name: str, allow_none: bool) -> bytes | None:
    if value is None:
        if allow_none:
            return None
        raise TypeError(f"{name} 不能为 None")
    if not isinstance(value, str):
        raise TypeError(f"{name} 必须是 str")
    if "\x00" in value:
        raise OfdError(ErrorKind.INVALID_ARGUMENT, f"{name} 不能包含 NUL 字符")
    return value.encode("utf-8")


def _encode_path(value: str | os.PathLike[str], name: str) -> bytes:
    try:
        path = os.fspath(value)
    except TypeError:
        raise TypeError(f"{name} 必须是 str 或 os.PathLike[str]") from None
    if isinstance(path, bytes):
        raise TypeError(f"{name} 必须使用 UTF-8 文本路径，不接受 bytes")
    if "\x00" in path:
        raise OfdError(ErrorKind.INVALID_ARGUMENT, f"{name} 不能包含 NUL 字符")
    return path.encode("utf-8")


def convert(
    input: bytes | bytearray | memoryview,
    from_format: str | None,
    to_format: str,
    options: ConvertOptions | None = None,
    call: CallOptions | None = None,
) -> bytes:
    """转换内存文档；PNG/JPEG/WebP/SVG 未选页时返回全部页的 ZIP，选页返回单图。

    输入接受 bytes、bytearray 和 memoryview，调用期间会复制到 Go 内存。
    TIFF 和文档格式返回单个文件。失败时不返回部分产物。
    """
    if isinstance(input, str):
        raise TypeError("input 必须是 bytes-like，不能是 str")
    try:
        data = bytes(input)
    except TypeError as error:
        raise TypeError("input 必须是 bytes-like") from error
    if not capabilities().supports_conversion:
        raise OfdError(ErrorKind.UNSUPPORTED, "共享库未提供转换能力")
    convert_options = _options(options)
    call_options = _call(call)
    raw_options = convert_options._raw()
    raw_call = call_options._raw()
    from_bytes = _encode_format(from_format, "from_format", allow_none=True)
    to_bytes = _encode_format(to_format, "to_format", allow_none=False)
    result = _ffi.convert_raw(data, from_bytes, to_bytes, raw_options, raw_call)
    return _ffi.decode_result(result)


def convert_pages(
    input: bytes | bytearray | memoryview,
    from_format: str | None,
    to_format: str,
    options: ConvertOptions | None = None,
    call: CallOptions | None = None,
) -> list[bytes]:
    """一次解析并转换 PNG/JPEG/WebP/SVG，按全局页序返回独立图片字节。

    page=0 返回全部页面；正数只返回选中页。超时和取消作用于整次转换。
    输入和全部结果暂存在内存中；失败时不返回部分页面。
    """
    _encode_format(to_format, "to_format", allow_none=False)
    if to_format.strip().lower().removeprefix(".") not in {"png", "jpg", "jpeg", "webp", "svg"}:
        raise OfdError(ErrorKind.INVALID_ARGUMENT, "批量页面仅支持 PNG、JPEG、WebP 和 SVG")
    options = _options(options)
    data = convert(input, from_format, to_format, options, call)
    if options.page:
        return [data]
    try:
        with zipfile.ZipFile(BytesIO(data)) as archive:
            return [archive.read(info) for info in archive.infolist()]
    except (zipfile.BadZipFile, RuntimeError, NotImplementedError) as error:
        raise OfdError(ErrorKind.INTERNAL_ERROR, f"共享库返回无效的页面 ZIP：{error}") from error


def convert_file(
    input: str | os.PathLike[str],
    output: str | os.PathLike[str],
    from_format: str | None,
    to_format: str,
    options: ConvertOptions | None = None,
    call: CallOptions | None = None,
) -> None:
    """转换文件并写入新路径；PNG/JPEG/WebP/SVG 未选页时写入 ZIP，选页写入单图。

    路径须为 UTF-8 文本路径，父目录须已存在；转换完成后才创建输出文件。
    转换结果暂存在内存中；写入失败时清理本次创建的输出。
    """
    input_bytes = _encode_path(input, "input")
    output_bytes = _encode_path(output, "output")
    if not capabilities().supports_conversion:
        raise OfdError(ErrorKind.UNSUPPORTED, "共享库未提供转换能力")
    convert_options = _options(options)
    call_options = _call(call)
    raw_options = convert_options._raw()
    raw_call = call_options._raw()
    from_bytes = _encode_format(from_format, "from_format", allow_none=True)
    to_bytes = _encode_format(to_format, "to_format", allow_none=False)
    result = _ffi.convert_file_raw(
        input_bytes,
        output_bytes,
        from_bytes,
        to_bytes,
        raw_options,
        raw_call,
    )
    _ffi.decode_result(result)
