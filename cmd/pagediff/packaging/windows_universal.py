#!/usr/bin/env python3
"""合并两个 Windows 单架构 ZIP，生成手动选择架构的免安装包。"""

import argparse
from pathlib import Path
import shutil
import struct
import tempfile
import zipfile

from package import DOCUMENTS, ROOT


WINDOWS_ARCHITECTURES = {
    "amd64": 0x8664,
    "arm64": 0xaa64,
}


def verify_windows_executable(path, arch):
    """检查 EXE 是预期的 64 位架构和图形程序子系统。"""
    with path.open("rb") as stream:
        dos = stream.read(64)
        if len(dos) < 64 or dos[:2] != b"MZ":
            raise ValueError(f"{path}: 不是有效的 Windows EXE")
        offset = struct.unpack_from("<I", dos, 0x3c)[0]
        stream.seek(offset)
        header = stream.read(94)
    if len(header) < 94 or header[:4] != b"PE\0\0":
        raise ValueError(f"{path}: 缺少有效的 PE 文件头")
    machine = struct.unpack_from("<H", header, 4)[0]
    optional_size = struct.unpack_from("<H", header, 20)[0]
    magic = struct.unpack_from("<H", header, 24)[0]
    subsystem = struct.unpack_from("<H", header, 92)[0]
    if machine != WINDOWS_ARCHITECTURES[arch] or magic != 0x20b:
        raise ValueError(f"{path}: 不是 Windows {arch} 程序")
    if optional_size < 70 or subsystem != 2:
        raise ValueError(f"{path}: 不是 Windows 图形程序")


def package_windows_universal(amd64_zip, arm64_zip, output):
    """从单架构包提取程序，保留随包文档并原子替换输出。"""
    sources = {"amd64": Path(amd64_zip).resolve(), "arm64": Path(arm64_zip).resolve()}
    output = Path(output).resolve()
    if output in sources.values():
        raise ValueError("输出 ZIP 不能覆盖输入 ZIP")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".pagediff-universal-", dir=output.parent) as temp:
        work = Path(temp)
        folder = work / "PageDiff"
        folder.mkdir()
        for arch, source in sources.items():
            executable = folder / f"pagediff-{arch}.exe"
            with zipfile.ZipFile(source) as archive, \
                 archive.open("PageDiff/pagediff.exe") as original, \
                 executable.open("wb") as target:
                shutil.copyfileobj(original, target)
            verify_windows_executable(executable, arch)
            executable.chmod(0o755)
        for source, name in DOCUMENTS:
            shutil.copy2(ROOT / source, folder / name)
        archive_path = work / "package.zip"
        with zipfile.ZipFile(archive_path, "w", zipfile.ZIP_DEFLATED) as archive:
            for path in folder.iterdir():
                archive.write(path, path.relative_to(work))
        archive_path.replace(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--amd64-zip", type=Path, required=True)
    parser.add_argument("--arm64-zip", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    package_windows_universal(args.amd64_zip, args.arm64_zip, args.output)


if __name__ == "__main__":
    main()
