"""不访问网络或上传 crate，验证发布前置条件与失败恢复。"""

import importlib.util
import io
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock
import urllib.error


SPEC = importlib.util.spec_from_file_location("crates_release", Path(__file__).with_name("crates.py"))
CRATES = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(CRATES)


class CratesReleaseTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-crates-test-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        # 使用独立测试版本，不依赖当前发行版本或工作区状态。
        self.version = "1.2.3"
        self.tag = "v" + self.version
        self.write("Makefile", f"VERSION ?= {self.version}\n")
        self.write("LICENSE", "唯一维护的测试许可证\n")
        self.write("bindings/rust/Cargo.toml", f'[workspace.package]\nversion = "{self.version}"\n')
        for name, member in CRATES.PACKAGES:
            text = f'[package]\nname = "{name}"\nversion.workspace = true\n'
            if name == "gofd":
                text += f'[dependencies]\ngofd-sys = {{ version = "{self.version}" }}\n'
            self.write(f"bindings/rust/{member}/Cargo.toml", text)
        self.write("bindings/rust/Cargo.lock", "".join(
            f'[[package]]\nname = "{name}"\nversion = "{self.version}"\n'
            for name, _ in CRATES.PACKAGES
        ))
        self.addCleanup(mock.patch.stopall)
        mock.patch("sys.stdout", new_callable=io.StringIO).start()
        mock.patch.dict(os.environ, {}, clear=True).start()
        self.native_assets = mock.patch.object(CRATES, "require_native_assets").start()

    def write(self, name, content):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)

    def test_accepts_matching_release_versions(self):
        self.assertEqual(CRATES.release_version(self.root, self.tag), self.version)

    def test_cli_checks_release_source_outside_the_publisher_checkout(self):
        result = CRATES.subprocess.run(
            [sys.executable, "-B", str(Path(CRATES.__file__).resolve()), "check",
             "--root", str(self.root), "--tag", self.tag],
            cwd=self.root, capture_output=True, text=True, check=True,
        )
        self.assertIn(f"发行版本检查通过：{self.version}", result.stdout)

    def test_cli_defaults_to_the_publisher_checkout(self):
        with mock.patch.object(sys, "argv", ["crates.py", "check", "--tag", self.tag]), \
                mock.patch.object(CRATES, "release_version", return_value=self.version) as check:
            CRATES.main()
        check.assert_called_once_with(CRATES.ROOT, self.tag)

    def test_cli_packages_and_publishes_only_the_selected_release_source(self):
        for command in ("package", "dry-run", "publish"):
            with self.subTest(command=command), \
                    mock.patch.object(sys, "argv", [
                        "crates.py", command, "--root", str(self.root), "--tag", self.tag,
                    ]), \
                    mock.patch.dict(os.environ, {"CARGO_REGISTRY_TOKEN": "test-only"}), \
                    mock.patch.object(CRATES, "published", return_value=False), \
                    mock.patch.object(CRATES.subprocess, "run") as run:
                CRATES.main()
                arguments = run.call_args.args[0]
                manifest = arguments[arguments.index("--manifest-path") + 1]
                self.assertEqual(manifest, str(self.root / "bindings/rust/Cargo.toml"))
                self.assertEqual(run.call_args.kwargs["cwd"], self.root)
                self.assertEqual("--dry-run" in arguments, command == "dry-run")
                for _, member in CRATES.PACKAGES:
                    self.assertFalse((self.root / "bindings/rust" / member / "LICENSE").exists())

    def test_rejects_tag_workspace_dependency_and_lock_mismatches(self):
        cases = [
            ("Makefile", "VERSION ?= 9.0.0\n"),
            ("bindings/rust/Cargo.toml", '[workspace.package]\nversion = "9.0.0"\n'),
            ("bindings/rust/ofd/Cargo.toml",
             '[package]\nname = "gofd"\nversion.workspace = true\n'
             '[dependencies]\ngofd-sys = { version = "9.0.0" }\n'),
            ("bindings/rust/Cargo.lock", '[[package]]\nname = "gofd"\nversion = "9.0.0"\n'),
        ]
        for name, content in cases:
            with self.subTest(name=name):
                path = self.root / name
                original = path.read_text()
                path.write_text(content)
                try:
                    with self.assertRaises(ValueError):
                        CRATES.release_version(self.root, self.tag)
                finally:
                    path.write_text(original)

    def test_dry_run_checks_both_packages_in_dependency_order_without_credentials(self):
        with mock.patch.object(CRATES, "published", return_value=False), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            CRATES.publish(self.root, self.tag, dry_run=True)
        arguments = run.call_args.args[0]
        self.assertEqual(arguments[-5:], ["--package", "gofd-sys", "--package", "gofd", "--dry-run"])
        self.assertIn("--allow-dirty", arguments)
        self.assertNotIn("--no-verify", arguments)

    def test_publish_requires_a_secret_before_starting_cargo(self):
        with mock.patch.object(CRATES, "published", return_value=False), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "CARGO_REGISTRY_TOKEN"):
                CRATES.publish(self.root, self.tag, dry_run=False)
            run.assert_not_called()

    def test_resume_only_publishes_the_missing_package(self):
        with mock.patch.dict(os.environ, {"CARGO_REGISTRY_TOKEN": "test-only"}), \
                mock.patch.object(CRATES, "published", side_effect=[True, False]), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            CRATES.publish(self.root, self.tag, dry_run=False)
        arguments = run.call_args.args[0]
        self.assertEqual(arguments[-2:], ["--package", "gofd"])
        self.assertNotIn("--dry-run", arguments)
        self.assertNotIn("test-only", arguments)

    def test_existing_versions_skip_cargo_and_do_not_need_a_secret(self):
        with mock.patch.object(CRATES, "published", return_value=True), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            CRATES.publish(self.root, self.tag, dry_run=False)
            run.assert_not_called()

    def test_registry_failure_stops_before_publishing_either_package(self):
        with mock.patch.object(CRATES, "published", side_effect=[False, RuntimeError("限流")]), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            with self.assertRaises(RuntimeError):
                CRATES.publish(self.root, self.tag, dry_run=True)
            run.assert_not_called()

    def test_registry_treats_only_404_as_unpublished(self):
        for code in (404, 403, 429, 500):
            with self.subTest(code=code):
                error = urllib.error.HTTPError("https://crates.io", code, "", {}, None)
                self.addCleanup(error.close)
                with mock.patch.object(CRATES.urllib.request, "urlopen", side_effect=error):
                    if code == 404:
                        self.assertFalse(CRATES.published("gofd", self.version))
                    else:
                        with self.assertRaises(RuntimeError):
                            CRATES.published("gofd", self.version)

    def test_registry_network_failure_is_not_treated_as_an_unpublished_version(self):
        error = urllib.error.URLError("连接失败")
        with mock.patch.object(CRATES.urllib.request, "urlopen", side_effect=error):
            with self.assertRaises(RuntimeError):
                CRATES.published("gofd", self.version)

    def test_native_asset_failure_prevents_publishing(self):
        self.native_assets.side_effect = ValueError("缺少预编译包")
        with mock.patch.object(CRATES, "published", return_value=False), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "预编译包"):
                CRATES.publish(self.root, self.tag, dry_run=True)
            run.assert_not_called()

    def test_package_contains_licenses_only_during_cargo_and_cleans_up_after_failure(self):
        paths = [self.root / "bindings/rust" / member / "LICENSE"
                 for _, member in CRATES.PACKAGES]

        def verify_then_fail(*_, **__):
            for path in paths:
                self.assertEqual(path.read_bytes(), (self.root / "LICENSE").read_bytes())
            raise CRATES.subprocess.CalledProcessError(101, "cargo")

        with mock.patch.object(CRATES.subprocess, "run", side_effect=verify_then_fail):
            with self.assertRaises(CRATES.subprocess.CalledProcessError):
                CRATES.package(self.root, self.tag)
        self.assertTrue(all(not path.exists() for path in paths))

    def test_dry_run_automatically_prepares_and_cleans_licenses(self):
        paths = [self.root / "bindings/rust" / member / "LICENSE"
                 for _, member in CRATES.PACKAGES]

        def verify(*_, **__):
            self.assertTrue(all(path.read_bytes() == (self.root / "LICENSE").read_bytes()
                                for path in paths))

        with mock.patch.object(CRATES, "published", return_value=False), \
                mock.patch.object(CRATES.subprocess, "run", side_effect=verify):
            CRATES.publish(self.root, self.tag, dry_run=True)
        self.assertTrue(all(not path.exists() for path in paths))

    def test_existing_license_is_preserved_and_mismatched_license_is_not_overwritten(self):
        path = self.root / "bindings/rust/ofd/LICENSE"
        contents = (self.root / "LICENSE").read_bytes()
        path.write_bytes(contents)
        with CRATES.package_licenses(self.root):
            self.assertEqual(path.read_bytes(), contents)
        self.assertEqual(path.read_bytes(), contents)
        path.write_text("用户修改的许可证")
        with self.assertRaises(ValueError):
            with CRATES.package_licenses(self.root):
                self.fail("不能使用不同的许可证继续打包")
        self.assertEqual(path.read_text(), "用户修改的许可证")
        self.assertFalse((self.root / "bindings/rust/ofd-sys/LICENSE").exists())

    def test_dirty_source_is_rejected_before_generating_licenses_or_running_cargo(self):
        (self.root / ".git").mkdir()
        with mock.patch.object(CRATES.subprocess, "check_output", return_value=b" M src/lib.rs\n"), \
                mock.patch.object(CRATES.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "提交源码"):
                CRATES.package(self.root, self.tag)
            run.assert_not_called()
        for _, member in CRATES.PACKAGES:
            self.assertFalse((self.root / "bindings/rust" / member / "LICENSE").exists())


