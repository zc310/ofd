"""校验发行版本，并构建、验证、发布 gofd 的 PyPI 包。

发布包是带平台标签的 wheel：共享库放在 gofd/native/ 下，包装层按该路径加载。
原生库不从 PyPI 编译，而是从与 tag 同版本的 GitHub Release 原生 ZIP 中取得。
"""

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import tomllib
import urllib.error
import urllib.parse
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[2]
PACKAGE_NAME = "gofd"
USER_AGENT = "zc310-ofd-release (https://github.com/zc310/ofd)"

# platform 名为 GitHub Release 原生包名；wheel 标签必须与 pip 的兼容标签一致。
# Linux 原生包基于 Ubuntu 24.04/glibc，实际符号上限为 GLIBC_2.34。
PLATFORMS = {
    "linux-amd64": ("libofd.so", "manylinux_2_34_x86_64"),
    "linux-arm64": ("libofd.so", "manylinux_2_34_aarch64"),
    "darwin-amd64": ("libofd.dylib", "macosx_13_0_x86_64"),
    "darwin-arm64": ("libofd.dylib", "macosx_13_0_arm64"),
    "windows-amd64": ("libofd.dll", "win_amd64"),
    "windows-arm64": ("libofd.dll", "win_arm64"),
}
# Windows 运行时 DLL 依赖尚未在 CI 中验证，暂不发布 Windows wheel。
DEFAULT_PLATFORMS = ("linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64")


def makefile_version(root):
    match = re.search(
        r"^VERSION\s*\?=\s*(\S+)\s*$",
        (root / "Makefile").read_text(encoding="utf-8"),
        re.MULTILINE,
    )
    if not match:
        raise ValueError("Makefile 中缺少 VERSION")
    return match[1]


def package_version(root):
    pyproject = root / "bindings/python/pyproject.toml"
    metadata = tomllib.loads(pyproject.read_text(encoding="utf-8"))
    version = metadata["project"]["version"]
    if not isinstance(version, str) or not version:
        raise ValueError("pyproject.toml 缺少有效的 project.version")
    return version


def module_version(root):
    source = (root / "bindings/python/src/gofd/__init__.py").read_text(encoding="utf-8")
    match = re.search(r'^__version__\s*=\s*"([^"]+)"', source, re.MULTILINE)
    if not match:
        raise ValueError("gofd/__init__.py 缺少 __version__")
    return match[1]


def release_version(root, tag):
    """Makefile 是发行版本来源；tag、pyproject 和模块版本必须一致。"""
    version = makefile_version(root)
    if tag != f"v{version}":
        raise ValueError(f"tag {tag!r} 与 Makefile VERSION={version} 不一致")
    if package_version(root) != version:
        raise ValueError("pyproject.toml 版本与 Makefile 不一致")
    if module_version(root) != version:
        raise ValueError("gofd.__version__ 与 Makefile 不一致")
    return version


def wheel_filename(version, platform):
    return f"{PACKAGE_NAME}-{version}-py3-none-{PLATFORMS[platform][1]}.whl"


