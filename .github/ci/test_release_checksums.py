"""验证 Release 校验清单的生成顺序、内容和失败处理。"""

import hashlib
from pathlib import Path
import shutil
import subprocess
import tempfile
import textwrap
import unittest


WORKFLOW = Path(__file__).resolve().parents[1] / "workflows/release.yml"


def checksum_step():
    """提取发布工作流中实际执行的校验清单命令。"""
    content = WORKFLOW.read_text(encoding="utf-8")
    marker = "      - name: Generate SHA256SUMS\n"
    section = content.split(marker, 1)[1].split("\n      - name:", 1)[0]
    script = section.split("        run: |\n", 1)[1]
    return textwrap.dedent(script)


@unittest.skipUnless(shutil.which("bash") and shutil.which("sha256sum"),
                     "校验清单检查需要 Bash 和 sha256sum")
class ReleaseChecksumsTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-release-checksums-")
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.assets = self.root / "release-assets"
        self.assets.mkdir()

    def run_step(self):
        return subprocess.run(
            ["bash", "-e", "-o", "pipefail", "-c", checksum_step()],
            cwd=self.root, capture_output=True, text=True,
        )

    def test_hashes_uploaded_assets_and_keeps_existing_sidecars(self):
        files = {
            "pagediff-linux-universal.zip": b"linux universal",
            "pagediff-windows-universal.zip": b"windows universal",
            "viewer.dmg": b"macOS",
            "viewer.deb": b"deb",
            "viewer.rpm": b"rpm",
            "viewer setup.exe": b"windows installer",
            "viewer.apk": b"android",
            "gofd-native-linux-amd64.zip": b"native library",
        }
        name = "gofd-native-linux-amd64.zip"
        files[name + ".sha256"] = f"{hashlib.sha256(files[name]).hexdigest()}  {name}\n".encode()
        for name, content in files.items():
            (self.assets / name).write_bytes(content)
        manifest = self.assets / "SHA256SUMS"
        manifest.write_text("stale manifest\n", encoding="utf-8")
        expected = "".join(
            f"{hashlib.sha256(files[name]).hexdigest()}  {name}\n"
            for name in sorted(files)
        )
        for _ in range(2):
            result = self.run_step()
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertEqual(manifest.read_text(encoding="utf-8"), expected)
        self.assertEqual((self.assets / "gofd-native-linux-amd64.zip.sha256").read_bytes(),
                         files["gofd-native-linux-amd64.zip.sha256"])
        result = subprocess.run(
            ["sha256sum", "--check", "gofd-native-linux-amd64.zip.sha256"],
            cwd=self.assets, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

        downloaded = self.root / "downloaded"
        downloaded.mkdir()
        name = "pagediff-windows-universal.zip"
        (downloaded / name).write_bytes(files[name])
        (downloaded / "SHA256SUMS").write_text(expected, encoding="utf-8")
        result = subprocess.run(
            ["sha256sum", "--check", "--ignore-missing", "SHA256SUMS"],
            cwd=downloaded, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn(f"{name}: OK", result.stdout)

    def test_empty_assets_do_not_replace_existing_manifest(self):
        manifest = self.assets / "SHA256SUMS"
        manifest.write_text("previous manifest\n", encoding="utf-8")
        result = self.run_step()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("没有可生成校验和的发布附件", result.stderr)
        self.assertEqual(manifest.read_text(encoding="utf-8"), "previous manifest\n")

    def test_directory_is_rejected_before_replacing_manifest(self):
        manifest = self.assets / "SHA256SUMS"
        manifest.write_text("previous manifest\n", encoding="utf-8")
        (self.assets / "unexpected-directory").mkdir()
        result = self.run_step()
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("发布附件不是文件", result.stderr)
        self.assertEqual(manifest.read_text(encoding="utf-8"), "previous manifest\n")

    def test_manifest_is_generated_after_universal_zips_and_before_publication(self):
        content = WORKFLOW.read_text(encoding="utf-8")
        checksum = content.index("      - name: Generate SHA256SUMS")
        self.assertLess(content.index("      - name: Assemble PageDiff Linux universal ZIP"), checksum)
        self.assertLess(content.index("      - name: Assemble PageDiff Windows universal ZIP"), checksum)
        self.assertLess(checksum, content.index("      - name: Publish release and build assets"))


if __name__ == "__main__":
    unittest.main()
