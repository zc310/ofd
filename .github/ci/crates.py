"""校验 tag 对应的 Rust 版本，并按依赖顺序发布尚不存在的 crate 版本。"""

import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import subprocess
import tomllib
import urllib.error
import urllib.request
import urllib.parse


ROOT = Path(__file__).resolve().parents[2]
PACKAGES = (("gofd-sys", "ofd-sys"), ("gofd", "ofd"))
NATIVE_PLATFORMS = (
    "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64",
    "windows-amd64", "windows-arm64",
)


def release_version(root, tag):
    """Makefile 是发行版本来源，tag、两个 crate 和锁文件必须一致。"""
    match = re.search(
        r"^VERSION\s*\?=\s*(\S+)\s*$",
        (root / "Makefile").read_text(),
        re.MULTILINE,
    )
    if not match:
        raise ValueError("Makefile 中缺少 VERSION")
    version = match[1]
    if tag != f"v{version}":
        raise ValueError(f"tag {tag!r} 与 Makefile VERSION={version} 不一致")
    directory = root / "bindings" / "rust"
    workspace = tomllib.loads((directory / "Cargo.toml").read_text())
    if workspace["workspace"]["package"]["version"] != version:
        raise ValueError("Rust workspace 版本与 Makefile 不一致")
    lock = tomllib.loads((directory / "Cargo.lock").read_text())
    locked = {package["name"]: package["version"] for package in lock["package"]}
    for name, member in PACKAGES:
        manifest = tomllib.loads((directory / member / "Cargo.toml").read_text())
        package = manifest["package"]
        if package["name"] != name or package["version"] != {"workspace": True}:
            raise ValueError(f"{name} 必须使用 workspace 发行版本")
        if locked.get(name) != version:
            raise ValueError(f"Cargo.lock 中 {name} 的版本不一致")
        if name == "gofd":
            dependency = manifest["dependencies"]["gofd-sys"]
            if dependency["version"] != version:
                raise ValueError("gofd 的 gofd-sys 依赖版本与发行版本不一致")
    return version


def published(name, version):
    """只有明确的 404 才表示未发布；网络、限流或服务端错误均中止流程。"""
    request = urllib.request.Request(
        f"https://crates.io/api/v1/crates/{name}/{version}",
        headers={"User-Agent": "zc310-ofd-release (https://github.com/zc310/ofd)"},
    )
    try:
        with urllib.request.urlopen(request, timeout=30):
            return True
    except urllib.error.HTTPError as error:
        if error.code == 404:
            return False
        raise RuntimeError(f"查询 {name} {version} 失败：HTTP {error.code}") from error
    except urllib.error.URLError as error:
        raise RuntimeError(f"查询 {name} {version} 失败：{error.reason}") from error


def require_native_assets(tag):
    """Rust 包发布前，配套原生库及下载校验文件必须已在公开 Release 中可用。"""
    encoded_tag = urllib.parse.quote(tag, safe="")
    headers = {"User-Agent": "zc310-ofd-release", "Accept": "application/vnd.github+json"}
    token = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    if token:
        headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(
        f"https://api.github.com/repos/zc310/ofd/releases/tags/{encoded_tag}",
        headers=headers,
    )
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            release = json.load(response)
    except urllib.error.URLError as error:
        raise RuntimeError(f"查询 GitHub Release {tag} 失败：{error}") from error
    names = {asset["name"] for asset in release.get("assets", [])}
    required = {
        f"gofd-native-{platform}.zip{suffix}"
        for platform in NATIVE_PLATFORMS
        for suffix in ("", ".sha256")
    }
    if release.get("draft") or required - names:
        missing = ", ".join(sorted(required - names))
        raise ValueError(f"GitHub Release 尚未公开或原生包不完整：{missing}")


@contextmanager
def package_licenses(root):
    """打包期间准备许可证，保留已有文件，仅清理本次生成且未被修改的副本。"""
    if (root / ".git").exists():
        status = subprocess.check_output(
            ["git", "status", "--porcelain", "--untracked-files=all"], cwd=root,
        )
        if status:
            raise ValueError("发布前必须提交源码改动；尚未生成临时许可证")
    contents = (root / "LICENSE").read_bytes()
    generated = []
    try:
        for _, member in PACKAGES:
            path = root / "bindings" / "rust" / member / "LICENSE"
            if path.exists():
                if path.read_bytes() != contents:
                    raise ValueError(f"crate 许可证与根目录不一致，未覆盖：{path}")
                continue
            with path.open("xb") as output:
                generated.append(path)
                output.write(contents)
        yield
    finally:
        for path in generated:
            if path.exists() and path.read_bytes() == contents:
                path.unlink()


def package(root, tag):
    release_version(root, tag)
    with package_licenses(root):
        subprocess.run(
            ["cargo", "package", "--manifest-path", str(root / "bindings/rust/Cargo.toml"),
             "--workspace", "--allow-dirty"],
            cwd=root, check=True,
        )


def publish(root, tag, dry_run):
    version = release_version(root, tag)
    remaining = []
    for name, _ in PACKAGES:
        if published(name, version):
            print(f"跳过 {name} {version}：crates.io 已存在该版本", flush=True)
        else:
            remaining.append(name)
    if not remaining:
        print("两个 crate 均已发布，无需上传。", flush=True)
        return
    require_native_assets(tag)
    if not dry_run and not os.environ.get("CARGO_REGISTRY_TOKEN"):
        raise ValueError("请配置 GitHub Actions Secret CARGO_REGISTRY_TOKEN")
    command = [
        "cargo", "publish", "--manifest-path", str(root / "bindings/rust/Cargo.toml"),
        "--registry", "crates-io", "--allow-dirty",
    ]
    for name in remaining:
        command.extend(["--package", name])
    if dry_run:
        command.append("--dry-run")
    # Cargo 对多包发布进行拓扑排序，并等待依赖在注册表可用后继续。
    # 先确认源码干净；Cargo 的 --allow-dirty 仅用于纳入临时生成的许可证，
    # 保留默认解包编译验证，不使用 --no-verify。
    with package_licenses(root):
        subprocess.run(command, cwd=root, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("check", "package", "dry-run", "publish"))
    parser.add_argument("--tag", required=True)
    parser.add_argument("--root", type=Path, default=ROOT, help="发行源码目录，默认使用脚本所在仓库")
    arguments = parser.parse_args()
    try:
        root = arguments.root.resolve()
        if arguments.command == "check":
            version = release_version(root, arguments.tag)
            print(f"发行版本检查通过：{version}")
        elif arguments.command == "package":
            package(root, arguments.tag)
        else:
            publish(root, arguments.tag, arguments.command == "dry-run")
    except (ValueError, KeyError, OSError, RuntimeError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"错误：{error}\n")


if __name__ == "__main__":
    main()
