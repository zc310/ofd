#!/usr/bin/env python3
"""生成 PageDiff ZIP；macOS 对应用做 ad-hoc 签名，并可制作、验证 DMG。"""
import argparse
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[3]
MACOS_MIN_VERSION = "13.0"  # Go 1.27 运行时的 macOS 下限。
MACOS_ARCH = {"amd64": "x86_64", "arm64": "arm64"}


def verify_mac_app(app, arch):
    """验证应用元数据、程序架构及完整 bundle 的签名。"""
    subprocess.run(["plutil", "-lint", str(app / "Contents/Info.plist")], check=True)
    subprocess.run(["lipo", "-verify_arch", MACOS_ARCH[arch],
                    str(app / "Contents/MacOS/pagediff")], check=True)
    subprocess.run(["codesign", "--verify", "--strict", "--verbose=2", str(app)], check=True)


def package(platform, binary, icon, output, version, arch=None, dmg=None):
    if dmg and platform != "darwin":
        raise ValueError("DMG 仅支持 macOS")
    if platform == "darwin":
        if arch not in MACOS_ARCH:
            raise ValueError("macOS 应用需要指定 amd64 或 arm64 架构")
        # Apple 的版本字段只接受数字版本，不直接写入预发布标签。
        match = re.fullmatch(r"v?(\d+\.\d+\.\d+)(?:[-+][0-9A-Za-z.+-]+)?", version)
        if not match:
            raise ValueError("macOS 应用版本需要 major.minor.patch，可带预发布标签")
        numeric_version = match[1]
    output = Path(output).resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".pagediff-package-", dir=output.parent) as temp:
        work = Path(temp)
        stage = work / "content"
        stage.mkdir()
        if platform == "darwin":
            folder = stage / "PageDiff.app"
            app = folder / "Contents"
            executable = app / "MacOS" / "pagediff"
            executable.parent.mkdir(parents=True)
            resources = app / "Resources"
            resources.mkdir()
            iconset = work / "PageDiff.iconset"
            iconset.mkdir()
            for size in (16, 32, 128, 256, 512):
                for scale in (1, 2):
                    name = f"icon_{size}x{size}" + ("@2x" if scale == 2 else "") + ".png"
                    subprocess.run(["sips", "-z", str(size * scale), str(size * scale),
                                    str(icon), "--out", str(iconset / name)],
                                   check=True, stdout=subprocess.DEVNULL)
            subprocess.run(["iconutil", "-c", "icns", str(iconset), "-o",
                            str(resources / "PageDiff.icns")], check=True)
            plist = {
                "CFBundleIdentifier": "io.github.zc310.pagediff",
                "CFBundleName": "PageDiff",
                "CFBundleDisplayName": "OFD / PDF 文档对比",
                "CFBundleExecutable": "pagediff",
                "CFBundlePackageType": "APPL",
                "CFBundleInfoDictionaryVersion": "6.0",
                "CFBundleIconFile": "PageDiff.icns",
                "CFBundleShortVersionString": numeric_version,
                "CFBundleVersion": numeric_version,
                "LSMinimumSystemVersion": MACOS_MIN_VERSION,
                "NSPrincipalClass": "NSApplication",
                "CFBundleSupportedPlatforms": ["MacOSX"],
                "LSArchitecturePriority": [MACOS_ARCH[arch]],
                "NSHighResolutionCapable": True,
            }
            (app / "Info.plist").write_bytes(plistlib.dumps(plist))
            (app / "PkgInfo").write_bytes(b"APPL????")
        else:
            folder = stage / "PageDiff"
            folder.mkdir()
            executable = folder / ("pagediff.exe" if platform == "windows" else "pagediff")
        shutil.copy2(binary, executable)
        executable.chmod(0o755)
        docs = stage / "PageDiff 文档" if platform == "darwin" else folder
        docs.mkdir(exist_ok=True)
        for source, name in (("cmd/pagediff/README.md", "README.md"), ("LICENSE", "LICENSE"),
                             ("NOTICE", "NOTICE"), ("THIRD-PARTY-LICENSES", "THIRD-PARTY-LICENSES"),
                             ("internal/cidmap/NOTICE", "ADOBE-GB1-NOTICE")):
            shutil.copy2(ROOT / source, docs / name)
        if platform == "darwin":
            # Go 链接器对单个 Mach-O 的签名不能代替完整应用包的资源签名。
            subprocess.run(["codesign", "--force", "--sign", "-", str(folder)], check=True)
            verify_mac_app(folder, arch)
        archive_path = work / "package.zip"
        with zipfile.ZipFile(archive_path, "w", zipfile.ZIP_DEFLATED) as archive:
            for item in (folder,) if docs == folder else (folder, docs):
                for path in item.rglob("*"):
                    if path.is_file():
                        archive.write(path, path.relative_to(stage))
        if dmg:
            dmg = Path(dmg).resolve()
            dmg.parent.mkdir(parents=True, exist_ok=True)
            os.symlink("/Applications", stage / "Applications")
            subprocess.run(["hdiutil", "create", "-volname", "PageDiff", "-srcfolder", str(stage),
                            "-ov", "-format", "UDZO", str(dmg)], check=True)
            subprocess.run(["hdiutil", "verify", str(dmg)], check=True)
            mount = work / "mounted"
            mount.mkdir()
            subprocess.run(["hdiutil", "attach", "-readonly", "-nobrowse",
                            "-mountpoint", str(mount), str(dmg)], check=True)
            try:
                verify_mac_app(mount / "PageDiff.app", arch)
                if not (mount / "Applications").is_symlink():
                    raise ValueError("DMG 缺少 Applications 入口")
            finally:
                subprocess.run(["hdiutil", "detach", str(mount)], check=True)
        archive_path.replace(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--platform", choices=("linux", "darwin", "windows"), required=True)
    parser.add_argument("--arch", help="macOS 必须为 amd64 或 arm64")
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--icon", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--version", required=True)
    parser.add_argument("--dmg", type=Path)
    args = parser.parse_args()
    if args.platform == "darwin" and args.arch is None:
        parser.error("macOS 应用需要 --arch")
    if args.dmg and args.platform != "darwin":
        parser.error("DMG 仅支持 macOS")
    package(args.platform, args.binary, args.icon, args.output, args.version, args.arch, args.dmg)


if __name__ == "__main__":
    main()