def github_release(tag):
    encoded_tag = urllib.parse.quote(tag, safe="")
    headers = {"User-Agent": USER_AGENT, "Accept": "application/vnd.github+json"}
    token = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    if token:
        headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(
        f"https://api.github.com/repos/zc310/ofd/releases/tags/{encoded_tag}",
        headers=headers,
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            return json.load(response)
    except urllib.error.HTTPError as error:
        raise RuntimeError(f"查询 GitHub Release {tag} 失败：HTTP {error.code}") from error
    except urllib.error.URLError as error:
        raise RuntimeError(f"查询 GitHub Release {tag} 失败：{error.reason}") from error


def require_native_assets(tag, platforms):
    """所选平台的原生 ZIP 和校验文件必须已在公开 Release 中可用。"""
    release = github_release(tag)
    assets = {asset["name"]: asset for asset in release.get("assets", [])}
    required = set()
    for platform in platforms:
        archive = f"gofd-native-{platform}.zip"
        required.add(archive)
        required.add(archive + ".sha256")
    if release.get("draft") or required - set(assets):
        missing = ", ".join(sorted(required - set(assets)))
        raise ValueError(f"GitHub Release 尚未公开或原生包不完整：{missing}")
    return {
        platform: assets[f"gofd-native-{platform}.zip"]["browser_download_url"]
        for platform in platforms
    }


def download(url, destination):
    request = urllib.request.Request(url, headers={"User-Agent": USER_AGENT})
    with urllib.request.urlopen(request, timeout=180) as response, destination.open("wb") as output:
        shutil.copyfileobj(response, output)


def verify_checksum(asset_url, archive):
    checksum_url = asset_url + ".sha256"
    request = urllib.request.Request(checksum_url, headers={"User-Agent": USER_AGENT})
    with urllib.request.urlopen(request, timeout=30) as response:
        content = response.read().decode("ascii").strip()
    expected = content.split()[0]
    actual = hashlib.file_digest(archive.open("rb"), "sha256").hexdigest()
    if actual != expected:
        raise ValueError(f"原生包校验失败：{archive.name}")


def extract_library(archive, platform, destination):
    library_name = PLATFORMS[platform][0]
    with zipfile.ZipFile(archive) as zip_archive:
        names = set(zip_archive.namelist())
        if library_name not in names:
            raise ValueError(f"原生包缺少共享库：{library_name}")
        with zip_archive.open(library_name) as source, (destination / library_name).open("wb") as target:
            shutil.copyfileobj(source, target)
    return destination / library_name


def build_wheel(root, platform, library, output_dir, version):
    """把共享库放进包内 native 目录并构建平台 wheel。"""
    if platform not in PLATFORMS:
        raise ValueError(f"不支持的平台：{platform}")
    library_name, wheel_tag = PLATFORMS[platform]
    output_dir = output_dir.resolve()
    output_dir.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="gofd-pypi-build-") as temporary:
        package = Path(temporary) / "package"
        shutil.copytree(
            root / "bindings/python", package,
            ignore=shutil.ignore_patterns(
                "build", "*.egg-info", "__pycache__", ".venv", ".pytest_cache",
                ".ruff_cache", "dist",
            ),
        )
        # 旧 tag 带有无效分类；仅修正构建副本，允许用新发布工具补发原版本。
        pyproject = package / "pyproject.toml"
        content = pyproject.read_text(encoding="utf-8")
        content = content.replace(
            "Topic :: Multimedia :: Graphics :: Conversion",
            "Topic :: Multimedia :: Graphics :: Graphics Conversion",
        )
        pyproject.write_text(content, encoding="utf-8")
        native = package / "src/gofd/native"
        native.mkdir(parents=True, exist_ok=True)
        shutil.copy2(library, native / library_name)
        license_source = root / "LICENSE"
        if license_source.is_file():
            shutil.copy2(license_source, package / "LICENSE")

        env = os.environ.copy()
        env["GOFD_WHEEL_PLATFORM"] = wheel_tag
        if importlib.util.find_spec("build") is not None:
            command = [
                sys.executable, "-m", "build", "--wheel",
                "--outdir", str(output_dir), str(package),
            ]
            cwd = package
        else:
            # 无 build 模块时直接用 setuptools 后端，便于本地验证。
            command = [
                sys.executable, "-c",
                f"import setuptools.build_meta as backend; backend.build_wheel({str(output_dir)!r})",
            ]
            cwd = package
        subprocess.run(command, cwd=cwd, env=env, check=True)

    wheel = output_dir / wheel_filename(version, platform)
    if not wheel.is_file():
        raise ValueError(f"构建产物缺失：{wheel.name}")
    verify_wheel(wheel, platform, version)
    return wheel


def verify_wheel(wheel, platform, version):
    library_name, wheel_tag = PLATFORMS[platform]
    with zipfile.ZipFile(wheel) as archive:
        names = set(archive.namelist())
        expected_library = f"{PACKAGE_NAME}/native/{library_name}"
        if expected_library not in names:
            raise ValueError(f"wheel 缺少共享库：{expected_library}")
        dist_info = f"{PACKAGE_NAME}-{version}.dist-info"
        metadata = archive.read(f"{dist_info}/METADATA").decode("utf-8")
        wheel_metadata = archive.read(f"{dist_info}/WHEEL").decode("utf-8")
    if f"Version: {version}" not in metadata:
        raise ValueError("wheel 元数据版本不一致")
    if f"Tag: py3-none-{wheel_tag}" not in wheel_metadata:
        raise ValueError(f"wheel 平台标签不是 py3-none-{wheel_tag}")


