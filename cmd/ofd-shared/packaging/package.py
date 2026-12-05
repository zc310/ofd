"""打包供 Rust/C 使用的 libofd、稳定头文件、版本信息及下载校验文件。"""

import argparse
import ctypes
import hashlib
import json
from pathlib import Path
import re
import zipfile


ROOT = Path(__file__).resolve().parents[3]
TARGETS = {
    ("linux", "amd64"): ("libofd.so", "x86_64-unknown-linux-gnu"),
    ("linux", "arm64"): ("libofd.so", "aarch64-unknown-linux-gnu"),
    ("darwin", "amd64"): ("libofd.dylib", "x86_64-apple-darwin"),
    ("darwin", "arm64"): ("libofd.dylib", "aarch64-apple-darwin"),
    ("windows", "amd64"): ("libofd.dll", "x86_64-pc-windows-gnu"),
    ("windows", "arm64"): ("libofd.dll", "aarch64-pc-windows-gnullvm"),
}


class NativeResult(ctypes.Structure):
    _fields_ = [
        ("status", ctypes.c_int32),
        ("data", ctypes.c_void_p),
        ("length", ctypes.c_size_t),
        ("message", ctypes.c_void_p),
    ]


def verify_native(library, version, abi):
    """本机可加载时检查版本、ABI 和一次真实转换，失败不生成发布包。"""
    native = ctypes.CDLL(str(library.resolve()))
    native.ofd_abi_version.restype = ctypes.c_uint32
    native.ofd_version.restype = NativeResult
    native.ofd_result_free.argtypes = [NativeResult]
    native.ofd_result_free.restype = None
    if native.ofd_abi_version() != abi:
        raise ValueError("共享库 ABI 与稳定头文件不一致")

    def consume(result):
        try:
            if result.status != 0:
                message = ctypes.string_at(result.message).decode() if result.message else ""
                raise ValueError(f"共享库调用失败：{result.status} {message}")
            return ctypes.string_at(result.data, result.length) if result.length else b""
        finally:
            native.ofd_result_free(result)

    if consume(native.ofd_version()).decode() != version:
        raise ValueError("共享库注入版本与发布版本不一致")
    native.ofd_convert.argtypes = [
        ctypes.c_void_p, ctypes.c_size_t, ctypes.c_char_p, ctypes.c_char_p,
        ctypes.c_void_p, ctypes.c_void_p,
    ]
    native.ofd_convert.restype = NativeResult
    source = b"Name,Value\nNativePackage,42\n"
    buffer = ctypes.create_string_buffer(source)
    pdf = consume(native.ofd_convert(buffer, len(source), b"csv", b"pdf", None, None))
    if not pdf.startswith(b"%PDF-"):
        raise ValueError("共享库转换结果不是 PDF")


def package(root, library_dir, output_dir, platform, arch, version, verify=False):
    target = TARGETS.get((platform, arch))
    if target is None:
        raise ValueError(f"不支持共享库发布平台：{platform}-{arch}")
    if not version or version.startswith("v") or any(character.isspace() for character in version):
        raise ValueError("发行版本不能为空、不能带 v 前缀或空白")
    library_name, rust_target = target
    library = library_dir / library_name
    if not library.is_file():
        raise ValueError(f"缺少共享库：{library}")
    import_library = library_dir / "libofd.dll.a" if platform == "windows" else None
    if import_library is not None and not import_library.is_file():
        raise ValueError(f"缺少 Windows 导入库：{import_library}")
    header = (root / "cmd/ofd-shared/ofd.h").read_bytes()
    match = re.search(rb"^#define OFD_ABI_VERSION (\d+)$", header, re.MULTILINE)
    if not match:
        raise ValueError("头文件缺少 OFD_ABI_VERSION")
    abi = int(match[1])
    if verify:
        verify_native(library, version, abi)
    # 仅打包明确列出的文件，不带入同目录的旧产物、生成头文件或测试文件。
    manifest = {
        "version": version,
        "abi_version": abi,
        "goos": platform,
        "goarch": arch,
        "rust_target": rust_target,
        "library": library_name,
        "import_library": import_library.name if import_library is not None else None,
    }
    output_dir.mkdir(parents=True, exist_ok=True)
    output = output_dir / f"gofd-native-{platform}-{arch}.zip"
    with zipfile.ZipFile(output, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        archive.write(library, library_name)
        if import_library is not None:
            archive.write(import_library, import_library.name)
        archive.writestr("ofd.h", header)
        archive.write(root / "LICENSE", "LICENSE")
        archive.write(root / "cmd/ofd-shared/PACKAGE.md", "README.md")
        archive.writestr("manifest.json", json.dumps(manifest, ensure_ascii=False, indent=2) + "\n")
    with output.open("rb") as stream:
        digest = hashlib.file_digest(stream, "sha256").hexdigest()
    output.with_suffix(".zip.sha256").write_text(f"{digest}  {output.name}\n")
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--library-dir", required=True, type=Path)
    parser.add_argument("--output-dir", required=True, type=Path)
    parser.add_argument("--platform", required=True)
    parser.add_argument("--arch", required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--verify-native", action="store_true")
    arguments = parser.parse_args()
    try:
        output = package(
            ROOT, arguments.library_dir, arguments.output_dir, arguments.platform,
            arguments.arch, arguments.version, arguments.verify_native,
        )
    except (OSError, ValueError) as error:
        parser.exit(1, f"错误：{error}\n")
    print(output)
    print(output.with_suffix(".zip.sha256"))


if __name__ == "__main__":
    main()
