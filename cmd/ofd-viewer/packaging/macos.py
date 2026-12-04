#!/usr/bin/env python3
"""修正 Gio macOS 应用包，并验证 DMG 中的应用签名及启动。"""

import argparse
from pathlib import Path
import plistlib
import re
import subprocess
import sys
import tempfile


MACOS_MIN_VERSION = "13.0"
MACOS_ARCH = {"amd64": "x86_64", "arm64": "arm64"}


def verify_minimum_os(binary):
    # runner 本身为 macOS 26，仅在 runner 上能启动不足以证明兼容旧系统。
    result = subprocess.run(["xcrun", "vtool", "-show-build", str(binary)], check=True,
                            capture_output=True, text=True)
    versions = re.findall(r"\bminos\s+(\d+)\.(\d+)(?:\.(\d+))?", result.stdout)
    if not versions:
        raise ValueError("无法读取 Mach-O 的最低 macOS 版本")
    maximum = tuple(map(int, MACOS_MIN_VERSION.split("."))) + (0,)
    if any(tuple(int(part or 0) for part in version) > maximum for version in versions):
        raise ValueError(f"程序要求的 macOS 版本高于 {MACOS_MIN_VERSION}：{versions}")


def prepare_app(app, version):
    match = re.fullmatch(r"(\d+\.\d+\.\d+)(?:[-+][0-9A-Za-z.+-]+)?", version)
    if not match:
        raise ValueError("应用版本需要 major.minor.patch，可带预发布标签")
    plist = app / "Contents/Info.plist"
    info = plistlib.loads(plist.read_bytes())
    # gogio v0.10.3 写入 BNDL；LaunchServices 启动的应用应为 APPL。
    info.update({
        "CFBundlePackageType": "APPL",
        "CFBundleShortVersionString": match[1],
        "CFBundleVersion": match[1],
        "CFBundleSupportedPlatforms": ["MacOSX"],
        "LSMinimumSystemVersion": MACOS_MIN_VERSION,
    })
    plist.write_bytes(plistlib.dumps(info))
    # 元数据修改完成后再签整个 bundle，不能只依赖 Go 链接器的二进制签名。
    subprocess.run(["codesign", "--force", "--sign", "-", str(app)], check=True)


def verify_app(app, arch, version):
    plist = app / "Contents/Info.plist"
    subprocess.run(["plutil", "-lint", str(plist)], check=True)
    info = plistlib.loads(plist.read_bytes())
    if info["CFBundlePackageType"] != "APPL":
        raise ValueError("OFD Viewer 必须是 APPL 应用包")
    if info["LSMinimumSystemVersion"] != MACOS_MIN_VERSION:
        raise ValueError("应用的 macOS 最低版本不匹配")
    binary = app / "Contents/MacOS" / info["CFBundleExecutable"]
    subprocess.run(["lipo", str(binary), "-verify_arch", MACOS_ARCH[arch]], check=True)
    verify_minimum_os(binary)
    subprocess.run(["codesign", "--verify", "--strict", "--verbose=2", str(app)], check=True)
    result = subprocess.run([str(binary), "--version"], check=True,
                            capture_output=True, text=True, timeout=30)
    if result.stdout.strip() != version:
        raise ValueError(f"应用版本不匹配：{result.stdout!r}")
    return binary


def verify_startup(binary):
    # --version 不创建窗口，另行运行 GUI 路径以捕捉初始化失败或闪退。
    with subprocess.Popen([str(binary)], stdout=subprocess.PIPE,
                          stderr=subprocess.STDOUT, text=True) as process:
        try:
            output, _ = process.communicate(timeout=10)
        except subprocess.TimeoutExpired:
            process.terminate()
            try:
                process.communicate(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.communicate()
        else:
            raise RuntimeError(f"OFD Viewer 启动后退出（{process.returncode}）：\n{output}")


def verify_dmg(image, arch, version):
    subprocess.run(["hdiutil", "verify", str(image)], check=True)
    with tempfile.TemporaryDirectory(prefix="ofd-viewer-verify-") as temp:
        mount = Path(temp) / "mounted"
        mount.mkdir()
        subprocess.run(["hdiutil", "attach", "-readonly", "-nobrowse",
                        "-mountpoint", str(mount), str(image)], check=True)
        try:
            if not (mount / "Applications").is_symlink():
                raise ValueError("DMG 缺少 Applications 入口")
            binary = verify_app(mount / "OFD Viewer.app", arch, version)
            verify_startup(binary)
        finally:
            subprocess.run(["hdiutil", "detach", str(mount)], check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument("--app", type=Path, help="修正、签名并验证应用包")
    source.add_argument("--dmg", type=Path, help="挂载并验证最终 DMG")
    parser.add_argument("--arch", required=True, choices=MACOS_ARCH)
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    if sys.platform != "darwin":
        parser.error("应用签名及 DMG 启动验证需要 macOS")
    if args.app:
        prepare_app(args.app, args.version)
        verify_app(args.app, args.arch, args.version)
    else:
        verify_dmg(args.dmg, args.arch, args.version)
