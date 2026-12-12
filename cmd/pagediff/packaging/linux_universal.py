#!/usr/bin/env python3
"""合并两个 Linux 单架构 ZIP，生成手动选择架构的免安装包。"""

import argparse
from pathlib import Path
import shutil
import struct
import tempfile
import zipfile

from package import DOCUMENTS, ROOT


LINUX_ARCHITECTURES = {
    "amd64": 62,
    "arm64": 183,
}


def verify_linux_executable(path, arch):
    """检查程序是预期的 64 位小端 ELF 架构。"""
    with path.open("rb") as stream:
        header = stream.read(20)
    if len(header) < 20 or header[:4] != b"\x7fELF":
        raise ValueError(f"{path}: 不是有效的 Linux ELF 程序")
    machine = struct.unpack_from("<H", header, 18)[0]
    if header[4] != 2 or header[5] != 1 or machine != LINUX_ARCHITECTURES[arch]:
        raise ValueError(f"{path}: 不是 Linux {arch} 64 位程序")


def package_linux_universal(amd64_zip, arm64_zip, output):
    """从单架构包提取程序，保留随包文档并原子替换输出。"""
    sources = {"amd64": Path(amd64_zip).resolve(), "arm64": Path(arm64_zip).resolve()}
    output = Path(output).resolve()
    if output in sources.values():
        raise ValueError("输出 ZIP 不能覆盖输入 ZIP")
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".pagediff-linux-universal-", dir=output.parent) as temp:
        work = Path(temp)
        folder = work / "PageDiff"
        folder.mkdir()
        for arch, source in sources.items():
            executable = folder / f"pagediff-{arch}"
            with zipfile.ZipFile(source) as archive, \
                 archive.open("PageDiff/pagediff") as original, \
                 executable.open("wb") as target:
                shutil.copyfileobj(original, target)
            verify_linux_executable(executable, arch)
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
    package_linux_universal(args.amd64_zip, args.arm64_zip, args.output)


if __name__ == "__main__":
    main()
