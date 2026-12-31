"""检查发布 ZIP 内的命令行程序和 PageDiff 已关闭 CGO。"""

import argparse
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import zipfile


COMMON_TOOLS = {
    "ofd-analyzer",
    "ofd-archive",
    "ofd-compare",
    "ofd-converter",
    "ofd-creator",
    "ofd-crypt",
    "ofd-invoice",
    "ofd-seal",
    "ofd-server",
    "ofd-signer-demo",
    "ofd-validator",
    "pdf-compare",
}


def verify_binary(binary, platform, arch):
    """读取实际程序的 Go 构建信息，检查平台和 CGO 设置。"""
    result = subprocess.run(
        ["go", "version", "-m", str(binary)], capture_output=True, text=True,
    )
    if result.returncode:
        raise ValueError(f"读取 {binary.name} 的构建信息失败: {result.stderr.strip()}")
    settings = {}
    for line in result.stdout.splitlines():
        fields = line.strip().split(None, 1)
        if len(fields) == 2 and fields[0] == "build":
            key, separator, value = fields[1].partition("=")
            if separator:
                settings[key] = value
    for key, expected in (("CGO_ENABLED", "0"), ("GOOS", platform), ("GOARCH", arch)):
        if settings.get(key) != expected:
            raise ValueError(
                f"{binary.name} 的 {key}={settings.get(key, '缺失')}，期望 {expected}"
            )


def verify_archive(archive_path, name, platform, arch, directory):
    """从实际 ZIP 读取程序，避免只检查打包前的构建目录。"""
    suffix = ".exe" if platform == "windows" else ""
    member = f"PageDiff/pagediff{suffix}" if name == "pagediff" else f"{name}/{name}{suffix}"
    binary = Path(directory) / f"{name}{suffix}"
    with zipfile.ZipFile(archive_path) as archive:
        with archive.open(member) as source, binary.open("wb") as target:
            shutil.copyfileobj(source, target)
    verify_binary(binary, platform, arch)


def verify_release(directory, platform, arch):
    """检查所有工具包，并排除需要 CGO 的阅读器和共享库。"""
    directory = Path(directory)
    suffix = f"-{platform}-{arch}.zip"
    archives = {
        path.name[:-len(suffix)]: path
        for path in directory.glob(f"*{suffix}")
        if path.name[:-len(suffix)] not in {"ofd-viewer", "gofd-native"}
    }
    expected = COMMON_TOOLS | ({"ofd-thumbnailer"} if platform == "linux" else set())
    if platform in {"linux", "windows"}:
        expected = expected | {"pagediff"}
    missing = expected - archives.keys()
    if missing:
        raise ValueError(f"缺少 {platform}/{arch} 发布包: {', '.join(sorted(missing))}")
    with tempfile.TemporaryDirectory(prefix="ofd-release-cgo-") as temporary:
        for name, archive in sorted(archives.items()):
            try:
                verify_archive(archive, name, platform, arch, temporary)
            except (KeyError, OSError, ValueError, zipfile.BadZipFile) as error:
                raise ValueError(f"{archive.name}: {error}") from error
    return len(archives)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--platform", required=True, choices=("linux", "windows", "darwin"))
    parser.add_argument("--arch", required=True, choices=("amd64", "arm64"))
    parser.add_argument("--dist-dir", default="/tmp/ofd/dist")
    args = parser.parse_args()
    try:
        count = verify_release(args.dist_dir, args.platform, args.arch)
    except (OSError, ValueError) as error:
        print(f"发布包 CGO 检查失败: {error}", file=sys.stderr)
        return 1
    print(f"{args.platform}/{args.arch}: 已检查 {count} 个无 CGO 发布包")
    return 0


if __name__ == "__main__":
    sys.exit(main())
