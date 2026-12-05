"""不访问网络或上传包，验证 PyPI 发布前置条件与失败恢复。"""

import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
from unittest import mock
import urllib.error
import zipfile

SPEC = importlib.util.spec_from_file_location("pypi_release", Path(__file__).with_name("pypi.py"))
PYPI = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PYPI)


class FakeResponse:
    def __init__(self, payload):
        self.payload = payload

    def __enter__(self):
        return self

    def __exit__(self, *args):
        return False

    def read(self):
        return json.dumps(self.payload).encode()


class PyPIReleaseTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-pypi-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.version = "1.2.3"
        self.tag = "v" + self.version
        self.write("Makefile", f"VERSION ?= {self.version}\n")
        self.write(
            "bindings/python/pyproject.toml",
            f'[project]\nname = "gofd"\nversion = "{self.version}"\n',
        )
        self.write("bindings/python/src/gofd/__init__.py", f'__version__ = "{self.version}"\n')
        self.addCleanup(mock.patch.stopall)
        mock.patch("sys.stdout", new_callable=io.StringIO).start()
        mock.patch.dict(os.environ, {}, clear=True).start()

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8")

    def test_accepts_matching_release_versions(self):
        self.assertEqual(PYPI.release_version(self.root, self.tag), self.version)

    def test_rejects_tag_package_and_module_mismatches(self):
        cases = [
            ("Makefile", f"VERSION ?= 9.0.0\n"),
            ("bindings/python/pyproject.toml",
             '[project]\nname = "gofd"\nversion = "9.0.0"\n'),
            ("bindings/python/src/gofd/__init__.py", '__version__ = "9.0.0"\n'),
        ]
        for name, content in cases:
            with self.subTest(name=name):
                path = self.root / name
                original = path.read_text(encoding="utf-8")
                path.write_text(content, encoding="utf-8")
                try:
                    with self.assertRaises(ValueError):
                        PYPI.release_version(self.root, self.tag)
                finally:
                    path.write_text(original, encoding="utf-8")
        with self.assertRaises(ValueError):
            PYPI.release_version(self.root, "v9.9.9")

    def test_wheel_filename_uses_platform_tag(self):
        self.assertEqual(
            PYPI.wheel_filename(self.version, "linux-arm64"),
            f"gofd-{self.version}-py3-none-manylinux_2_34_aarch64.whl",
        )

    def test_published_files_treats_only_404_as_missing(self):
        response = FakeResponse({"urls": [{"filename": "gofd-1.2.3-py3-none-any.whl"}]})
        with mock.patch.object(PYPI.urllib.request, "urlopen", return_value=response) as open_call:
            self.assertEqual(PYPI.published_files(self.version), {"gofd-1.2.3-py3-none-any.whl"})
            self.assertEqual(open_call.call_count, 1)

        not_found = urllib.error.HTTPError(
            "https://pypi.org", 404, "Not Found", {}, io.BytesIO(b""),
        )
        with mock.patch.object(PYPI.urllib.request, "urlopen", side_effect=not_found):
            self.assertEqual(PYPI.published_files(self.version), set())

        failure = urllib.error.HTTPError(
            "https://pypi.org", 500, "Server Error", {}, io.BytesIO(b""),
        )
        with mock.patch.object(PYPI.urllib.request, "urlopen", side_effect=failure):
            with self.assertRaises(RuntimeError):
                PYPI.published_files(self.version)

    def test_require_native_assets_requires_selected_platforms(self):
        archive = "gofd-native-linux-amd64.zip"
        release = {
            "draft": False,
            "assets": [
                {"name": archive, "browser_download_url": "https://example.invalid/"},
                {"name": archive + ".sha256", "browser_download_url": "https://example.invalid/"},
            ],
        }
        with mock.patch.object(PYPI, "github_release", return_value=release):
            assets = PYPI.require_native_assets(self.tag, ("linux-amd64",))
            self.assertEqual(assets["linux-amd64"], "https://example.invalid/")
            with self.assertRaises(ValueError):
                PYPI.require_native_assets(self.tag, ("linux-arm64",))

    def test_publish_skips_existing_wheels(self):
        existing = {
            PYPI.wheel_filename(self.version, platform)
            for platform in PYPI.DEFAULT_PLATFORMS
        }
        with mock.patch.object(PYPI, "published_files", return_value=existing), \
                mock.patch.object(PYPI, "require_native_assets") as require:
            PYPI.publish(self.root, self.tag, True, PYPI.DEFAULT_PLATFORMS)
        require.assert_not_called()

    def test_publish_requires_token_before_upload(self):
        with mock.patch.object(PYPI, "published_files", return_value=set()), \
                mock.patch.object(
                    PYPI, "require_native_assets",
                    return_value={"linux-amd64": "https://example.invalid/native.zip"},
                ), \
                mock.patch.object(PYPI, "download"), \
                mock.patch.object(PYPI, "verify_checksum"), \
                mock.patch.object(PYPI, "extract_library", return_value=Path("libofd.so")), \
                mock.patch.object(PYPI, "build_wheel", return_value=Path("wheel.whl")):
            with self.assertRaisesRegex(ValueError, "PYPI_API_TOKEN"):
                PYPI.publish(self.root, self.tag, False, ("linux-amd64",))

    def prepare_package_source(self):
        if importlib.util.find_spec("setuptools") is None:
            self.skipTest("未安装 setuptools")
        shutil.rmtree(self.root / "bindings/python")
        shutil.copytree(
            PYPI.ROOT / "bindings/python", self.root / "bindings/python",
            ignore=shutil.ignore_patterns("build", "*.egg-info", "__pycache__", ".venv"),
        )
        shutil.copy2(PYPI.ROOT / "LICENSE", self.root / "LICENSE")

    def test_package_builds_platform_wheel(self):
        self.prepare_package_source()
        project = PYPI.tomllib.loads(
            (self.root / "bindings/python/pyproject.toml").read_text(encoding="utf-8"),
        )["project"]
        classifier = "Topic :: Multimedia :: Graphics :: Graphics Conversion"
        self.assertIn(classifier, project["classifiers"])
        self.assertNotIn("Topic :: Multimedia :: Graphics :: Conversion", project["classifiers"])
        library = self.root / "libofd.so"
        library.write_bytes(b"dummy")
        output = self.root / "wheels"
        version = PYPI.package_version(self.root)
        wheel = PYPI.build_wheel(self.root, "linux-amd64", library, output, version)
        with zipfile.ZipFile(wheel) as archive:
            self.assertIn("gofd/native/libofd.so", archive.namelist())
            metadata = archive.read(f"gofd-{version}.dist-info/WHEEL").decode("utf-8")
            package_metadata = archive.read(f"gofd-{version}.dist-info/METADATA").decode("utf-8")
            self.assertEqual(
                archive.read(f"gofd-{version}.dist-info/licenses/LICENSE"),
                (self.root / "LICENSE").read_bytes(),
            )
        self.assertIn("Tag: py3-none-manylinux_2_34_x86_64", metadata)
        self.assertIn("License-Expression: Apache-2.0", package_metadata)
        self.assertIn(f"Classifier: {classifier}\n", package_metadata)

    def test_legacy_tag_wheel_repairs_classifier_without_modifying_release_source(self):
        self.prepare_package_source()
        pyproject = self.root / "bindings/python/pyproject.toml"
        legacy = pyproject.read_text(encoding="utf-8").replace(
            "Topic :: Multimedia :: Graphics :: Graphics Conversion",
            "Topic :: Multimedia :: Graphics :: Conversion",
        )
        pyproject.write_text(legacy, encoding="utf-8")
        original = pyproject.read_bytes()
        library = self.root / "libofd.so"
        library.write_bytes(b"dummy")
        version = PYPI.package_version(self.root)
        wheel = PYPI.build_wheel(self.root, "linux-amd64", library, self.root / "wheels", version)
        with zipfile.ZipFile(wheel) as archive:
            metadata = archive.read(f"gofd-{version}.dist-info/METADATA").decode("utf-8")
        self.assertIn(
            "Classifier: Topic :: Multimedia :: Graphics :: Graphics Conversion\n", metadata,
        )
        self.assertNotIn("Classifier: Topic :: Multimedia :: Graphics :: Conversion\n", metadata)
        self.assertEqual(pyproject.read_bytes(), original)

    def test_cli_checks_release_source_outside_the_publisher_checkout(self):
        result = subprocess.run(
            [sys.executable, "-B", str(Path(PYPI.__file__).resolve()), "check",
             "--root", str(self.root), "--tag", self.tag],
            cwd=self.root, capture_output=True, text=True, check=True,
        )
        self.assertIn(f"发行版本检查通过：{self.version}", result.stdout)


if __name__ == "__main__":
    unittest.main()
