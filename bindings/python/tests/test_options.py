from __future__ import annotations

from datetime import timedelta
import unittest
from unittest import mock

import gofd
from gofd import _ffi
from gofd._types import MAX_TIMEOUT_MS


class CallOptionsTestCase(unittest.TestCase):
    def test_timeout_preserves_milliseconds_and_rounds_up(self) -> None:
        cases = [
            (timedelta(microseconds=1), 1),
            (timedelta(microseconds=999), 1),
            (timedelta(microseconds=1000), 1),
            (timedelta(microseconds=1001), 2),
            (timedelta(milliseconds=1500), 1500),
            (timedelta(seconds=30), 30_000),
            (timedelta(days=1), 86_400_000),
        ]
        for timeout, expected in cases:
            with self.subTest(timeout=timeout):
                self.assertEqual(gofd.CallOptions(timeout=timeout)._raw().timeout_ms, expected)

    def test_timeout_rejects_overflow_after_rounding_up(self) -> None:
        maximum = timedelta(milliseconds=MAX_TIMEOUT_MS)
        self.assertEqual(gofd.CallOptions(timeout=maximum)._raw().timeout_ms, MAX_TIMEOUT_MS)
        with self.assertRaises(gofd.OfdError) as caught:
            gofd.CallOptions(timeout=maximum + timedelta(microseconds=1))._raw()
        self.assertEqual(caught.exception.kind, gofd.ErrorKind.INVALID_ARGUMENT)

    def test_conversion_rejects_token_from_another_library(self) -> None:
        first = mock.Mock(_handle=1)
        first.ofd_cancel_new.return_value = 1
        second = mock.Mock(_handle=2)
        second.ofd_capabilities.return_value = 1
        second.ofd_convert.return_value = _ffi.OfdResult()
        second.ofd_convert_file.return_value = _ffi.OfdResult()
        # 两个库的令牌编号可能相同，不能仅凭编号判断归属。
        second.ofd_cancel_new.return_value = 1
        with mock.patch.object(_ffi, "_library", return_value=first):
            token = gofd.CancellationToken()
        self.addCleanup(token.close)
        token.cancel()
        with mock.patch.object(_ffi, "_library", return_value=second):
            with gofd.CancellationToken() as other:
                self.assertEqual(token.id, other.id)
                call = gofd.CallOptions(cancellation=token)
                operations = [
                    lambda: gofd.convert(b"Name,Value\nHello,42\n", "csv", "ofd", call=call),
                    lambda: gofd.convert_file("input.csv", "output.ofd", "csv", "ofd", call=call),
                    lambda: gofd.convert_pages(b"Name,Value\nHello,42\n", "csv", "png", call=call),
                ]
                for operation in operations:
                    with self.subTest(operation=operation):
                        with self.assertRaises(gofd.OfdError) as caught:
                            operation()
                        self.assertEqual(caught.exception.kind, gofd.ErrorKind.INVALID_ARGUMENT)
        second.ofd_convert.assert_not_called()
        second.ofd_convert_file.assert_not_called()

    def test_token_remains_usable_when_reloading_the_same_library(self) -> None:
        first = mock.Mock(_handle=1)
        first.ofd_cancel_new.return_value = 42
        reloaded = mock.Mock(_handle=1)
        with mock.patch.object(_ffi, "_library", return_value=first):
            token = gofd.CancellationToken()
        self.addCleanup(token.close)
        with mock.patch.object(_ffi, "_library", return_value=reloaded):
            self.assertEqual(gofd.CallOptions(cancellation=token)._raw().cancel_token, 42)


if __name__ == "__main__":
    unittest.main()
