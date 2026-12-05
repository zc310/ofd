from __future__ import annotations

import ctypes
from io import BytesIO
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock
import zipfile

import gofd
from gofd import _ffi


class LibraryLoadingTestCase(unittest.TestCase):
    def setUp(self) -> None:
        self.environment = mock.patch.dict(os.environ, {}, clear=True)
        self.environment.start()
        self.addCleanup(self.environment.stop)
        override = mock.patch.object(_ffi, "_library_override", None)
        override.start()
        self.addCleanup(override.stop)

    def test_system_library_name_is_loaded_without_a_local_file(self) -> None:
        library = mock.sentinel.library
        with mock.patch.object(_ffi.ctypes.util, "find_library", return_value="libofd.so.1"), \
                mock.patch.object(Path, "is_file", return_value=False), \
                mock.patch.object(_ffi, "_bind", return_value=library) as bind:
            self.assertEqual(_ffi._load(), ("libofd.so.1", library))
        bind.assert_called_once_with("libofd.so.1")

    def test_default_library_name_uses_the_system_loader(self) -> None:
        library = mock.sentinel.library
        with mock.patch.object(_ffi.ctypes.util, "find_library", return_value=None), \
                mock.patch.object(Path, "is_file", return_value=False), \
                mock.patch.object(_ffi, "_bind", return_value=library) as bind:
            self.assertEqual(_ffi._load(), (_ffi._DEFAULT_FILENAME, library))
        bind.assert_called_once_with(_ffi._DEFAULT_FILENAME)

    def test_unavailable_system_candidate_falls_back_to_default_name(self) -> None:
        library = mock.sentinel.library
        with mock.patch.object(_ffi.ctypes.util, "find_library", return_value="libofd.so.1"), \
                mock.patch.object(Path, "is_file", return_value=False), \
                mock.patch.object(
                    _ffi, "_bind",
                    side_effect=[gofd.LibraryNotFoundError("无法加载"), library],
                ) as bind:
            self.assertEqual(_ffi._load(), (_ffi._DEFAULT_FILENAME, library))
        self.assertEqual(bind.call_args_list, [
            mock.call("libofd.so.1"), mock.call(_ffi._DEFAULT_FILENAME),
        ])

    def test_system_abi_mismatch_does_not_fall_back(self) -> None:
        with mock.patch.object(_ffi.ctypes.util, "find_library", return_value="libofd.so.1"), \
                mock.patch.object(Path, "is_file", return_value=False), \
                mock.patch.object(
                    _ffi, "_bind", side_effect=gofd.AbiMismatchError("ABI 不兼容"),
                ) as bind:
            with self.assertRaises(gofd.AbiMismatchError):
                _ffi._load()
        bind.assert_called_once_with("libofd.so.1")

    def test_missing_explicit_path_does_not_use_system_loader(self) -> None:
        with tempfile.TemporaryDirectory(prefix="gofd-loader-") as directory:
            path = Path(directory) / _ffi._DEFAULT_FILENAME
            with mock.patch.object(_ffi, "_library_override", str(path)), \
                    mock.patch.object(_ffi, "_bind") as bind:
                with self.assertRaises(gofd.LibraryNotFoundError):
                    _ffi._load()
        bind.assert_not_called()

    def test_relative_file_path_is_made_absolute_before_loading(self) -> None:
        with tempfile.TemporaryDirectory(prefix="gofd-loader-") as directory:
            path = Path(directory) / _ffi._DEFAULT_FILENAME
            path.touch()
            relative = os.path.relpath(path)
            with mock.patch.object(_ffi, "_library_override", relative), \
                    mock.patch.object(_ffi, "_bind") as bind:
                _ffi._load()
            bind.assert_called_once_with(path.resolve())


class PageResultTestCase(unittest.TestCase):
    def library(self, result: _ffi.OfdResult) -> mock.Mock:
        library = mock.Mock()
        library.ofd_capabilities.return_value = _ffi.OFD_CAP_CONVERTER
        library.ofd_convert.return_value = result
        return library

    def test_page_result_is_freed_once_before_unpacking(self) -> None:
        output = BytesIO()
        with zipfile.ZipFile(output, "w") as archive:
            archive.writestr("page-000001.png", b"first")
            archive.writestr("page-000002.png", b"second")
        data = output.getvalue()
        buffer = ctypes.create_string_buffer(data)
        raw = _ffi.OfdResult(data=ctypes.addressof(buffer), length=len(data))
        library = self.library(raw)
        read = zipfile.ZipFile.read

        def read_after_free(archive, info):
            library.ofd_result_free.assert_called_once_with(raw)
            return read(archive, info)

        with mock.patch.object(_ffi, "_library", return_value=library), \
                mock.patch.object(zipfile.ZipFile, "read", read_after_free):
            self.assertEqual(gofd.convert_pages(b"input", "ofd", "png"), [b"first", b"second"])
        library.ofd_result_free.assert_called_once_with(raw)

    def test_page_failure_is_freed_once_and_keeps_diagnostic(self) -> None:
        message = ctypes.create_string_buffer("页面损坏".encode())
        raw = _ffi.OfdResult(status=2, message=ctypes.addressof(message))
        library = self.library(raw)
        with mock.patch.object(_ffi, "_library", return_value=library):
            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_pages(b"input", "ofd", "png")
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.PROCESSING_FAILED)
        self.assertEqual(caught.exception.message, "页面损坏")
        library.ofd_result_free.assert_called_once_with(raw)

    def test_invalid_page_archive_is_freed_and_reported_as_internal_error(self) -> None:
        buffer = ctypes.create_string_buffer(b"invalid")
        raw = _ffi.OfdResult(data=ctypes.addressof(buffer), length=7)
        library = self.library(raw)
        with mock.patch.object(_ffi, "_library", return_value=library):
            with self.assertRaises(gofd.OfdError) as caught:
                gofd.convert_pages(b"input", "ofd", "png")
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.INTERNAL_ERROR)
        library.ofd_result_free.assert_called_once_with(raw)


if __name__ == "__main__":
    unittest.main()
