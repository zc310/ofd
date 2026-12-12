"""交叉编译 Windows 程序，检查最终 EXE 中的兼容 manifest。"""

from pathlib import Path
import shutil
import struct
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET
import zipfile


def read_manifest(binary):
    """按 PE 资源目录读取类型 24、名称 1 的 manifest，避免误匹配普通字符串。"""
    data = binary.read_bytes()
    pe = struct.unpack_from("<I", data, 0x3c)[0]
    if data[:2] != b"MZ" or data[pe:pe + 4] != b"PE\0\0":
        raise ValueError("构建产物不是 PE 文件")
    machine, count = struct.unpack_from("<HH", data, pe + 4)
    optional_size = struct.unpack_from("<H", data, pe + 20)[0]
    optional = pe + 24
    if struct.unpack_from("<H", data, optional)[0] != 0x20b:
        raise ValueError("需要 PE32+ 程序")
    subsystem = struct.unpack_from("<H", data, optional + 68)[0]
    resource_rva = struct.unpack_from("<I", data, optional + 112 + 8 * 2)[0]
    sections = optional + optional_size

    def file_offset(rva):
        for index in range(count):
            section = sections + index * 40
            size, start, raw_size, raw = struct.unpack_from("<IIII", data, section + 8)
            if start <= rva < start + max(size, raw_size):
                return raw + rva - start
        raise ValueError("资源 RVA 没有对应的 PE 节")

    base = file_offset(resource_rva)
    directory = 0
    for identifier in (24, 1, 0x409):
        offset = base + directory
        named, ids = struct.unpack_from("<HH", data, offset + 12)
        for index in range(named + ids):
            name, target = struct.unpack_from("<II", data, offset + 16 + index * 8)
            if name == identifier:
                directory = target & 0x7fffffff
                break
        else:
            raise ValueError(f"缺少资源 ID {identifier}")
        if bool(target & 0x80000000) != (identifier != 0x409):
            raise ValueError("manifest 资源层级错误")
    rva, size = struct.unpack_from("<II", data, base + directory)
    offset = file_offset(rva)
    return machine, subsystem, data[offset:offset + size]


