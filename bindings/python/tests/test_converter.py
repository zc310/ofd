from __future__ import annotations

from concurrent.futures import ThreadPoolExecutor
from datetime import timedelta
from io import BytesIO
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
from unittest import mock
import zipfile

import gofd

CSV = b"Name,Value\nHelloPython,42\n"


class ConvertTestCase(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        try:
            cls.library_path = gofd.library_path()
        except gofd.LibraryNotFoundError as error:
            raise unittest.SkipTest(f"未找到可用的 OFD 共享库：{error}") from error

    def document(self) -> bytes:
        return gofd.convert(CSV, "csv", "ofd")

    def test_memory_conversion_chain(self) -> None:
        ofd = self.document()
        self.assertTrue(ofd.startswith(b"PK"))
        pdf = gofd.convert(ofd, "ofd", "pdf")
        self.assertTrue(pdf.startswith(b"%PDF-"))
        text = gofd.convert(ofd, "ofd", "txt")
        self.assertIn("HelloPython", text.decode("utf-8"))
        png = gofd.convert(ofd, "ofd", "png", gofd.ConvertOptions(page=1, dpi=24.0))
        self.assertTrue(png.startswith(b"\x89PNG\r\n\x1a\n"))
        self.assertIsInstance(self.library_path, str)
        self.assertTrue(gofd.version())
        self.assertTrue(gofd.capabilities().supports_conversion)

    def test_from_format_auto_detection(self) -> None:
        ofd = self.document()
        for from_format in (None, ""):
            with self.subTest(from_format=from_format):
                pdf = gofd.convert(ofd, from_format, "pdf")
                self.assertTrue(pdf.startswith(b"%PDF-"))

    def test_convert_pages_returns_all_png_pages_in_order(self) -> None:
        # 足够多的 CSV 行确保分页，避免依赖外部样本。
        csv = b"Name,Value\n" + b"HelloPython,42\n" * 120
        ofd = gofd.convert(csv, "csv", "ofd")
        pages = gofd.convert_pages(ofd, None, "png", gofd.ConvertOptions(dpi=24))
        self.assertGreater(len(pages), 1)
        raw = gofd.convert(ofd, "", "png", gofd.ConvertOptions(dpi=24))
        with zipfile.ZipFile(BytesIO(raw)) as archive:
            self.assertEqual(archive.namelist(), [
                f"page-{page:06d}.png" for page in range(1, len(pages) + 1)
            ])
            self.assertEqual([archive.read(info) for info in archive.infolist()], pages)
        for page, data in enumerate(pages, start=1):
            self.assertTrue(data.startswith(b"\x89PNG\r\n\x1a\n"))
            self.assertEqual(
                data,
                gofd.convert(ofd, "ofd", "png", gofd.ConvertOptions(page=page, dpi=24)),
            )
        selected = gofd.convert_pages(ofd, "", "png", gofd.ConvertOptions(page=2, dpi=24))
        self.assertEqual(selected, [pages[1]])

    def test_convert_pages_supports_imports_image_formats_and_cancellation(self) -> None:
        for format, magic in [("png", b"\x89PNG"), ("jpg", b"\xff\xd8"), ("webp", b"RIFF"), ("svg", b"<svg")]:
            with self.subTest(format=format):
                pages = gofd.convert_pages(CSV, "csv", format, gofd.ConvertOptions(dpi=24))
                self.assertEqual(len(pages), 1)
                self.assertIn(magic, pages[0][:200])
        with gofd.CancellationToken() as token:
            token.cancel()
            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_pages(CSV, "csv", "png", call=gofd.CallOptions(cancellation=token))
            self.assertEqual(caught.exception.kind, gofd.ErrorKind.CANCELLED)

    def test_convert_pages_rejects_document_formats_and_propagates_processing_errors(self) -> None:
        for format in ("pdf", "tiff", "ofd", ""):
            with self.subTest(format=format):
                with self.assertRaises(gofd.OfdError) as caught:
                    gofd.convert_pages(CSV, "csv", format)
                self.assertEqual(caught.exception.kind, gofd.ErrorKind.INVALID_ARGUMENT)
        with self.assertRaises(gofd.OfdError) as caught:
            gofd.convert_pages("损坏".encode(), "ofd", "png")
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.PROCESSING_FAILED)

    def test_input_bytes_like_types(self) -> None:
        ofd = self.document()
        for data in (ofd, bytearray(ofd), memoryview(ofd)):
            with self.subTest(type=type(data).__name__):
                self.assertTrue(gofd.convert(data, "ofd", "pdf").startswith(b"%PDF-"))
        with self.assertRaises(TypeError):
            gofd.convert("not bytes", "ofd", "pdf")  # type: ignore[arg-type]

    def test_options_are_reusable(self) -> None:
        ofd = self.document()
        options = gofd.ConvertOptions()
        call = gofd.CallOptions(timeout=timedelta(seconds=30))
        first = gofd.convert(ofd, "ofd", "pdf", options, call)
        second = gofd.convert(ofd, "ofd", "pdf", options, call)
        self.assertTrue(first.startswith(b"%PDF-"))
        self.assertTrue(second.startswith(b"%PDF-"))

    def test_invalid_arguments(self) -> None:
        cases = [
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(page=-1), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(page=2**31), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(page=1.5), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(dpi=-1.0), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(dpi=float("nan")), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(dpi=float("inf")), gofd.CallOptions()),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(), gofd.CallOptions(timeout=timedelta(0))),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(), gofd.CallOptions(timeout=timedelta(
                seconds=-1))),
            (b"unused", "ofd", "pdf", gofd.ConvertOptions(), gofd.CallOptions(timeout=timedelta.max)),
            (b"", "ofd", "pdf", gofd.ConvertOptions(), gofd.CallOptions()),
            (b"unused", "ofd", "", gofd.ConvertOptions(), gofd.CallOptions()),
            (b"unused", "ofd", "p\x00df", gofd.ConvertOptions(), gofd.CallOptions()),
        ]
        for input_data, from_format, to_format, options, call in cases:
            with self.subTest(to_format=to_format, options=options, call=call):
                with self.assertRaises(gofd.OfdError) as caught:
                    gofd.convert(input_data, from_format, to_format, options, call)
                self.assertEqual(caught.exception.kind, gofd.ErrorKind.INVALID_ARGUMENT)

    def test_invalid_types(self) -> None:
        ofd = self.document()
        with self.assertRaises(TypeError):
            gofd.convert(ofd, 1, "pdf")  # type: ignore[arg-type]
        with self.assertRaises(TypeError):
            gofd.convert(ofd, "ofd", None)  # type: ignore[arg-type]
        with self.assertRaises(TypeError):
            gofd.convert(ofd, "ofd", "pdf", {})  # type: ignore[arg-type]
        with self.assertRaises(TypeError):
            gofd.convert(ofd, "ofd", "pdf", call={})  # type: ignore[arg-type]

    def test_unsupported_formats(self) -> None:
        for from_format, to_format in (("ofd", "no-such-format"), ("no-such-format", "pdf")):
            with self.subTest(from_format=from_format, to_format=to_format):
                with self.assertRaises(gofd.OfdError) as caught:
                    gofd.convert(b"unused", from_format, to_format)
                self.assertEqual(caught.exception.kind, gofd.ErrorKind.UNSUPPORTED)

    def test_processing_failure_keeps_diagnostic(self) -> None:
        with self.assertRaises(gofd.OfdError) as caught:
            gofd.convert(b"not an ofd document", "ofd", "pdf")
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.PROCESSING_FAILED)
        self.assertTrue(caught.exception.message)

    def test_cancel_before_call(self) -> None:
        token = gofd.CancellationToken()
        token.cancel()
        with self.assertRaises(gofd.OfdError) as caught:
            gofd.convert(
                CSV,
                "csv",
                "ofd",
                call=gofd.CallOptions(cancellation=token),
            )
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.CANCELLED)

    def test_token_lifecycle(self) -> None:
        token = gofd.CancellationToken()
        first = token.id
        self.assertNotEqual(first, 0)
        token.cancel()
        token.close()
        token.close()
        token.cancel()
        with gofd.CancellationToken() as managed:
            self.assertFalse(managed._closed)
        self.assertTrue(managed._closed)

    def test_file_conversion(self) -> None:
        with tempfile.TemporaryDirectory(prefix="gofd-python-") as directory:
            root = Path(directory)
            source = root / "input.csv"
            source.write_bytes(CSV)
            ofd_path = root / "output.ofd"
            gofd.convert_file(source, ofd_path, "csv", "ofd")
            self.assertTrue(ofd_path.read_bytes().startswith(b"PK"))

            pdf_path = root / "output.pdf"
            gofd.convert_file(str(ofd_path), str(pdf_path), "ofd", "pdf")
            self.assertTrue(pdf_path.read_bytes().startswith(b"%PDF-"))

            unicode_path = root / "中文-文件.ofd"
            gofd.convert_file(source, unicode_path, "csv", "ofd")
            self.assertTrue(unicode_path.is_file())

            zip_path = root / "pages.zip"
            gofd.convert_file(ofd_path, zip_path, "", "png", gofd.ConvertOptions(dpi=24))
            with zipfile.ZipFile(zip_path) as archive:
                self.assertEqual(archive.namelist(), ["page-000001.png"])
                self.assertTrue(archive.read("page-000001.png").startswith(b"\x89PNG\r\n\x1a\n"))

    def test_file_conversion_rejects_existing_and_invalid_paths(self) -> None:
        with tempfile.TemporaryDirectory(prefix="gofd-python-") as directory:
            root = Path(directory)
            source = root / "input.csv"
            source.write_bytes(CSV)
            output = root / "output.ofd"
            gofd.convert_file(source, output, "csv", "ofd")

            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_file(source, output, "csv", "ofd")
            self.assertEqual(caught.exception.kind, gofd.ErrorKind.IO_ERROR)

            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_file(source, root / "missing" / "output.ofd", "csv", "ofd")
            self.assertEqual(caught.exception.kind, gofd.ErrorKind.IO_ERROR)

            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_file(output, output, "ofd", "pdf")
            self.assertEqual(caught.exception.kind, gofd.ErrorKind.IO_ERROR)

            with self.assertRaises(TypeError):
                gofd.convert_file(b"/tmp/input", "/tmp/output", "csv", "ofd")
            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_file("in\x00put", "output", "csv", "ofd")
            self.assertEqual(caught.exception.kind, gofd.ErrorKind.INVALID_ARGUMENT)

    def test_concurrent_calls(self) -> None:
        ofd = self.document()
        with ThreadPoolExecutor(max_workers=4) as pool:
            results = list(pool.map(lambda _: gofd.convert(ofd, "ofd", "pdf"), range(4)))
        for result in results:
            self.assertTrue(result.startswith(b"%PDF-"))

    def test_set_library_path_reports_missing(self) -> None:
        try:
            gofd.set_library_path(os.path.join(tempfile.gettempdir(), "libofd-does-not-exist.so"))
            with self.assertRaises(gofd.LibraryNotFoundError):
                gofd.library_path()
        finally:
            gofd.set_library_path(None)
        self.assertIsInstance(gofd.library_path(), str)

    def test_library_path_environment(self) -> None:
        try:
            with mock.patch.dict(os.environ, {"OFD_LIB_PATH": self.library_path}):
                gofd.set_library_path(None)
                self.assertEqual(gofd.library_path(), self.library_path)
        finally:
            gofd.set_library_path(None)

    @unittest.skipUnless(sys.platform.startswith("linux"), "LD_LIBRARY_PATH 仅适用于 Linux")
    def test_library_is_found_through_ld_library_path(self) -> None:
        environment = os.environ.copy()
        environment.pop("OFD_LIB_PATH", None)
        environment.pop("OFD_LIB_DIR", None)
        directory = str(Path(self.library_path).resolve().parent)
        previous = environment.get("LD_LIBRARY_PATH")
        environment["LD_LIBRARY_PATH"] = directory + (os.pathsep + previous if previous else "")
        environment["PYTHONPATH"] = str(Path(gofd.__file__).resolve().parents[1])
        result = subprocess.run(
            [sys.executable, "-B", "-c",
             "import gofd; print(gofd.version())"],
            env=environment, capture_output=True, text=True, check=True,
        )
        self.assertEqual(result.stdout.strip(), gofd.version())


