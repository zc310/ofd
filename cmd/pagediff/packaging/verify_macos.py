#!/usr/bin/env python3
"""在 macOS 上检查解压后的 PageDiff ZIP，并确认 GUI 启动后没有立即退出。"""

import argparse
from pathlib import Path
import plistlib
import subprocess
import sys
import tempfile

from package import verify_mac_app


def verify_zip(archive, arch, version):
    archive = Path(archive).resolve()
    with tempfile.TemporaryDirectory(prefix=".pagediff-verify-", dir=archive.parent) as temp:
        work = Path(temp)
        # ditto 保留 ZIP 中的执行权限和 bundle 布局。
        subprocess.run(["ditto", "-x", "-k", str(archive), str(work)], check=True)
        app = work / "PageDiff.app"
        verify_mac_app(app, arch)
        info = plistlib.loads((app / "Contents/Info.plist").read_bytes())
        binary = app / "Contents/MacOS" / info["CFBundleExecutable"]
        result = subprocess.run([str(binary), "--version"], check=True,
                                capture_output=True, text=True, timeout=30)
        if result.stdout.strip() != "PageDiff v" + version:
            raise RuntimeError(f"应用版本不匹配：{result.stdout!r}")
        # 运行实际 GUI 路径，捕捉初始化、动态库和绘制后端导致的启动失败。
        with subprocess.Popen([str(binary)], stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, text=True) as process:
            try:
                output, _ = process.communicate(timeout=5)
            except subprocess.TimeoutExpired:
                process.terminate()
                try:
                    process.communicate(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.communicate()
            else:
                raise RuntimeError(f"PageDiff 启动后立即退出（{process.returncode}）：\n{output}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--zip", required=True, type=Path)
    parser.add_argument("--arch", required=True, choices=("amd64", "arm64", "universal"))
    parser.add_argument("--version", required=True)
    args = parser.parse_args()
    if sys.platform != "darwin":
        parser.error("解压、签名校验及 GUI 启动检查需要 macOS")
    verify_zip(args.zip, args.arch, args.version)
