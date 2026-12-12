#!/usr/bin/env python3
"""生成 PageDiff ZIP；macOS 使用 MyGo CLI 构建、签名和制作 DMG。"""
import argparse
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import struct
import subprocess
import sys
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[3]
MACOS_MIN_VERSION = "13.0"  # Go 1.27 运行时的 macOS 下限。
MACOS_ARCH = {"amd64": ("x86_64",), "arm64": ("arm64",),
              "universal": ("arm64", "x86_64")}
DOCUMENTS = (
    ("cmd/pagediff/README.md", "README.md"), ("LICENSE", "LICENSE"),
    ("NOTICE", "NOTICE"), ("THIRD-PARTY-LICENSES", "THIRD-PARTY-LICENSES"),
    ("internal/cidmap/NOTICE", "ADOBE-GB1-NOTICE"),
)


def verify_mac_app(app, arch):
    """验证应用元数据、程序架构及完整 bundle 的签名。"""
    subprocess.run(["plutil", "-lint", str(app / "Contents/Info.plist")], check=True)
    info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
    subprocess.run(["lipo", str(app / "Contents/MacOS" / info["CFBundleExecutable"]),
                    "-verify_arch", *MACOS_ARCH[arch]], check=True)
    subprocess.run(["codesign", "--verify", "--strict", "--verbose=2", str(app)], check=True)


def verify_universal_app(app):
    """在非 macOS 主机检查通用 Mach-O 的两个架构。"""
    info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
    binary = app / "Contents/MacOS" / info["CFBundleExecutable"]
    with binary.open("rb") as stream:
        magic, count = struct.unpack(">II", stream.read(8))
        if magic != 0xcafebabe or count != 2:
            raise ValueError("应用程序不是双架构通用 Mach-O")
        architectures = {struct.unpack(">IIIII", stream.read(20))[0] for _ in range(count)}
    if architectures != {0x01000007, 0x0100000c}:
        raise ValueError("应用程序缺少 x86_64 或 arm64 架构")


def zip_mac_app(app, archive_path):
    """在非 macOS 主机保留应用内的文件权限和符号链接。"""
    with zipfile.ZipFile(archive_path, "w", zipfile.ZIP_DEFLATED) as archive:
        for path in sorted(app.rglob("*")):
            name = path.relative_to(app.parent).as_posix()
            if path.is_symlink():
                entry = zipfile.ZipInfo(name)
                entry.create_system = 3
                entry.external_attr = (path.lstat().st_mode << 16)
                archive.writestr(entry, os.readlink(path))
            elif path.is_file():
                archive.write(path, name)


