"""校验版本，发布 @zc310/gofd 主包及携带共享库的平台包。"""

import argparse
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

SPEC = importlib.util.spec_from_file_location("native_release", Path(__file__).with_name("pypi.py"))
NATIVE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(NATIVE)
ROOT = Path(__file__).resolve().parents[2]
PACKAGE_NAME = "@zc310/gofd"
PLATFORMS = {
    "linux-amd64": ("linux", "x64", "libofd.so"),
    "linux-arm64": ("linux", "arm64", "libofd.so"),
    "darwin-amd64": ("darwin", "x64", "libofd.dylib"),
    "darwin-arm64": ("darwin", "arm64", "libofd.dylib"),
}
PUBLISH_RETRY_DELAYS = (10, 20, 40)


def platform_name(platform):
    system, arch, _ = PLATFORMS[platform]
    return f"{PACKAGE_NAME}-{system}-{arch}"


def platform_dependencies(version):
    """用依赖别名保留绑定源码的加载路径，实际包发布到账号 scope。"""
    return {
        platform_name(platform).split("/")[1]: f"npm:{platform_name(platform)}@{version}"
        for platform in PLATFORMS
    }


def release_version(root, tag):
    version = NATIVE.makefile_version(root)
    if tag != f"v{version}":
        raise ValueError(f"tag {tag!r} 与 Makefile VERSION={version} 不一致")
    package = root / "bindings/nodejs"
    metadata = json.loads((package / "package.json").read_text(encoding="utf-8"))
    expected = platform_dependencies(version)
    # 已有 tag 尚未采用 scope；补发时由 build_main 把依赖改为 scoped 包的别名。
    legacy = {name: version for name in expected}
    if metadata["name"] not in (PACKAGE_NAME, "gofd") or metadata["version"] != version:
        raise ValueError("npm 包名或版本与 Makefile 不一致")
    if metadata.get("optionalDependencies") not in (expected, legacy):
        raise ValueError("npm 平台依赖与发行平台或版本不一致")
    lock = json.loads((package / "package-lock.json").read_text(encoding="utf-8"))
    if lock["version"] != version or lock["packages"][""]["version"] != version:
        raise ValueError("package-lock.json 版本与 Makefile 不一致")
    if lock.get("name") != metadata["name"] or lock["packages"][""].get("name") != metadata["name"]:
        raise ValueError("package-lock.json 包名与 package.json 不一致")
    if lock["packages"][""].get("optionalDependencies") != metadata["optionalDependencies"]:
        raise ValueError("package-lock.json 平台依赖与发行平台或版本不一致")
    return version


def verify_package(archive, name, version, library=None):
    """打包后再检查实际 tarball，避免元数据或原生库缺失。"""
    with tarfile.open(archive, "r:gz") as packed:
        names = packed.getnames()
        metadata = json.load(packed.extractfile("package/package.json"))
        if metadata["name"] != name or metadata["version"] != version:
            raise ValueError("npm tarball 包名或版本不一致")
        if "package/LICENSE" not in names:
            raise ValueError("npm tarball 缺少 LICENSE")
        if library and f"package/{library}" not in names:
            raise ValueError(f"npm 平台包缺少 {library}")
        if not library:
            for entry in ("src/index.cjs", "src/index.mjs", "src/index.d.ts",
                          "src/converter.cjs", "src/converter.mjs", "src/converter.d.ts"):
                if f"package/{entry}" not in names:
                    raise ValueError(f"npm 主包缺少 {entry}")
        if any("/node_modules/" in name or name.startswith("package/test/") for name in names):
            raise ValueError("npm tarball 不得包含依赖目录或测试")


def pack(directory, output, name, version, library=None):
    output.mkdir(parents=True, exist_ok=True)
    result = subprocess.run(
        ["npm", "pack", "--json", "--ignore-scripts", "--pack-destination", str(output)],
        cwd=directory, text=True, capture_output=True, check=True,
    )
    archive = output / json.loads(result.stdout)[0]["filename"]
    verify_package(archive, name, version, library)
    return archive


