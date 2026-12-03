"""验证免安装 ZIP 的程序、执行权限和随包文档。"""

from pathlib import Path
import plistlib
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
import zipfile
from unittest.mock import patch

from package import package
from verify_macos import verify_zip


class PackageTest(unittest.TestCase):
    def test_macos_launch_check_rejects_early_exit_and_stops_running_app(self):
        with tempfile.TemporaryDirectory() as directory:
            for early_exit in (True, False):
                with self.subTest(early_exit=early_exit), \
                     patch("verify_macos.verify_mac_app"), \
                     patch("verify_macos.subprocess.run") as run, \
                     patch("verify_macos.subprocess.Popen") as popen:
                    run.return_value = subprocess.CompletedProcess(
                        [], 0, stdout="PageDiff v1.2.3\n",
                    )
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

    def test_macos_archives_include_signed_bundle_and_verify_mounted_dmg(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            binary = work / "binary"
            binary.write_bytes(b"test Mach-O")
            for arch, native in (("amd64", "x86_64"), ("arm64", "arm64")):
                with self.subTest(arch=arch):
                    output = work / f"{arch}.zip"
                    dmg = work / f"{arch}.dmg"
                    stage = None

                    def tool(command, **kwargs):
                        nonlocal stage
                        if command[0] == "iconutil":
                            Path(command[-1]).write_bytes(b"icns")
                        elif command[:2] == ["codesign", "--force"]:
                            app = Path(command[-1])
                            # 将签名放入归档，检查打包发生在完整 bundle 签名之后。
                            signature = app / "Contents/_CodeSignature"
                            signature.mkdir()
                            (signature / "CodeResources").write_bytes(b"signed resources")
                            self.assertTrue((app / "Contents/MacOS/pagediff").is_file())
                            self.assertTrue((app / "Contents/Resources/PageDiff.icns").is_file())
                        elif command[:2] == ["hdiutil", "create"]:
                            stage = Path(command[command.index("-srcfolder") + 1])
                            Path(command[-1]).write_bytes(b"test DMG")
                        elif command[:2] == ["hdiutil", "attach"]:
                            mount = Path(command[command.index("-mountpoint") + 1])
                            shutil.copytree(stage, mount, dirs_exist_ok=True, symlinks=True)
                        elif command[0] == "lipo":
                            # -verify_arch 后的参数均按架构解析，输入文件必须放在前面。
                            self.assertEqual(command[2:], ["-verify_arch", native])
                            self.assertTrue(Path(command[1]).is_file())
                        return subprocess.CompletedProcess(command, 0)

                    with patch("package.subprocess.run", side_effect=tool) as run:
                        package("darwin", binary, work / "icon.png", output,
                                "1.2.3-rc.1", arch, dmg)
                    with zipfile.ZipFile(output) as archive:
                        info = plistlib.loads(archive.read("PageDiff.app/Contents/Info.plist"))
                        self.assertEqual(info["CFBundleExecutable"], "pagediff")
                        self.assertEqual(info["NSPrincipalClass"], "NSApplication")
                        self.assertEqual(info["LSMinimumSystemVersion"], "13.0")
                        self.assertEqual(info["CFBundleSupportedPlatforms"], ["MacOSX"])
                        self.assertEqual(info["LSArchitecturePriority"], [native])
                        self.assertEqual(info["CFBundleVersion"], "1.2.3")
                        self.assertEqual(info["CFBundleShortVersionString"], "1.2.3")
                        self.assertEqual(archive.read("PageDiff.app/Contents/PkgInfo"), b"APPL????")
                        self.assertEqual(
                            archive.read("PageDiff.app/Contents/_CodeSignature/CodeResources"),
                            b"signed resources",
                        )
                        self.assertEqual(
                            archive.getinfo("PageDiff.app/Contents/MacOS/pagediff").external_attr >> 16 & 0o777,
                            0o755,
                        )
                    commands = [call.args[0] for call in run.call_args_list]
                    self.assertIn(["hdiutil", "verify", str(dmg)], commands)
                    mounted_checks = [
                        command for command in commands
                        if command[:2] == ["codesign", "--verify"]
                        and Path(command[-1]).parent.name == "mounted"
                    ]
                    self.assertEqual(len(mounted_checks), 1)
                    self.assertEqual(commands[-1][:2], ["hdiutil", "detach"])

    def test_macos_signature_failure_preserves_existing_zip(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            binary = work / "binary"
            binary.write_bytes(b"test Mach-O")
            output = work / "package.zip"
            output.write_bytes(b"previous archive")

            def tool(command, **kwargs):
                if command[0] == "iconutil":
                    Path(command[-1]).write_bytes(b"icns")
                if command[:2] == ["codesign", "--verify"]:
                    raise subprocess.CalledProcessError(1, command)
                return subprocess.CompletedProcess(command, 0)

            with patch("package.subprocess.run", side_effect=tool):
                with self.assertRaises(subprocess.CalledProcessError):
                    package("darwin", binary, work / "icon.png", output, "1.2.3", "arm64")
            self.assertEqual(output.read_bytes(), b"previous archive")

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


if __name__ == "__main__":
    unittest.main()
