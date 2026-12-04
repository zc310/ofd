#!/usr/bin/env python3
"""保护 Gio 应用元数据、签名顺序和 DMG 启动失败时的清理。"""

from pathlib import Path
import plistlib
import subprocess
import tempfile
import unittest
from unittest.mock import Mock, patch

import macos


class MacOSPackagingTests(unittest.TestCase):
    def test_minimum_os_rejects_runner_default_macos_26(self):
        for output, rejected in (
            ("platform MACOS\nminos 13.0\nsdk 26.5\n", False),
            ("platform MACOS\nminos 26.0\nsdk 26.5\n", True),
            ("platform MACOS\nminos 13.1\nsdk 26.5\n", True),
            ("", True),
        ):
            with self.subTest(output=output):
                result = subprocess.CompletedProcess([], 0, stdout=output)
                with patch.object(macos.subprocess, "run", return_value=result):
                    if rejected:
                        with self.assertRaises(ValueError):
                            macos.verify_minimum_os(Path("OFD Viewer"))
                    else:
                        macos.verify_minimum_os(Path("OFD Viewer"))

    def test_prepare_fixes_bundle_before_signing(self):
        with tempfile.TemporaryDirectory() as temp:
            app = Path(temp) / "OFD Viewer.app"
            plist = app / "Contents/Info.plist"
            plist.parent.mkdir(parents=True)
            plist.write_bytes(plistlib.dumps({
                "CFBundlePackageType": "BNDL",
                "CFBundleExecutable": "OFD Viewer",
                "CFBundleIdentifier": "io.github.zc310.ofd",
            }))

            def sign(command, **kwargs):
                info = plistlib.loads(plist.read_bytes())
                self.assertEqual(info["CFBundlePackageType"], "APPL")
                self.assertEqual(info["CFBundleShortVersionString"], "1.2.3")
                self.assertEqual(info["CFBundleVersion"], "1.2.3")
                self.assertEqual(info["LSMinimumSystemVersion"], "13.0")
                self.assertEqual(info["CFBundleExecutable"], "OFD Viewer")
                self.assertEqual(command, ["codesign", "--force", "--sign", "-", str(app)])
                self.assertTrue(kwargs["check"])

            with patch.object(macos.subprocess, "run", side_effect=sign) as run:
                macos.prepare_app(app, "1.2.3-rc.1")
            run.assert_called_once()

    def test_verify_rejects_wrong_binary_version(self):
        with tempfile.TemporaryDirectory() as temp:
            app = Path(temp) / "OFD Viewer.app"
            plist = app / "Contents/Info.plist"
            plist.parent.mkdir(parents=True)
            plist.write_bytes(plistlib.dumps({
                "CFBundlePackageType": "APPL",
                "LSMinimumSystemVersion": "13.0",
                "CFBundleExecutable": "OFD Viewer",
            }))
            result = subprocess.CompletedProcess([], 0, stdout="old-version\n")
            with patch.object(macos, "verify_minimum_os"):
                with patch.object(macos.subprocess, "run", return_value=result) as run:
                    with self.assertRaisesRegex(ValueError, "应用版本不匹配"):
                        macos.verify_app(app, "amd64", "1.2.3")
            self.assertIn(unittest.mock.call(
                ["lipo", str(app / "Contents/MacOS/OFD Viewer"), "-verify_arch", "x86_64"],
                check=True), run.call_args_list)

    def test_startup_rejects_immediate_exit_including_success(self):
        for code in (0, 1):
            with self.subTest(code=code):
                process = Mock(returncode=code)
                process.communicate.return_value = ("启动日志", None)
                with patch.object(macos.subprocess, "Popen") as popen:
                    popen.return_value.__enter__.return_value = process
                    with self.assertRaisesRegex(RuntimeError, "启动日志"):
                        macos.verify_startup(Path("OFD Viewer"))

    def test_running_gui_is_terminated_after_check(self):
        process = Mock()
        process.communicate.side_effect = [
            subprocess.TimeoutExpired("OFD Viewer", 10), ("", None),
        ]
        with patch.object(macos.subprocess, "Popen") as popen:
            popen.return_value.__enter__.return_value = process
            macos.verify_startup(Path("OFD Viewer"))
        process.terminate.assert_called_once()
        process.kill.assert_not_called()

    def test_dmg_detaches_when_startup_fails(self):
        def run(command, **kwargs):
            if command[:2] == ["hdiutil", "attach"]:
                mount = Path(command[command.index("-mountpoint") + 1])
                (mount / "Applications").symlink_to("/Applications")

        with patch.object(macos.subprocess, "run", side_effect=run) as commands:
            with patch.object(macos, "verify_app", return_value=Path("OFD Viewer")):
                with patch.object(macos, "verify_startup", side_effect=RuntimeError("闪退")):
                    with self.assertRaisesRegex(RuntimeError, "闪退"):
                        macos.verify_dmg(Path("viewer.dmg"), "arm64", "1.2.3")
        self.assertEqual(commands.call_args.args[0][:2], ["hdiutil", "detach"])


if __name__ == "__main__":
    unittest.main()
