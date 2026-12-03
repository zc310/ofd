#!/usr/bin/env python3
"""生成 PageDiff ZIP；macOS 同时可制作 DMG。"""
import argparse
import os
from pathlib import Path
import plistlib
import shutil
import subprocess
import tempfile
import zipfile

parser = argparse.ArgumentParser()
parser.add_argument("--platform", choices=("darwin", "windows"), required=True)
parser.add_argument("--binary", type=Path, required=True)
parser.add_argument("--icon", type=Path, required=True)
parser.add_argument("--output", type=Path, required=True)
parser.add_argument("--version", required=True)
parser.add_argument("--dmg", type=Path)
args = parser.parse_args()
root = Path(__file__).resolve().parents[3]
args.output.parent.mkdir(parents=True, exist_ok=True)

with tempfile.TemporaryDirectory(prefix=".pagediff-package-", dir=args.output.parent) as temp:
    work = Path(temp)
    stage = work / "content"
    stage.mkdir()
    if args.platform == "darwin":
        app = stage / "PageDiff.app" / "Contents"
        binary = app / "MacOS" / "pagediff"
        binary.parent.mkdir(parents=True)
        resources = app / "Resources"
        resources.mkdir()
        iconset = work / "PageDiff.iconset"
        iconset.mkdir()
        for size in (16, 32, 128, 256, 512):
            for scale in (1, 2):
                name = f"icon_{size}x{size}" + ("@2x" if scale == 2 else "") + ".png"
                subprocess.run(["sips", "-z", str(size * scale), str(size * scale),
                                str(args.icon), "--out", str(iconset / name)],
                               check=True, stdout=subprocess.DEVNULL)
        subprocess.run(["iconutil", "-c", "icns", str(iconset), "-o",
                        str(resources / "PageDiff.icns")], check=True)
        plist = {
            "CFBundleIdentifier": "io.github.zc310.pagediff",
            "CFBundleName": "PageDiff",
            "CFBundleDisplayName": "OFD / PDF 文档对比",
            "CFBundleExecutable": "pagediff",
            "CFBundlePackageType": "APPL",
            "CFBundleIconFile": "PageDiff",
            "CFBundleShortVersionString": args.version,
            "CFBundleVersion": args.version,
            "NSHighResolutionCapable": True,
        }
        with (app / "Info.plist").open("wb") as file:
            plistlib.dump(plist, file)
        folder = stage / "PageDiff.app"
    else:
        folder = stage / "PageDiff"
        folder.mkdir()
        binary = folder / "pagediff.exe"
    shutil.copy2(args.binary, binary)
    binary.chmod(0o755)
    docs = stage / "PageDiff 文档" if args.platform == "darwin" else folder
    docs.mkdir(exist_ok=True)
    for source, name in (("cmd/pagediff/README.md", "README.md"), ("LICENSE", "LICENSE"),
                         ("NOTICE", "NOTICE"), ("THIRD-PARTY-LICENSES", "THIRD-PARTY-LICENSES"),
                         ("internal/cidmap/NOTICE", "ADOBE-GB1-NOTICE")):
        shutil.copy2(root / source, docs / name)
    with zipfile.ZipFile(args.output, "w", zipfile.ZIP_DEFLATED) as archive:
        for item in (folder,) if docs == folder else (folder, docs):
            for path in item.rglob("*"):
                if path.is_file():
                    archive.write(path, path.relative_to(stage))
    if args.dmg:
        if args.platform != "darwin":
            parser.error("DMG 仅支持 macOS")
        args.dmg.parent.mkdir(parents=True, exist_ok=True)
        os.symlink("/Applications", stage / "Applications")
        subprocess.run(["hdiutil", "create", "-volname", "PageDiff", "-srcfolder", str(stage),
                        "-ov", "-format", "UDZO", str(args.dmg.resolve())], check=True)