class SetupFailureTestCase(unittest.TestCase):
    def test_abi_mismatch_fails_instead_of_skipping_bindings(self) -> None:
        result = unittest.TestResult()
        suite = unittest.TestSuite([ConvertTestCase("test_memory_conversion_chain")])
        with mock.patch.object(gofd, "library_path", side_effect=gofd.AbiMismatchError("ABI 不兼容")):
            suite.run(result)
        self.assertFalse(result.wasSuccessful())
        self.assertEqual(len(result.errors), 1)
        self.assertIn("AbiMismatchError", result.errors[0][1])
        self.assertEqual(result.skipped, [])

    def test_missing_library_still_skips_bindings(self) -> None:
        with mock.patch.object(gofd, "library_path", side_effect=gofd.LibraryNotFoundError("库缺失")):
            with self.assertRaises(unittest.SkipTest):
                ConvertTestCase.setUpClass()


class PackageVersionTestCase(unittest.TestCase):
    def test_version_matches_makefile(self) -> None:
        root = Path(__file__).resolve().parents[3]
        match = re.search(
            r"^VERSION \?= (\S+)$",
            (root / "Makefile").read_text(encoding="utf-8"),
            re.MULTILINE,
        )
        self.assertIsNotNone(match)
        self.assertEqual(gofd.__version__, match.group(1))

    def test_pyproject_version_matches_module(self) -> None:
        root = Path(__file__).resolve().parents[3]
        match = re.search(
            r'^version\s*=\s*"([^"]+)"',
            (root / "bindings/python/pyproject.toml").read_text(encoding="utf-8"),
            re.MULTILINE,
        )
        self.assertIsNotNone(match)
        self.assertEqual(gofd.__version__, match.group(1))


if __name__ == "__main__":
    unittest.main()
