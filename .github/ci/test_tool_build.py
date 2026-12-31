"""检查命令行工具的构建参数和 Linux 产物链接方式。"""

from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

from verify_release_cgo import verify_archive, verify_binary, verify_release


ROOT = Path(__file__).resolve().parents[2]
LINUX_TOOLS = {
    "ofd-analyzer",
    "ofd-archive",
    "ofd-compare",
    "ofd-converter",
    "ofd-creator",
    "ofd-crypt",
    "ofd-invoice",
    "ofd-seal",
    "ofd-server",
    "ofd-signer-demo",
    "ofd-thumbnailer",
    "ofd-validator",
    "pdf-compare",
}


@unittest.skipUnless(
    sys.platform == "linux" and shutil.which("make") and shutil.which("go"),
    "命令行构建检查需要 Linux、make 和 Go",
)
class ToolBuildTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="ofd-tool-build-")
        self.addCleanup(self.temporary.cleanup)
        self.build = Path(self.temporary.name) / "build"
        self.arch = subprocess.check_output(
            ["go", "env", "GOHOSTARCH"], cwd=ROOT, text=True,
        ).strip()

    def run_make(self, *arguments):
        result = subprocess.run(
            ["make", *arguments, f"BUILD_DIR={self.build}"],
            cwd=ROOT, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        return result.stdout

    def assert_build_settings(self, binary, goos, goarch):
        result = subprocess.run(
            ["go", "version", "-m", str(binary)],
            cwd=ROOT, capture_output=True, text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        for key, value in (("CGO_ENABLED", "0"), ("GOOS", goos), ("GOARCH", goarch)):
            self.assertRegex(result.stdout, rf"(?m)^\s*build\s+{key}={re.escape(value)}$")

    def test_linux_tools_disable_cgo_when_requested(self):
        readelf = shutil.which("readelf")
        self.assertIsNotNone(readelf, "检查 Linux 产物的动态依赖需要 readelf")
        self.run_make(
            "-j3", "build-tools", "GOOS=linux", f"GOARCH={self.arch}", "CGO_ENABLED=0",
        )
        directory = self.build / "bin" / f"linux-{self.arch}"
        binaries = {path.name for path in directory.iterdir() if path.is_file()}
        self.assertEqual(binaries, LINUX_TOOLS)
        for name in sorted(binaries):
            with self.subTest(tool=name):
                binary = directory / name
                self.assert_build_settings(binary, "linux", self.arch)
                verify_binary(binary, "linux", self.arch)
                segments = subprocess.check_output(
                    [readelf, "-lW", str(binary)], text=True,
                )
                dynamic = subprocess.check_output(
                    [readelf, "-dW", str(binary)], text=True,
                )
                self.assertNotRegex(segments, r"(?m)^\s*INTERP\s")
                self.assertNotIn("(NEEDED)", dynamic)

    def test_cross_compiled_server_disables_cgo(self):
        targets = [
            ("linux", "arm64" if self.arch != "arm64" else "amd64"),
            ("windows", "amd64"),
            ("windows", "arm64"),
            ("darwin", "amd64"),
            ("darwin", "arm64"),
        ]
        for goos, goarch in targets:
            with self.subTest(goos=goos, goarch=goarch):
                suffix = ".exe" if goos == "windows" else ""
                binary = self.build / "bin" / f"{goos}-{goarch}" / f"ofd-server{suffix}"
                self.run_make(
                    str(binary), f"GOOS={goos}", f"GOARCH={goarch}", "CGO_ENABLED=0",
                )
                self.assert_build_settings(binary, goos, goarch)

    def test_pagediff_and_viewer_respect_cgo_settings(self):
        self.run_make(
            "build-pagediff", "GOOS=linux", f"GOARCH={self.arch}", "CGO_ENABLED=0",
        )
        binary = self.build / "bin" / f"linux-{self.arch}" / "pagediff"
        self.assert_build_settings(binary, "linux", self.arch)

        viewer = self.build / "bin" / f"linux-{self.arch}" / "ofd-viewer"
        output = self.run_make(
            "-n", str(viewer), "GOOS=linux", f"GOARCH={self.arch}", "CGO_ENABLED=1",
        )
        self.assertRegex(output, r"CGO_ENABLED=1 .*go build .*./cmd/ofd-viewer")

    def test_release_checker_rejects_enabled_cgo_and_checks_zip(self):
        binary = self.build / "bin" / f"linux-{self.arch}" / "ofd-server"
        self.run_make(
            str(binary), "GOOS=linux", f"GOARCH={self.arch}", "CGO_ENABLED=1",
        )
        with self.assertRaisesRegex(ValueError, "CGO_ENABLED=1"):
            verify_binary(binary, "linux", self.arch)
        archive = self.build / "server.zip"
        with zipfile.ZipFile(archive, "w") as package:
            package.write(binary, "ofd-server/ofd-server")
        with self.assertRaisesRegex(ValueError, "CGO_ENABLED=1"):
            verify_archive(archive, "ofd-server", "linux", self.arch, self.build)

        self.run_make(
            str(binary), "GOOS=linux", f"GOARCH={self.arch}", "CGO_ENABLED=0",
        )
        with zipfile.ZipFile(archive, "w") as package:
            package.write(binary, "ofd-server/ofd-server")
        verify_archive(archive, "ofd-server", "linux", self.arch, self.build)
        with self.assertRaisesRegex(ValueError, "GOARCH"):
            other_arch = "arm64" if self.arch != "arm64" else "amd64"
            verify_archive(archive, "ofd-server", "linux", other_arch, self.build)
        with self.assertRaisesRegex(ValueError, "缺少"):
            verify_release(self.build, "linux", self.arch)


if __name__ == "__main__":
    unittest.main()