class WindowsManifestTest(unittest.TestCase):
    @unittest.skipUnless(shutil.which("make") and shutil.which("go"), "交叉打包需要 make 和 Go")
    def test_windows_universal_zip_contains_both_native_programs(self):
        root = Path(__file__).resolve().parents[3]
        expected_manifest = Path(__file__).with_name("app.manifest").read_bytes()
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            result = subprocess.run(
                ["make", "windows-universal", f"BUILD_DIR={work / 'build'}",
                 f"DIST_DIR={work / 'dist'}"],
                cwd=root, capture_output=True, text=True,
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            with zipfile.ZipFile(work / "dist/pagediff-windows-universal.zip") as archive:
                executable_names = {
                    name for name in archive.namelist() if name.lower().endswith(".exe")
                }
                self.assertEqual(executable_names, {
                    "PageDiff/pagediff-amd64.exe", "PageDiff/pagediff-arm64.exe",
                })
                for arch, expected_machine in (("amd64", 0x8664), ("arm64", 0xaa64)):
                    binary = work / f"{arch}.exe"
                    binary.write_bytes(archive.read(f"PageDiff/pagediff-{arch}.exe"))
                    self.assertEqual(
                        binary.read_bytes(),
                        (work / f"build/bin/windows-{arch}/pagediff.exe").read_bytes(),
                    )
                    machine, subsystem, manifest = read_manifest(binary)
                    self.assertEqual((machine, subsystem), (expected_machine, 2))
                    self.assertEqual(manifest, expected_manifest)
                self.assertIn("PageDiff/README.md", archive.namelist())
                self.assertIn("PageDiff/LICENSE", archive.namelist())

    @unittest.skipUnless(shutil.which("make") and shutil.which("go"), "交叉打包需要 make 和 Go")
    def test_windows_package_includes_pagediff_zip_for_both_architectures(self):
        root = Path(__file__).resolve().parents[3]
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory)
            for arch, expected_machine in (("amd64", 0x8664), ("arm64", 0xaa64)):
                with self.subTest(arch=arch):
                    # 省略其他桌面工具，只验证整体打包入口实际生成 PageDiff 包。
                    result = subprocess.run(
                        ["make", f"package-windows-{arch}", "WINDOWS_CC=true",
                         "WINDOWS_ARM64_CC=true", "WINDOWS_ARM64_CXX=true",
                         "VIEWER_PACKAGE_TARGETS=", "TOOL_PACKAGE_TARGETS=",
                         "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=1",
                         "VERSION=9.8.7", f"BUILD_DIR={work / 'build'}", f"DIST_DIR={work / 'dist'}"],
                        cwd=root, capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    binary = work / f"build/bin/windows-{arch}/pagediff.exe"
                    machine, subsystem, manifest = read_manifest(binary)
                    self.assertEqual(machine, expected_machine)
                    self.assertEqual(subsystem, 2)
                    self.assertEqual(manifest, Path(__file__).with_name("app.manifest").read_bytes())
                    with zipfile.ZipFile(work / f"dist/pagediff-windows-{arch}.zip") as archive:
                        self.assertEqual(archive.read("PageDiff/pagediff.exe"), binary.read_bytes())
                        self.assertIn("PageDiff/README.md", archive.namelist())
                        self.assertIn("PageDiff/LICENSE", archive.namelist())

    def test_manifest_declares_legacy_systems_privileges_and_dpi_fallback(self):
        manifest = ET.parse(Path(__file__).with_name("app.manifest"))
        ns = {
            "asm": "urn:schemas-microsoft-com:asm.v1",
            "trust": "urn:schemas-microsoft-com:asm.v3",
            "compat": "urn:schemas-microsoft-com:compatibility.v1",
            "dpi": "http://schemas.microsoft.com/SMI/2005/WindowsSettings",
            "dpi2": "http://schemas.microsoft.com/SMI/2016/WindowsSettings",
        }
        self.assertEqual(
            {item.attrib["Id"] for item in manifest.findall(".//compat:supportedOS", ns)},
            {
                "{35138b9a-5d96-4fbd-8e2d-a2440225f93a}",
                "{4a2f28e3-53b9-4441-ba9c-d69d4a4a6e38}",
                "{1f676c76-80e1-4239-95bb-83d0f6d0da78}",
                "{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}",
            },
        )
        self.assertEqual(
            manifest.find(".//trust:requestedExecutionLevel", ns).attrib,
            {"level": "asInvoker", "uiAccess": "false"},
        )
        self.assertEqual(manifest.find(".//dpi:dpiAware", ns).text, "true/pm")
        self.assertEqual(
            manifest.find(".//dpi2:dpiAwareness", ns).text, "PerMonitorV2,PerMonitor",
        )
        control = manifest.find("asm:dependency/asm:dependentAssembly/asm:assemblyIdentity", ns)
        self.assertEqual(control.attrib["name"], "Microsoft.Windows.Common-Controls")
        self.assertEqual(control.attrib["version"], "6.0.0.0")

    @unittest.skipUnless(shutil.which("make") and shutil.which("go"), "交叉编译需要 make 和 Go")
    def test_windows_build_embeds_manifest_for_both_architectures(self):
        root = Path(__file__).resolve().parents[3]
        expected = Path(__file__).with_name("app.manifest").read_bytes()
        with tempfile.TemporaryDirectory() as directory:
            for arch, machine in (("amd64", 0x8664), ("arm64", 0xaa64)):
                with self.subTest(arch=arch):
                    result = subprocess.run(
                        ["make", "build-pagediff", "GOOS=windows", f"GOARCH={arch}",
                         "CGO_ENABLED=0", f"BUILD_DIR={directory}"],
                        cwd=root, capture_output=True, text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                    binary = Path(directory) / "bin" / f"windows-{arch}" / "pagediff.exe"
                    got_machine, subsystem, manifest = read_manifest(binary)
                    self.assertEqual(got_machine, machine)
                    self.assertEqual(subsystem, 2)
                    self.assertEqual(manifest, expected)


if __name__ == "__main__":
    unittest.main()
