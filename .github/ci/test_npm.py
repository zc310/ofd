"""不上传包，验证 npm 平台包、版本检查及发布失败恢复。"""

import importlib.util
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import tarfile
import tempfile
import unittest
from unittest import mock
import urllib.error

SPEC = importlib.util.spec_from_file_location("npm_release", Path(__file__).with_name("npm.py"))
NPM = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(NPM)


class NpmReleaseTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-npm-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.version = "1.2.3"
        self.tag = "v" + self.version
        self.package = self.root / "bindings/nodejs"
        self.package.mkdir(parents=True)
        self.metadata = {
            "name": "@zc310/gofd", "version": self.version,
            "optionalDependencies": NPM.platform_dependencies(self.version),
        }
        (self.root / "Makefile").write_text(f"VERSION ?= {self.version}\n", encoding="utf-8")
        self.write_metadata()
        self.addCleanup(mock.patch.stopall)
        mock.patch("sys.stdout", new_callable=io.StringIO).start()
        mock.patch("sys.stderr", new_callable=io.StringIO).start()

    def write_metadata(self):
        (self.package / "package.json").write_text(json.dumps(self.metadata), encoding="utf-8")
        (self.package / "package-lock.json").write_text(json.dumps({
            "name": self.metadata["name"], "version": self.version,
            "packages": {"": self.metadata},
        }), encoding="utf-8")

    def test_requires_matching_tag_and_exact_platform_versions(self):
        self.assertEqual(NPM.release_version(self.root, self.tag), self.version)
        with self.assertRaises(ValueError):
            NPM.release_version(self.root, "v9.9.9")
        self.metadata["optionalDependencies"]["gofd-linux-x64"] = "9.0.0"
        self.write_metadata()
        with self.assertRaises(ValueError):
            NPM.release_version(self.root, self.tag)

    def test_rejects_stale_package_lock(self):
        (self.package / "package-lock.json").write_text(
            json.dumps({"version": "0.0.0", "packages": {"": self.metadata}}), encoding="utf-8",
        )
        with self.assertRaises(ValueError):
            NPM.release_version(self.root, self.tag)

    def test_existing_unscoped_tag_can_be_republished(self):
        self.metadata["name"] = "gofd"
        self.metadata["optionalDependencies"] = {
            name: self.version for name in self.metadata["optionalDependencies"]
        }
        self.write_metadata()
        self.assertEqual(NPM.release_version(self.root, self.tag), self.version)

    def test_rejects_unrelated_package_names_and_lock_name_mismatches(self):
        self.metadata["name"] = "@another/gofd"
        self.write_metadata()
        with self.assertRaisesRegex(ValueError, "npm 包名"):
            NPM.release_version(self.root, self.tag)
        self.metadata["name"] = "@zc310/gofd"
        self.write_metadata()
        lock_path = self.package / "package-lock.json"
        for field in ("root", "package"):
            with self.subTest(field=field):
                self.write_metadata()
                lock = json.loads(lock_path.read_text(encoding="utf-8"))
                entry = lock if field == "root" else lock["packages"][""]
                entry["name"] = "gofd"
                lock_path.write_text(json.dumps(lock), encoding="utf-8")
                with self.assertRaisesRegex(ValueError, "package-lock.json 包名"):
                    NPM.release_version(self.root, self.tag)

    def test_rejects_alias_version_and_lock_dependency_mismatches(self):
        self.metadata["optionalDependencies"]["gofd-linux-arm64"] = (
            "npm:@zc310/gofd-linux-arm64@9.0.0"
        )
        self.write_metadata()
        with self.assertRaises(ValueError):
            NPM.release_version(self.root, self.tag)
        self.metadata["optionalDependencies"] = NPM.platform_dependencies(self.version)
        self.write_metadata()
        lock_path = self.package / "package-lock.json"
        lock = json.loads(lock_path.read_text(encoding="utf-8"))
        lock["packages"][""]["optionalDependencies"]["gofd-linux-arm64"] = self.version
        lock_path.write_text(json.dumps(lock), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "package-lock.json 平台依赖"):
            NPM.release_version(self.root, self.tag)

    def test_registry_only_treats_404_as_missing(self):
        for status in (404, 401, 429, 500):
            error = urllib.error.HTTPError("https://registry.npmjs.org", status, "", {}, io.BytesIO())
            self.addCleanup(error.close)
            with mock.patch.object(NPM.urllib.request, "urlopen", side_effect=error):
                if status == 404:
                    self.assertFalse(NPM.published("@zc310/gofd", self.version))
                else:
                    with self.assertRaises(RuntimeError):
                        NPM.published("@zc310/gofd", self.version)
        response = mock.MagicMock()
        response.__enter__.return_value = io.BytesIO(json.dumps({
            "name": "@zc310/gofd", "version": self.version,
        }).encode())
        with mock.patch.object(NPM.urllib.request, "urlopen", return_value=response):
            self.assertTrue(NPM.published("@zc310/gofd", self.version))

    def test_scoped_registry_lookup_escapes_package_name(self):
        response = mock.MagicMock()
        response.__enter__.return_value = io.BytesIO(json.dumps({
            "name": "@zc310/gofd-linux-arm64", "version": self.version,
        }).encode())
        with mock.patch.object(NPM.urllib.request, "urlopen", return_value=response) as urlopen:
            self.assertTrue(NPM.published("@zc310/gofd-linux-arm64", self.version))
        self.assertEqual(
            urlopen.call_args.args[0].full_url,
            f"https://registry.npmjs.org/%40zc310%2Fgofd-linux-arm64/{self.version}",
        )

    def test_existing_release_does_not_download_or_publish(self):
        with mock.patch.object(NPM, "published", return_value=True), \
                mock.patch.object(NPM.NATIVE, "require_native_assets") as assets, \
                mock.patch.object(NPM.subprocess, "run") as run:
            NPM.publish(self.root, self.tag, False)
        assets.assert_not_called()
        run.assert_not_called()

    def publish_mocks(self):
        mock.patch.object(NPM, "published", return_value=False).start()
        mock.patch.object(NPM.NATIVE, "require_native_assets", return_value={
            platform: "https://example.invalid/native.zip" for platform in NPM.PLATFORMS
        }).start()
        mock.patch.object(NPM.NATIVE, "download").start()
        mock.patch.object(NPM.NATIVE, "verify_checksum").start()
        mock.patch.object(NPM.NATIVE, "extract_library", return_value=Path("library")).start()
        mock.patch.object(NPM, "build_platform",
                          side_effect=lambda root, platform, *args: Path(platform + ".tgz")).start()
        mock.patch.object(NPM, "build_main", return_value=Path("main.tgz")).start()

    def test_dry_run_never_uploads_or_requires_credentials(self):
        self.publish_mocks()
        with mock.patch.object(NPM.subprocess, "run") as run, \
                mock.patch.dict(os.environ, {}, clear=True):
            NPM.publish(self.root, self.tag, True)
        run.assert_not_called()

    def test_upload_requires_credentials(self):
        self.publish_mocks()
        with mock.patch.dict(os.environ, {}, clear=True), \
                mock.patch.object(NPM.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "NODE_AUTH_TOKEN"):
                NPM.publish(self.root, self.tag, False)
        run.assert_not_called()

    def test_main_publishes_last_and_native_failure_stops_it(self):
        self.publish_mocks()
        with mock.patch.dict(os.environ, {"NODE_AUTH_TOKEN": "test-token"}), \
                mock.patch.object(NPM.subprocess, "run") as run:
            NPM.publish(self.root, self.tag, False)
            self.assertEqual(len(run.call_args_list), 5)
            self.assertEqual(run.call_args_list[-1].args[0][2], "main.tgz")
            run.reset_mock()
            run.side_effect = RuntimeError("native publish failed")
            with self.assertRaises(RuntimeError):
                NPM.publish(self.root, self.tag, False)
            self.assertEqual(run.call_count, 1)

    def test_partial_release_only_retries_missing_packages(self):
        self.publish_mocks()
        with mock.patch.object(NPM, "published",
                                side_effect=lambda name, _: name != "@zc310/gofd-linux-arm64"), \
                mock.patch.dict(os.environ, {"NODE_AUTH_TOKEN": "test-token"}), \
                mock.patch.object(NPM.subprocess, "run") as run:
            NPM.publish(self.root, self.tag, False)
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][2], "linux-arm64.tgz")

    def test_published_platforms_only_publish_missing_scoped_main(self):
        self.publish_mocks()
        with mock.patch.object(
            NPM, "published", side_effect=lambda name, _: name != "@zc310/gofd",
        ) as published, \
                mock.patch.dict(os.environ, {"NODE_AUTH_TOKEN": "test-token"}), \
                mock.patch.object(NPM.subprocess, "run") as run:
            NPM.publish(self.root, self.tag, False)
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][2], "main.tgz")
        self.assertEqual(published.call_args_list[-1].args, ("@zc310/gofd", self.version))

    def publish_error(self, code):
        return subprocess.CalledProcessError(
            1, ["npm", "publish"],
            output=json.dumps({"error": {"code": code, "summary": "上传失败"}}),
            stderr=f"npm error code {code}\n",
        )

    def test_save_conflict_retries_missing_version_then_succeeds(self):
        error = self.publish_error("E409")
        success = subprocess.CompletedProcess(["npm", "publish"], 0, "{}\n", "")
        with mock.patch.object(NPM.subprocess, "run", side_effect=[error, success]) as run, \
                mock.patch.object(NPM, "published", return_value=False) as published, \
                mock.patch.object(NPM.time, "sleep") as sleep:
            NPM.publish_archive(
                Path("arm64.tgz"), Path(".npmrc"), "@zc310/gofd-linux-arm64", self.version,
            )
        self.assertEqual(run.call_count, 2)
        self.assertEqual(run.call_args_list[0], run.call_args_list[1])
        self.assertIn("--json", run.call_args.args[0])
        published.assert_called_once_with("@zc310/gofd-linux-arm64", self.version)
        sleep.assert_called_once_with(10)

    def test_save_conflict_skips_version_that_has_become_visible(self):
        with mock.patch.object(
            NPM.subprocess, "run", side_effect=self.publish_error("E409"),
        ) as run, \
                mock.patch.object(NPM, "published", return_value=True) as published, \
                mock.patch.object(NPM.time, "sleep") as sleep:
            NPM.publish_archive(
                Path("arm64.tgz"), Path(".npmrc"), "@zc310/gofd-linux-arm64", self.version,
            )
        self.assertEqual(run.call_count, 1)
        published.assert_called_once_with("@zc310/gofd-linux-arm64", self.version)
        sleep.assert_not_called()

    def test_persistent_save_conflict_stops_before_publishing_main(self):
        self.publish_mocks()
        error = self.publish_error("E409")
        with mock.patch.dict(os.environ, {"NODE_AUTH_TOKEN": "test-token"}), \
                mock.patch.object(NPM.subprocess, "run", side_effect=error) as run, \
                mock.patch.object(NPM.time, "sleep") as sleep:
            with self.assertRaisesRegex(RuntimeError, "4 次上传后仍返回 E409") as caught:
                NPM.publish(self.root, self.tag, False)
        self.assertEqual(run.call_count, 4)
        self.assertTrue(all(call.args[0][2] == "linux-amd64.tgz" for call in run.call_args_list))
        self.assertEqual(sleep.call_args_list, [mock.call(10), mock.call(20), mock.call(40)])
        self.assertIs(caught.exception.__cause__, error)

    def test_non_conflict_or_unstructured_upload_failures_are_not_retried(self):
        errors = [self.publish_error(code) for code in ("E403", "EOTP", "E429", "E500")]
        errors.extend([
            subprocess.CalledProcessError(1, ["npm", "publish"], output="不是 JSON"),
            subprocess.CalledProcessError(1, ["npm", "publish"], output="[]"),
        ])
        for error in errors:
            with self.subTest(output=error.stdout), \
                    mock.patch.object(NPM.subprocess, "run", side_effect=error) as run, \
                    mock.patch.object(NPM, "published") as published, \
                    mock.patch.object(NPM.time, "sleep") as sleep:
                with self.assertRaises(subprocess.CalledProcessError) as caught:
                    NPM.publish_archive(Path("main.tgz"), Path(".npmrc"), NPM.PACKAGE_NAME, self.version)
                self.assertIs(caught.exception, error)
                self.assertEqual(run.call_count, 1)
                published.assert_not_called()
                sleep.assert_not_called()

    def test_registry_lookup_failure_after_conflict_does_not_trigger_another_upload(self):
        with mock.patch.object(
            NPM.subprocess, "run", side_effect=self.publish_error("E409"),
        ) as run, \
                mock.patch.object(NPM, "published", side_effect=RuntimeError("查询失败")), \
                mock.patch.object(NPM.time, "sleep") as sleep:
            with self.assertRaisesRegex(RuntimeError, "查询失败"):
                NPM.publish_archive(Path("main.tgz"), Path(".npmrc"), NPM.PACKAGE_NAME, self.version)
        self.assertEqual(run.call_count, 1)
        sleep.assert_not_called()

    @unittest.skipUnless(shutil.which("npm"), "未安装 npm")
    def test_actual_tarballs_include_entrypoints_license_and_platform_library(self):
        source = NPM.ROOT
        version = NPM.NATIVE.makefile_version(source)
        output = self.root / "packages"
        main = NPM.build_main(source, output, version)
        self.assertEqual(main.name, f"zc310-gofd-{version}.tgz")
        with tarfile.open(main, "r:gz") as archive:
            self.assertIn("package/src/index.d.ts", archive.getnames())
            self.assertNotIn("package/package-lock.json", archive.getnames())
            metadata = json.load(archive.extractfile("package/package.json"))
            self.assertEqual(metadata["name"], "@zc310/gofd")
            self.assertEqual(
                metadata["optionalDependencies"]["gofd-linux-arm64"],
                f"npm:@zc310/gofd-linux-arm64@{version}",
            )
        library = self.root / "library"
        library.write_bytes(b"native-bytes")
        for platform in NPM.PLATFORMS:
            native = NPM.build_platform(source, platform, library, output, version)
            with tarfile.open(native, "r:gz") as archive:
                metadata = json.load(archive.extractfile("package/package.json"))
                system, arch, filename = NPM.PLATFORMS[platform]
                self.assertEqual(metadata["name"], f"@zc310/gofd-{system}-{arch}")
                self.assertEqual(native.name, f"zc310-gofd-{system}-{arch}-{version}.tgz")
                self.assertEqual(metadata["os"], [system])
                self.assertEqual(metadata["cpu"], [arch])
                if system == "linux":
                    self.assertEqual(metadata["libc"], ["glibc"])
                self.assertEqual(archive.extractfile("package/" + filename).read(), b"native-bytes")

    @unittest.skipUnless(shutil.which("npm"), "未安装 npm")
    def test_legacy_tag_tarball_uses_scoped_aliases_without_modifying_source(self):
        shutil.copytree(
            NPM.ROOT / "bindings/nodejs/src", self.package / "src",
        )
        shutil.copy2(NPM.ROOT / "LICENSE", self.root / "LICENSE")
        self.metadata["name"] = "gofd"
        self.metadata["files"] = ["src", "LICENSE", "README.md"]
        self.metadata["optionalDependencies"] = {
            name: self.version for name in self.metadata["optionalDependencies"]
        }
        self.write_metadata()
        readme = (
            "# gofd：Node.js SDK\n\nnpm install gofd\n"
            "import { converter } from 'gofd';\n"
            "const gofd = require('gofd');\n"
            "import { convert } from 'gofd/converter';\n"
            "包版本见 `gofd/package.json`；平台包 `gofd-linux-arm64`。\n"
        )
        (self.package / "README.md").write_text(readme, encoding="utf-8")
        original = (self.package / "package.json").read_bytes()
        version = NPM.release_version(self.root, self.tag)
        main = NPM.build_main(self.root, self.root / "packages", version)
        with tarfile.open(main, "r:gz") as archive:
            metadata = json.load(archive.extractfile("package/package.json"))
            packed_readme = archive.extractfile("package/README.md").read().decode("utf-8")
        self.assertEqual(metadata["name"], "@zc310/gofd")
        self.assertIn("npm install @zc310/gofd", packed_readme)
        self.assertIn("from '@zc310/gofd';", packed_readme)
        self.assertIn("require('@zc310/gofd')", packed_readme)
        self.assertIn("from '@zc310/gofd/converter';", packed_readme)
        self.assertIn("`@zc310/gofd/package.json`", packed_readme)
        self.assertIn("`@zc310/gofd-linux-arm64`", packed_readme)
        self.assertEqual(metadata["optionalDependencies"], {
            f"gofd-{system}-{arch}": f"npm:@zc310/gofd-{system}-{arch}@{self.version}"
            for system, arch, _ in NPM.PLATFORMS.values()
        })
        self.assertEqual((self.package / "package.json").read_bytes(), original)
        self.assertEqual((self.package / "README.md").read_text(encoding="utf-8"), readme)


if __name__ == "__main__":
    unittest.main()