def build_main(root, output, version):
    with tempfile.TemporaryDirectory(prefix="gofd-npm-main-") as temporary:
        directory = Path(temporary) / "package"
        shutil.copytree(
            root / "bindings/nodejs", directory,
            ignore=shutil.ignore_patterns("node_modules", "*.tgz", "native"),
        )
        metadata_path = directory / "package.json"
        metadata = json.loads(metadata_path.read_text(encoding="utf-8"))
        metadata["name"] = PACKAGE_NAME
        metadata["optionalDependencies"] = platform_dependencies(version)
        metadata_path.write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        # 旧 tag 的文档也使用实际发布的包名，避免安装及导入示例仍指向无 scope 包。
        readme = directory / "README.md"
        if readme.is_file():
            content = readme.read_text(encoding="utf-8")
            for old, new in (
                ("# gofd：", f"# {PACKAGE_NAME}："),
                ("npm install gofd", f"npm install {PACKAGE_NAME}"),
                ("'gofd'", f"'{PACKAGE_NAME}'"),
                ("'gofd/", f"'{PACKAGE_NAME}/"),
                ("`gofd`", f"`{PACKAGE_NAME}`"),
                ("`gofd/", f"`{PACKAGE_NAME}/"),
            ):
                content = content.replace(old, new)
            for platform in PLATFORMS:
                name = platform_name(platform)
                content = content.replace(f"`{name.split('/')[1]}`", f"`{name}`")
            readme.write_text(content, encoding="utf-8")
        shutil.copy2(root / "LICENSE", directory / "LICENSE")
        return pack(directory, output.resolve(), PACKAGE_NAME, version)


def build_platform(root, platform, library, output, version):
    system, arch, filename = PLATFORMS[platform]
    name = platform_name(platform)
    with tempfile.TemporaryDirectory(prefix="gofd-npm-native-") as temporary:
        directory = Path(temporary)
        metadata = {
            "name": name, "version": version,
            "description": f"gofd 的 {system}/{arch} 原生共享库",
            "license": "Apache-2.0", "os": [system], "cpu": [arch],
            "files": [filename, "LICENSE", "README.md"],
            "repository": {"type": "git", "url": "git+https://github.com/zc310/ofd.git"},
        }
        if system == "linux":
            metadata["libc"] = ["glibc"]
        (directory / "package.json").write_text(json.dumps(metadata, indent=2) + "\n", encoding="utf-8")
        (directory / "README.md").write_text(
            f"# {name}\n\n由 {PACKAGE_NAME} 自动安装的平台依赖，与主包使用相同版本。\n"
            "Linux 要求 glibc 2.34+；macOS 要求 13+。不单独提供 JavaScript 接口。\n",
            encoding="utf-8",
        )
        shutil.copy2(root / "LICENSE", directory / "LICENSE")
        shutil.copy2(library, directory / filename)
        return pack(directory, output.resolve(), name, version, filename)


def published(name, version):
    """只有明确的 404 才允许作为新版本发布。"""
    url = f"https://registry.npmjs.org/{urllib.parse.quote(name, safe='')}/{version}"
    request = urllib.request.Request(url, headers={"User-Agent": NATIVE.USER_AGENT})
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            metadata = json.load(response)
        if metadata.get("name") != name or metadata.get("version") != version:
            raise ValueError(f"npm registry 返回不匹配的版本：{name}@{version}")
        return True
    except urllib.error.HTTPError as error:
        if error.code == 404:
            return False
        raise RuntimeError(f"查询 {name}@{version} 失败：HTTP {error.code}") from error
    except urllib.error.URLError as error:
        raise RuntimeError(f"查询 {name}@{version} 失败：{error.reason}") from error