def package_macos(icon, output, version, arch, dmg, go):
    """临时配置只负责接入版本、图标和文档，应用与 DMG 均交由 MyGo 制作。"""
    if arch not in MACOS_ARCH:
        raise ValueError("macOS 应用需要指定 amd64、arm64 或 universal 架构")
    if sys.platform != "darwin" and (arch != "universal" or dmg):
        raise ValueError("非 macOS 主机仅支持通用架构 ZIP")
    match = re.fullmatch(r"v?(\d+\.\d+\.\d+)(?:[-+][0-9A-Za-z.+-]+)?", version)
    if not match:
        raise ValueError("macOS 应用版本需要 major.minor.patch，可带预发布标签")
    numeric_version = match[1]
    version = version.removeprefix("v")
    # CLI 与项目依赖使用相同版本，避免另外维护工具版本号。
    mygo_version = re.search(r"^\s*github\.com/egoist/mygo\s+(\S+)",
                             (ROOT / "go.mod").read_text(), re.MULTILINE)[1]
    go = shutil.which(go)
    if not go:
        raise FileNotFoundError("找不到 Go 编译器")
    output = Path(output).resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".pagediff-mygo-", dir=output.parent) as temp:
        work = Path(temp)
        docs = work / "resources/Documentation"
        docs.mkdir(parents=True)
        for source, name in DOCUMENTS:
            shutil.copy2(ROOT / source, docs / name)
        config = {
            "name": "PageDiff", "slug": "pagediff",
            "identifier": "io.github.zc310.pagediff", "version": version,
            "main": str(ROOT / "cmd/pagediff"), "icon": str(Path(icon).resolve()),
            "macos": {
                "minimumSystemVersion": MACOS_MIN_VERSION,
                "infoPlist": {
                    "CFBundleVersion": numeric_version,
                    "CFBundleShortVersionString": numeric_version,
                    "CFBundleSupportedPlatforms": ["MacOSX"],
                    "LSArchitecturePriority": list(MACOS_ARCH[arch]),
                },
            },
        }
        (work / "mygo.json").write_text(json.dumps(config), encoding="utf-8")
        # 临时配置通过 workspace 引用源码，不往源码目录写配置或生成文件。
        env = {**os.environ, "GOWORK": "off", "CGO_ENABLED": "0",
               "PATH": str(Path(go).parent) + os.pathsep + os.environ.get("PATH", "")}
        subprocess.run([go, "work", "init", str(ROOT)], cwd=work, env=env, check=True)
        env["GOWORK"] = str(work / "go.work")
        env["MYGO_LDFLAGS"] = (
            env.get("MYGO_LDFLAGS", "") +
            f" -X github.com/zc310/ofd/internal/version.Version={version}"
        ).strip()
        command = [
            go, "run", f"github.com/egoist/mygo/cmd/mygo@{mygo_version}",
            "build", "-platform", f"darwin/{arch}", "-sign", "-",
            "-o", str(work / "built"),
        ]
        if not dmg:
            command.append("-skip-dmg")
        subprocess.run([*command, str(work)], cwd=ROOT, env=env, check=True)
        built = work / "built" / f"darwin-{arch}"
        app = built / "PageDiff.app"
        archive_path = work / "package.zip"
        if sys.platform == "darwin":
            verify_mac_app(app, arch)
            # ditto 保留 MyGo 应用包的权限、符号链接和资源信息。
            subprocess.run(["ditto", "-c", "-k", "--sequesterRsrc", "--keepParent",
                            str(app), str(archive_path)], check=True)
        else:
            verify_universal_app(app)
            zip_mac_app(app, archive_path)
        if dmg:
            suffix = "" if arch == "universal" else f"-{arch}"
            image = built / f"pagediff-{version}{suffix}.dmg"
            subprocess.run(["hdiutil", "verify", str(image)], check=True)
            mount = work / "mounted"
            mount.mkdir()
            subprocess.run(["hdiutil", "attach", "-readonly", "-nobrowse",
                            "-mountpoint", str(mount), str(image)], check=True)
            try:
                verify_mac_app(mount / "PageDiff.app", arch)
                if not (mount / "Applications").is_symlink():
                    raise ValueError("DMG 缺少 Applications 入口")
            finally:
                subprocess.run(["hdiutil", "detach", str(mount)], check=True)
            dmg = Path(dmg).resolve()
            dmg.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(image, dmg)
        archive_path.replace(output)


def package(platform, binary, icon, output, version, arch=None, dmg=None, go="go"):
    if dmg and platform != "darwin":
        raise ValueError("DMG 仅支持 macOS")
    if platform == "darwin":
        package_macos(icon, output, version, arch, dmg, go)
        return
    output = Path(output).resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".pagediff-package-", dir=output.parent) as temp:
        work = Path(temp)
        stage = work / "content"
        stage.mkdir()
        folder = stage / "PageDiff"
        folder.mkdir()
        executable = folder / ("pagediff.exe" if platform == "windows" else "pagediff")
        shutil.copy2(binary, executable)
        executable.chmod(0o755)
        for source, name in DOCUMENTS:
            shutil.copy2(ROOT / source, folder / name)
        archive_path = work / "package.zip"
        with zipfile.ZipFile(archive_path, "w", zipfile.ZIP_DEFLATED) as archive:
            for path in folder.rglob("*"):
                if path.is_file():
                    archive.write(path, path.relative_to(stage))
        archive_path.replace(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--platform", choices=("linux", "darwin", "windows"), required=True)
    parser.add_argument("--arch", help="macOS 必须为 amd64、arm64 或 universal")
    parser.add_argument("--binary", type=Path, help="Linux / Windows 已编译程序")
    parser.add_argument("--go", default="go", help="macOS MyGo 构建使用的 Go 编译器")
    parser.add_argument("--icon", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--dmg", type=Path)
    args = parser.parse_args()
    if args.platform == "darwin" and args.arch is None:
        parser.error("macOS 应用需要 --arch")
    if args.dmg and args.platform != "darwin":
        parser.error("DMG 仅支持 macOS")
    if args.platform != "darwin" and args.binary is None:
        parser.error("Linux / Windows 需要 --binary")
    package(args.platform, args.binary, args.icon, args.output, args.version,
            args.arch, args.dmg, args.go)


if __name__ == "__main__":
    main()