class NativeAssetsTest(unittest.TestCase):
    def setUp(self):
        environment = mock.patch.dict(os.environ, {}, clear=True)
        environment.start()
        self.addCleanup(environment.stop)
        self.release = {"draft": False, "assets": [
            {"name": f"gofd-native-{platform}.zip{suffix}"}
            for platform in CRATES.NATIVE_PLATFORMS
            for suffix in ("", ".sha256")
        ]}

    def check(self):
        response = io.BytesIO(json.dumps(self.release).encode())
        with mock.patch.object(CRATES.urllib.request, "urlopen", return_value=response) as urlopen:
            CRATES.require_native_assets("v1.2.3")
        return urlopen.call_args.args[0]

    def test_accepts_complete_native_assets(self):
        request = self.check()
        self.assertFalse(request.has_header("Authorization"))

    def test_native_asset_query_uses_github_token_with_gh_token_priority(self):
        cases = [
            ({"GH_TOKEN": "gh-test"}, "gh-test"),
            ({"GITHUB_TOKEN": "github-test"}, "github-test"),
            ({"GH_TOKEN": "gh-test", "GITHUB_TOKEN": "github-test"}, "gh-test"),
            ({"GH_TOKEN": "", "GITHUB_TOKEN": "github-test"}, "github-test"),
        ]
        for environment, expected in cases:
            with self.subTest(environment=environment), \
                    mock.patch.dict(os.environ, environment, clear=True):
                request = self.check()
                self.assertEqual(request.get_header("Authorization"), f"Bearer {expected}")
                self.assertEqual(
                    request.full_url,
                    "https://api.github.com/repos/zc310/ofd/releases/tags/v1.2.3",
                )

    def test_native_asset_query_failures_stop_release_verification(self):
        for code in (401, 403, 404, 429, 500):
            with self.subTest(code=code):
                error = urllib.error.HTTPError("https://api.github.com", code, "", {}, None)
                self.addCleanup(error.close)
                with mock.patch.object(CRATES.urllib.request, "urlopen", side_effect=error):
                    with self.assertRaisesRegex(RuntimeError, "查询 GitHub Release"):
                        CRATES.require_native_assets("v1.2.3")

    def test_rejects_missing_archive_or_checksum(self):
        for index in (0, 1):
            with self.subTest(index=index):
                asset = self.release["assets"].pop(index)
                try:
                    with self.assertRaises(ValueError):
                        self.check()
                finally:
                    self.release["assets"].insert(index, asset)

    def test_rejects_draft_releases(self):
        self.release["draft"] = True
        with self.assertRaises(ValueError):
            self.check()


if __name__ == "__main__":
    unittest.main()