def publish_archive(archive, config, name, version):
    """仅对 registry 保存冲突重试；冲突后先确认目标版本是否已经落库。"""
    command = [
        "npm", "publish", str(archive), "--access", "public", "--ignore-scripts",
        "--userconfig", str(config), "--json",
    ]
    for attempt in range(len(PUBLISH_RETRY_DELAYS) + 1):
        try:
            result = subprocess.run(command, capture_output=True, text=True, check=True)
        except subprocess.CalledProcessError as error:
            print(error.stdout or "", end="", file=sys.stderr, flush=True)
            print(error.stderr or "", end="", file=sys.stderr, flush=True)
            try:
                payload = json.loads(error.stdout or "{}")
            except json.JSONDecodeError:
                raise error
            details = payload.get("error") if isinstance(payload, dict) else None
            if not isinstance(details, dict) or details.get("code") != "E409":
                raise
            if published(name, version):
                print(f"跳过 {name}@{version}：冲突后确认版本已存在", flush=True)
                return
            if attempt == len(PUBLISH_RETRY_DELAYS):
                raise RuntimeError(
                    f"{name}@{version} 在 {attempt + 1} 次上传后仍返回 E409；"
                    "请稍后使用相同 release_tag 补发"
                ) from error
            delay = PUBLISH_RETRY_DELAYS[attempt]
            print(
                f"{name}@{version} 返回 E409，目标版本尚不存在；{delay} 秒后重试",
                file=sys.stderr, flush=True,
            )
            time.sleep(delay)
        else:
            print(result.stdout or "", end="", flush=True)
            print(result.stderr or "", end="", file=sys.stderr, flush=True)
            return


def publish(root, tag, dry_run):
    version = release_version(root, tag)
    missing = [platform for platform in PLATFORMS if not published(platform_name(platform), version)]
    need_main = not published(PACKAGE_NAME, version)
    if not missing and not need_main:
        print(f"跳过 {PACKAGE_NAME} {version}：全部 npm 包均已存在")
        return
    # 主包发布前也要求所有配套 Release 产物完整，避免半成品发行。
    assets = NATIVE.require_native_assets(tag, tuple(PLATFORMS))
    with tempfile.TemporaryDirectory(prefix="gofd-npm-publish-") as temporary:
        directory = Path(temporary)
        output = directory / "packages"
        archives = []
        for platform in missing:
            archive = directory / f"gofd-native-{platform}.zip"
            NATIVE.download(assets[platform], archive)
            NATIVE.verify_checksum(assets[platform], archive)
            library = NATIVE.extract_library(archive, platform, directory)
            archives.append((
                build_platform(root, platform, library, output, version), platform_name(platform),
            ))
        if need_main:
            archives.append((build_main(root, output, version), PACKAGE_NAME))
        if dry_run:
            print("dry-run：跳过上传；计划上传：" + ", ".join(
                archive.name for archive, _ in archives
            ))
            return
        if not os.environ.get("NODE_AUTH_TOKEN"):
            raise ValueError("请配置 NODE_AUTH_TOKEN（工作流使用 NPM_TOKEN Secret）")
        config = directory / ".npmrc"
        config.write_text(
            "registry=https://registry.npmjs.org/\n"
            "//registry.npmjs.org/:_authToken=${NODE_AUTH_TOKEN}\n", encoding="utf-8",
        )
        # 平台包全部成功后才上传主包；补发时跳过已存在版本。
        for archive, name in archives:
            publish_archive(archive, config, name, version)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=("check", "package", "dry-run", "publish"))
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--tag", required=True)
    parser.add_argument("--platform", choices=tuple(PLATFORMS))
    parser.add_argument("--library", type=Path)
    parser.add_argument("--output-dir", type=Path)
    arguments = parser.parse_args()
    try:
        root = arguments.root.resolve()
        version = release_version(root, arguments.tag)
        if arguments.command == "check":
            print(f"发行版本检查通过：{version}")
        elif arguments.command == "package":
            if not arguments.output_dir:
                raise ValueError("package 需要 --output-dir")
            if arguments.platform:
                if not arguments.library:
                    raise ValueError("平台包需要 --library")
                print(build_platform(root, arguments.platform, arguments.library,
                                     arguments.output_dir, version))
            print(build_main(root, arguments.output_dir, version))
        else:
            publish(root, arguments.tag, arguments.command == "dry-run")
    except (ValueError, KeyError, OSError, RuntimeError, subprocess.CalledProcessError) as error:
        parser.exit(1, f"错误：{error}\n")


if __name__ == "__main__":
    main()
