"""验证免安装 ZIP、MyGo macOS 打包接入及随包文档。"""

import json
from pathlib import Path
import platform
import plistlib
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
import zipfile
from unittest.mock import patch

from linux_universal import package_linux_universal
from package import DOCUMENTS, ROOT, package
from verify_macos import verify_zip
from windows_universal import package_windows_universal


def windows_executable(machine, subsystem=2):
    """生成含最小 PE 文件头的测试输入。"""
    data = bytearray(256)
    data[:2] = b"MZ"
    struct.pack_into("<I", data, 0x3c, 128)
    data[128:132] = b"PE\0\0"
    struct.pack_into("<H", data, 132, machine)
    struct.pack_into("<H", data, 148, 70)
    struct.pack_into("<H", data, 152, 0x20b)
    struct.pack_into("<H", data, 220, subsystem)
    return bytes(data)


def linux_executable(machine):
    """生成含最小 64 位 ELF 文件头的测试输入。"""
    data = bytearray(64)
    data[:6] = b"\x7fELF\x02\x01"
    struct.pack_into("<H", data, 18, machine)
    return bytes(data)


class PackageTest(unittest.TestCase):
    def test_macos_launch_check_rejects_early_exit_and_stops_running_app(self):
        with tempfile.TemporaryDirectory() as directory:
            for early_exit in (True, False):
                with self.subTest(early_exit=early_exit), \
                     patch("verify_macos.verify_mac_app"), \
                     patch("verify_macos.subprocess.run") as run, \
                     patch("verify_macos.subprocess.Popen") as popen:
                    def tool(command, **kwargs):
                        if command[0] == "ditto":
                            contents = Path(command[-1]) / "PageDiff.app/Contents"
                            contents.mkdir(parents=True)
                            (contents / "Info.plist").write_bytes(plistlib.dumps({
                                "CFBundleExecutable": "PageDiff",
                            }))
                        else:
                            self.assertEqual(Path(command[0]).name, "PageDiff")
                        return subprocess.CompletedProcess(
                            command, 0, stdout="PageDiff v1.2.3\n",
                        )

                    run.side_effect = tool
                    process = popen.return_value.__enter__.return_value
                    process.returncode = 1
                    process.communicate.side_effect = (
                        [("startup error", None)] if early_exit else
                        [subprocess.TimeoutExpired("pagediff", 5), ("", None)]
                    )
                    archive = Path(directory) / "app.zip"
                    if early_exit:
                        with self.assertRaisesRegex(RuntimeError, "startup error"):
                            verify_zip(archive, "arm64", "1.2.3")
                    else:
                        verify_zip(archive, "arm64", "1.2.3")
                        process.terminate.assert_called_once()

    @unittest.skipUnless(sys.platform == "linux" and shutil.which("make") and shutil.which("go"),
                         "Linux 整体打包检查需要 Linux、make 和 Go")
    def test_linux_tools_desktop_and_arm64_packages_include_pagediff_zip(self):
        root = Path(__file__).resolve().parents[3]
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for target, arch, machine in (
                ("package-tools", "amd64", 62),
                ("package-desktop", "amd64", 62),
                ("package-arm64", "arm64", 183),
            ):
                with self.subTest(target=target):
                    result = subprocess.run(
                        ["make", target, "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=1",
                         "VIEWER_PACKAGE_TARGETS=", "TOOL_PACKAGE_TARGETS=",
                         f"BUILD_DIR={work / 'build'}", f"DIST_DIR={work / 'dist'}"],
                        cwd=root, capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    with zipfile.ZipFile(work / f"dist/pagediff-linux-{arch}.zip") as archive:
                        binary = archive.read("PageDiff/pagediff")
                        self.assertEqual(binary[:4], b"\x7fELF")
                        self.assertEqual(struct.unpack_from("<H", binary, 18)[0], machine)

    @unittest.skipUnless(sys.platform == "linux" and shutil.which("make") and shutil.which("go"),
                         "Linux 通用包检查需要 Linux、make 和 Go")
    def test_linux_universal_make_target_contains_both_native_programs(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            result = subprocess.run(
                ["make", "linux-universal", f"BUILD_DIR={work / 'build'}",
                 f"DIST_DIR={work / 'dist'}"],
                cwd=ROOT, capture_output=True, text=True,
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            with zipfile.ZipFile(work / "dist/pagediff-linux-universal.zip") as archive:
                self.assertEqual(
                    set(archive.namelist()),
                    {"PageDiff/pagediff-amd64", "PageDiff/pagediff-arm64"}
                    | {"PageDiff/" + name for _, name in DOCUMENTS},
                )
                for arch, machine in (("amd64", 62), ("arm64", 183)):
                    name = f"PageDiff/pagediff-{arch}"
                    binary = archive.read(name)
                    self.assertEqual(binary, (work / f"build/bin/linux-{arch}/pagediff").read_bytes())
                    self.assertEqual(binary[:6], b"\x7fELF\x02\x01")
                    self.assertEqual(struct.unpack_from("<H", binary, 18)[0], machine)
                    self.assertEqual(archive.getinfo(name).external_attr >> 16 & 0o777, 0o755)
            native = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine())
            if native:
                result = subprocess.run(
                    [str(work / f"build/bin/linux-{native}/pagediff"), "--version"],
                    capture_output=True, text=True,
                )
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertIn("PageDiff v", result.stdout)

    @unittest.skipUnless(sys.platform == "linux" and shutil.which("make") and shutil.which("go"),
                         "macOS 交叉打包检查需要 Linux、make 和 Go")
    def test_linux_macos_tools_packages_skip_pagediff_app(self):
        root = Path(__file__).resolve().parents[3]
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for target in ("package-tools", "package-darwin-amd64", "package-darwin-arm64"):
                with self.subTest(target=target):
                    # 省略命令行工具，确认 macOS 交叉打包没有触发应用包制作。
                    result = subprocess.run(
                        ["make", target, "GOOS=darwin", "GOARCH=arm64",
                         "TOOL_PACKAGE_TARGETS=",
                         f"BUILD_DIR={work / 'build'}", f"DIST_DIR={work / 'dist'}"],
                        cwd=root, capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    self.assertFalse((work / "dist").exists())

    def test_macos_mygo_build_keeps_version_documents_signature_and_verifies_dmg(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for arch, native in (("amd64", ["x86_64"]), ("arm64", ["arm64"]),
                                 ("universal", ["arm64", "x86_64"])):
                with self.subTest(arch=arch):
                    output = work / f"{arch}.zip"
                    dmg = work / f"{arch}.dmg"
                    app = None

                    def tool(command, **kwargs):
                        nonlocal app
                        if command[1:3] == ["work", "init"]:
                            self.assertEqual(command[3], str(ROOT))
                            self.assertEqual(kwargs["env"]["GOWORK"], "off")
                        elif command[1] == "run":
                            config_dir = Path(command[-1])
                            config = json.loads((config_dir / "mygo.json").read_text())
                            module = command[2]
                            dependency = next(line.split()[1] for line in
                                              (ROOT / "go.mod").read_text().splitlines()
                                              if line.strip().startswith("github.com/egoist/mygo "))
                            self.assertEqual(module, f"github.com/egoist/mygo/cmd/mygo@{dependency}")
                            self.assertEqual(command[3:8],
                                             ["build", "-platform", f"darwin/{arch}", "-sign", "-"])
                            self.assertEqual(config["main"], str(ROOT / "cmd/pagediff"))
                            self.assertEqual(config["identifier"], "io.github.zc310.pagediff")
                            self.assertEqual(config["macos"]["minimumSystemVersion"], "13.0")
                            self.assertEqual(config["macos"]["infoPlist"]["LSArchitecturePriority"],
                                             native)
                            self.assertEqual(kwargs["env"]["GOWORK"], str(config_dir / "go.work"))
                            self.assertEqual(kwargs["env"]["CGO_ENABLED"], "0")
                            self.assertIn(
                                "-X github.com/zc310/ofd/internal/version.Version=1.2.3-rc.1",
                                kwargs["env"]["MYGO_LDFLAGS"],
                            )
                            built = Path(command[command.index("-o") + 1]) / f"darwin-{arch}"
                            app = built / "PageDiff.app"
                            executable = app / "Contents/MacOS/PageDiff"
                            executable.parent.mkdir(parents=True)
                            executable.write_bytes(b"test Mach-O")
                            executable.chmod(0o755)
                            shutil.copytree(config_dir / "resources", app / "Contents/Resources")
                            info = {**config["macos"]["infoPlist"], "CFBundleExecutable": "PageDiff"}
                            (app / "Contents/Info.plist").write_bytes(plistlib.dumps(info))
                            # 模拟 MyGo 返回的完整签名，后续归档不得修改应用文件。
                            signature = app / "Contents/_CodeSignature"
                            signature.mkdir()
                            (signature / "CodeResources").write_bytes(b"signed resources")
                            suffix = "" if arch == "universal" else f"-{arch}"
                            (built / f"pagediff-1.2.3-rc.1{suffix}.dmg").write_bytes(b"MyGo DMG")
                        elif command[0] == "ditto":
                            with zipfile.ZipFile(command[-1], "w") as archive:
                                for path in app.rglob("*"):
                                    if path.is_file():
                                        archive.write(path, path.relative_to(app.parent))
                        elif command[:2] == ["hdiutil", "attach"]:
                            mount = Path(command[command.index("-mountpoint") + 1])
                            shutil.copytree(app, mount / "PageDiff.app")
                            (mount / "Applications").symlink_to("/Applications")
                        elif command[0] == "lipo":
                            # -verify_arch 后的参数均按架构解析，输入文件必须放在前面。
                            self.assertEqual(command[2:], ["-verify_arch", *native])
                            self.assertTrue(Path(command[1]).is_file())
                        return subprocess.CompletedProcess(command, 0)

                    with patch("package.sys.platform", "darwin"), \
                         patch("package.subprocess.run", side_effect=tool) as run:
                        package("darwin", None, work / "icon.png", output,
                                "1.2.3-rc.1", arch, dmg)
                    self.assertEqual(dmg.read_bytes(), b"MyGo DMG")
                    with zipfile.ZipFile(output) as archive:
                        info = plistlib.loads(archive.read("PageDiff.app/Contents/Info.plist"))
                        self.assertEqual(info["CFBundleExecutable"], "PageDiff")
                        self.assertEqual(info["CFBundleSupportedPlatforms"], ["MacOSX"])
                        self.assertEqual(info["LSArchitecturePriority"], native)
                        self.assertEqual(info["CFBundleVersion"], "1.2.3")
                        self.assertEqual(info["CFBundleShortVersionString"], "1.2.3")
                        for source, name in DOCUMENTS:
                            self.assertEqual(
                                archive.read("PageDiff.app/Contents/Resources/Documentation/" + name),
                                (ROOT / source).read_bytes(),
                            )
                        self.assertEqual(
                            archive.read("PageDiff.app/Contents/_CodeSignature/CodeResources"),
                            b"signed resources",
                        )
                        self.assertEqual(
                            archive.getinfo("PageDiff.app/Contents/MacOS/PageDiff").external_attr >> 16 & 0o777,
                            0o755,
                        )
                    commands = [call.args[0] for call in run.call_args_list]
                    self.assertTrue(any(command[:2] == ["hdiutil", "verify"] for command in commands))
                    self.assertFalse(any(command[:2] == ["hdiutil", "create"] for command in commands))
                    mounted_checks = [
                        command for command in commands
                        if command[:2] == ["codesign", "--verify"]
                        and Path(command[-1]).parent.name == "mounted"
                    ]
                    self.assertEqual(len(mounted_checks), 1)
                    self.assertEqual(commands[-1][:2], ["hdiutil", "detach"])

    @unittest.skipUnless(shutil.which("make") and shutil.which("go"), "需要 make 和 Go")
    def test_macos_universal_make_target_selects_universal_zip(self):
        result = subprocess.run(
            ["make", "-n", "macos-universal", "GOHOSTOS=darwin", "GOARCH=arm64",
             "BUILD_DIR=/tmp/ofd/test-build", "DIST_DIR=/tmp/ofd/test-dist"],
            cwd=ROOT, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("--arch universal", result.stdout)
        self.assertIn("/tmp/ofd/test-dist/pagediff-darwin-universal.zip", result.stdout)

    @unittest.skipUnless(shutil.which("make") and shutil.which("go"), "需要 make 和 Go")
    def test_pagediff_make_target_selects_all_platform_archives(self):
        result = subprocess.run(
            ["make", "-n", "pagediff", "BUILD_DIR=/tmp/ofd/test-build",
             "DIST_DIR=/tmp/ofd/test-dist"],
            cwd=ROOT, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for platform in ("linux-amd64", "linux-arm64", "linux-universal", "windows-amd64",
                         "windows-arm64", "windows-universal", "darwin-universal"):
            self.assertIn(f"/tmp/ofd/test-dist/pagediff-{platform}.zip", result.stdout)

    def test_macos_mygo_build_failure_preserves_existing_archives(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            output = work / "package.zip"
            output.write_bytes(b"previous archive")
            dmg = work / "package.dmg"
            dmg.write_bytes(b"previous DMG")

            def tool(command, **kwargs):
                if command[1] == "run":
                    raise subprocess.CalledProcessError(1, command)
                return subprocess.CompletedProcess(command, 0)

            with patch("package.sys.platform", "darwin"), \
                 patch("package.subprocess.run", side_effect=tool):
                with self.assertRaises(subprocess.CalledProcessError):
                    package("darwin", None, work / "icon.png", output, "1.2.3", "arm64", dmg)
            self.assertEqual(output.read_bytes(), b"previous archive")
            self.assertEqual(dmg.read_bytes(), b"previous DMG")

    def test_linux_universal_zip_contains_both_architectures_and_executable(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            output = work / "universal.zip"

            def tool(command, **kwargs):
                if command[1] == "run":
                    built = Path(command[command.index("-o") + 1]) / "darwin-universal"
                    contents = built / "PageDiff.app/Contents"
                    binary = contents / "MacOS/PageDiff"
                    binary.parent.mkdir(parents=True)
                    binary.write_bytes(struct.pack(">II", 0xcafebabe, 2) +
                                       struct.pack(">IIIII", 0x0100000c, 0, 0, 0, 0) +
                                       struct.pack(">IIIII", 0x01000007, 0, 0, 0, 0))
                    binary.chmod(0o755)
                    (contents / "Info.plist").write_bytes(plistlib.dumps({"CFBundleExecutable": "PageDiff"}))
                    (contents / "link").symlink_to("MacOS/PageDiff")
                return subprocess.CompletedProcess(command, 0)

            with patch("package.sys.platform", "linux"), \
                 patch("package.subprocess.run", side_effect=tool):
                package("darwin", None, work / "icon.png", output, "1.2.3", "universal")
            with zipfile.ZipFile(output) as archive:
                executable = archive.getinfo("PageDiff.app/Contents/MacOS/PageDiff")
                self.assertEqual(executable.external_attr >> 16 & 0o777, 0o755)
                link = archive.getinfo("PageDiff.app/Contents/link")
                self.assertEqual(link.external_attr >> 16 & 0o170000, 0o120000)
                self.assertEqual(archive.read(link), b"MacOS/PageDiff")

    def test_linux_and_windows_zips_include_executable_and_documentation(self):
        script = Path(__file__).with_name("package.py").resolve()
        root = script.parents[3]
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            binary = work / "binary"
            binary.write_bytes(b"test executable")
            for platform, executable in (
                ("linux", "pagediff"),
                ("windows", "pagediff.exe"),
            ):
                with self.subTest(platform=platform):
                    output = work / platform / "pagediff.zip"
                    result = subprocess.run(
                        [sys.executable, str(script), "--platform", platform,
                         "--binary", str(binary), "--icon", str(work / "unused.png"),
                         "--output", str(output), "--version", "9.8.7"],
                        cwd=work, capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stderr)
                    sources = {
                        executable: binary,
                        "README.md": root / "cmd/pagediff/README.md",
                        "LICENSE": root / "LICENSE",
                        "NOTICE": root / "NOTICE",
                        "THIRD-PARTY-LICENSES": root / "THIRD-PARTY-LICENSES",
                        "ADOBE-GB1-NOTICE": root / "internal/cidmap/NOTICE",
                    }
                    with zipfile.ZipFile(output) as archive:
                        self.assertEqual(
                            set(archive.namelist()),
                            {"PageDiff/" + name for name in sources},
                        )
                        for name, source in sources.items():
                            self.assertEqual(archive.read("PageDiff/" + name), source.read_bytes())
                        mode = archive.getinfo("PageDiff/" + executable).external_attr >> 16
                        self.assertEqual(mode & 0o777, 0o755)

    def test_windows_universal_zip_includes_both_architectures_and_documents(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            binaries = {
                "amd64": windows_executable(0x8664),
                "arm64": windows_executable(0xaa64),
            }
            for arch, data in binaries.items():
                with zipfile.ZipFile(work / f"{arch}.zip", "w") as archive:
                    archive.writestr("PageDiff/pagediff.exe", data)
            output = work / "universal.zip"
            package_windows_universal(work / "amd64.zip", work / "arm64.zip", output)
            with zipfile.ZipFile(output) as archive:
                self.assertEqual(
                    set(archive.namelist()),
                    {f"PageDiff/pagediff-{arch}.exe" for arch in binaries}
                    | {"PageDiff/" + name for _, name in DOCUMENTS},
                )
                for arch, data in binaries.items():
                    self.assertEqual(archive.read(f"PageDiff/pagediff-{arch}.exe"), data)
                for source, name in DOCUMENTS:
                    self.assertEqual(archive.read("PageDiff/" + name), (ROOT / source).read_bytes())

    def test_windows_universal_rejects_wrong_architecture_and_preserves_output(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for arch, machine in (("amd64", 0xaa64), ("arm64", 0x8664)):
                with zipfile.ZipFile(work / f"{arch}.zip", "w") as archive:
                    archive.writestr("PageDiff/pagediff.exe", windows_executable(machine))
            output = work / "universal.zip"
            output.write_bytes(b"previous archive")
            with self.assertRaisesRegex(ValueError, "不是 Windows amd64 程序"):
                package_windows_universal(work / "amd64.zip", work / "arm64.zip", output)
            self.assertEqual(output.read_bytes(), b"previous archive")

    def test_linux_universal_zip_includes_both_architectures_and_documents(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            binaries = {"amd64": linux_executable(62), "arm64": linux_executable(183)}
            for arch, data in binaries.items():
                with zipfile.ZipFile(work / f"{arch}.zip", "w") as archive:
                    archive.writestr("PageDiff/pagediff", data)
            output = work / "universal.zip"
            package_linux_universal(work / "amd64.zip", work / "arm64.zip", output)
            with zipfile.ZipFile(output) as archive:
                self.assertEqual(
                    set(archive.namelist()),
                    {f"PageDiff/pagediff-{arch}" for arch in binaries}
                    | {"PageDiff/" + name for _, name in DOCUMENTS},
                )
                for arch, data in binaries.items():
                    name = f"PageDiff/pagediff-{arch}"
                    self.assertEqual(archive.read(name), data)
                    self.assertEqual(archive.getinfo(name).external_attr >> 16 & 0o777, 0o755)
                for source, name in DOCUMENTS:
                    self.assertEqual(archive.read("PageDiff/" + name), (ROOT / source).read_bytes())

    def test_linux_universal_rejects_wrong_architecture_and_preserves_output(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for arch, machine in (("amd64", 183), ("arm64", 62)):
                with zipfile.ZipFile(work / f"{arch}.zip", "w") as archive:
                    archive.writestr("PageDiff/pagediff", linux_executable(machine))
            output = work / "universal.zip"
            output.write_bytes(b"previous archive")
            with self.assertRaisesRegex(ValueError, "不是 Linux amd64 64 位程序"):
                package_linux_universal(work / "amd64.zip", work / "arm64.zip", output)
            self.assertEqual(output.read_bytes(), b"previous archive")


if __name__ == "__main__":
    unittest.main()
