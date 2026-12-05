"""验证六个平台的包名、内容、版本和校验文件，不需要交叉工具链。"""

import hashlib
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
import zipfile
from unittest import mock


SPEC = importlib.util.spec_from_file_location("shared_package", Path(__file__).with_name("package.py"))
PACKAGE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PACKAGE)


class SharedPackageTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-native-package-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.library = self.root / "library"
        self.library.mkdir()
        self.output = self.root / "output"
        source = self.root / "cmd/ofd-shared"
        source.mkdir(parents=True)
        (source / "ofd.h").write_text("#define OFD_ABI_VERSION 7\n")
        (source / "PACKAGE.md").write_text("包内使用说明")
        (self.root / "LICENSE").write_text("测试许可")
        (self.library / "stale.dll").write_bytes("不应打包的旧文件".encode())
        (self.library / "libofd.h").write_bytes("不应打包的 cgo 生成头文件".encode())

    def pack(self, platform, arch, verify=False):
        return PACKAGE.package(
            self.root, self.library, self.output, platform, arch, "1.2.3", verify,
        )

    def test_platform_packages_include_only_required_files_and_matching_checksums(self):
        for (platform, arch), (library, target) in PACKAGE.TARGETS.items():
            with self.subTest(platform=platform, arch=arch):
                (self.library / library).write_bytes("测试库".encode())
                if platform == "windows":
                    (self.library / "libofd.dll.a").write_bytes("测试导入库".encode())
                output = self.pack(platform, arch)
                self.assertEqual(output.name, f"gofd-native-{platform}-{arch}.zip")
                with zipfile.ZipFile(output) as archive:
                    expected = {
                        library, "ofd.h", "README.md", "LICENSE", "manifest.json",
                    }
                    if platform == "windows":
                        expected.add("libofd.dll.a")
                    self.assertEqual(set(archive.namelist()), expected)
                    self.assertIsNone(archive.testzip())
                    manifest = json.loads(archive.read("manifest.json"))
                    self.assertEqual(manifest, {
                        "version": "1.2.3", "abi_version": 7,
                        "goos": platform, "goarch": arch,
                        "rust_target": target, "library": library,
                        "import_library": "libofd.dll.a" if platform == "windows" else None,
                    })
                digest = hashlib.sha256(output.read_bytes()).hexdigest()
                self.assertEqual(output.with_suffix(".zip.sha256").read_text(),
                                 f"{digest}  {output.name}\n")

    def test_missing_library_or_unsupported_target_does_not_create_output(self):
        for platform, arch in (("linux", "amd64"), ("linux", "386"), ("android", "arm64")):
            with self.subTest(platform=platform, arch=arch):
                with self.assertRaises(ValueError):
                    self.pack(platform, arch)
                self.assertFalse(self.output.exists())

    def test_invalid_header_does_not_create_an_archive(self):
        (self.library / "libofd.so").write_bytes("测试库".encode())
        (self.root / "cmd/ofd-shared/ofd.h").write_text("缺少 ABI 版本")
        with self.assertRaises(ValueError):
            self.pack("linux", "amd64")
        self.assertFalse(self.output.exists())

    def test_windows_package_requires_the_import_library(self):
        (self.library / "libofd.dll").write_bytes("测试库".encode())
        with self.assertRaisesRegex(ValueError, "导入库"):
            self.pack("windows", "amd64")
        self.assertFalse(self.output.exists())

    def test_native_verification_failure_stops_packaging(self):
        (self.library / "libofd.so").write_bytes("测试库".encode())
        with mock.patch.object(PACKAGE, "verify_native", side_effect=ValueError("版本不一致")):
            with self.assertRaises(ValueError):
                self.pack("linux", "amd64", verify=True)
        self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