def published_files(version):
    """只有明确的 404 才表示未发布；网络、限流或服务端错误均中止流程。"""
    request = urllib.request.Request(
        f"https://pypi.org/pypi/{PACKAGE_NAME}/{version}/json",
        headers={"User-Agent": USER_AGENT},
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            payload = json.load(response)
    except urllib.error.HTTPError as error:
        if error.code == 404:
            return set()
        raise RuntimeError(f"查询 {PACKAGE_NAME} {version} 失败：HTTP {error.code}") from error
    except urllib.error.URLError as error:
        raise RuntimeError(f"查询 {PACKAGE_NAME} {version} 失败：{error.reason}") from error
    return {item["filename"] for item in payload.get("urls", [])}


def package(root, platform, library, output_dir):
    version = package_version(root)
    wheel = build_wheel(root, platform, library, output_dir, version)
    print(wheel)
    print(f"平台标签：{PLATFORMS[platform][1]}")


def publish(root, tag, dry_run, platform_names):
    platforms = tuple(platform_names)
    for platform in platforms:
        if platform not in PLATFORMS:
            raise ValueError(f"不支持的平台：{platform}")
    version = release_version(root, tag)
    existing = published_files(version)
    needed = [
        platform for platform in platforms
        if wheel_filename(version, platform) not in existing
    ]
    if not needed:
        print(f"跳过 {PACKAGE_NAME} {version}：所需 wheel 均已存在", flush=True)
        return
    assets = require_native_assets(tag, needed)
    temporary = Path(tempfile.mkdtemp(prefix="gofd-pypi-publish-"))
    try:
        native_dir = temporary / "native"
        output_dir = temporary / "wheels"
        native_dir.mkdir()
        output_dir.mkdir()
        wheels = []
        for platform in needed:
            archive = native_dir / f"gofd-native-{platform}.zip"
            download(assets[platform], archive)
            verify_checksum(assets[platform], archive)
            library = extract_library(archive, platform, native_dir)
            wheel = build_wheel(root, platform, library, output_dir, version)
            wheels.append(wheel)
            print(f"已构建 {wheel.name}", flush=True)
        if dry_run:
            print("dry-run：跳过上传；计划上传：" + ", ".join(wheel.name for wheel in wheels), flush=True)
            return
        token = os.environ.get("PYPI_API_TOKEN")
        if not token:
            raise ValueError("请配置环境变量 PYPI_API_TOKEN")
        if importlib.util.find_spec("twine") is None:
            raise ValueError("发布需要 twine；请先安装 python3 -m pip install twine")
        env = os.environ.copy()
        env["TWINE_USERNAME"] = "__token__"
        env["TWINE_PASSWORD"] = token
        command = [
            sys.executable, "-m", "twine", "upload", "--skip-existing", "--verbose",
            *(str(wheel) for wheel in wheels),
        ]
        subprocess.run(command, env=env, check=True)
    finally:
        shutil.rmtree(temporary, ignore_errors=True)


def parse_platforms(value):
    platforms = tuple(part.strip() for part in value.split(",") if part.strip())
    if not platforms:
        raise ValueError("至少需要一个平台")
    return platforms


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("check", "package", "dry-run", "publish"))
    parser.add_argument("--tag", required=True)
    parser.add_argument("--root", type=Path, default=ROOT, help="发行源码目录，默认使用脚本所在仓库")
    parser.add_argument("--platform", help="package 命令的平台")
    parser.add_argument("--library", type=Path, help="package 命令的共享库文件")
    parser.add_argument("--output-dir", type=Path, help="package 命令的 wheel 输出目录")
    parser.add_argument(
        "--platforms", default=",".join(DEFAULT_PLATFORMS),
        help="publish/dry-run 的平台列表，逗号分隔",
    )
    arguments = parser.parse_args()
    try:
        root = arguments.root.resolve()
        if arguments.command == "check":
            version = release_version(root, arguments.tag)
            print(f"发行版本检查通过：{version}")
        elif arguments.command == "package":
            if not arguments.platform or not arguments.library or not arguments.output_dir:
                raise ValueError("package 需要 --platform、--library 和 --output-dir")
            package(root, arguments.platform, arguments.library, arguments.output_dir)
        else:
            publish(root, arguments.tag, arguments.command == "dry-run", parse_platforms(arguments.platforms))
    except (ValueError, KeyError, OSError, RuntimeError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"错误：{error}\n")


if __name__ == "__main__":
    main()
