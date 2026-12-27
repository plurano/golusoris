#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Positive, negative, and boundary tests for scripts/ci/download_retry.py."""

from __future__ import annotations

import contextlib
import errno
import hashlib
import http.client
import io
import unittest
import unittest.mock
import urllib.error
from email.message import Message
from pathlib import Path

import download_retry
import regenerate

ROOT = Path(__file__).resolve().parents[2]
SUITE_ENTRY = "scripts/ci/download_retry_test.py"


def _make_http_error(
    code: int, msg: str = "error"
) -> tuple[urllib.error.HTTPError, io.BytesIO]:
    """Create an HTTPError backed by a trackable BytesIO stream."""
    fp = io.BytesIO(b"response body")
    err = urllib.error.HTTPError(
        url="https://example.com/asset",
        code=code,
        msg=msg,
        hdrs=Message(),
        fp=fp,
    )
    return err, fp


def _assert_runner_registers_suite(runner_text: str) -> None:
    """Require python-tests.sh to list download_retry_test.py in its required suites."""
    if f"'{SUITE_ENTRY}'" not in runner_text:
        raise AssertionError(f"missing {SUITE_ENTRY} in python-tests.sh")


class _MidStreamBreak(io.BufferedIOBase):
    """Yield one partial chunk, then fail mid-body with IncompleteRead."""

    def __init__(self, prefix: bytes) -> None:
        """Store the prefix emitted before the stream breaks."""
        self._prefix = prefix
        self._reads = 0

    def read(self, size: int | None = -1) -> bytes:
        """Return prefix on the first read and raise IncompleteRead next."""
        del size
        self._reads += 1
        if self._reads == 1:
            return self._prefix
        raise http.client.IncompleteRead(b"")


class DownloadRetryTests(unittest.TestCase):
    """Exercise transient retry backoff, immediate non-transient refusal, and cleanup."""

    def _run_scripted(
        self, steps: list[bytes | BaseException]
    ) -> tuple[int, list[float], str, bytes | BaseException]:
        """Run retry_download against scripted steps and capture calls, sleeps, and stderr."""
        queue = list(steps)
        calls = 0
        sleeps: list[float] = []
        stderr_buf = io.StringIO()

        def one_attempt() -> bytes:
            """Pop one scripted outcome and either raise or return it."""
            nonlocal calls
            calls += 1
            item = queue.pop(0)
            if isinstance(item, BaseException):
                raise item
            return item

        with contextlib.redirect_stderr(stderr_buf):
            try:
                outcome: bytes | BaseException = download_retry.retry_download(
                    one_attempt, "test-download", sleeps.append
                )
            except BaseException as error:
                outcome = error
        return calls, sleeps, stderr_buf.getvalue(), outcome

    def test_positive_succeeds_first_attempt_without_backoff(self) -> None:
        """Return immediately without sleeping or writing stderr when attempt 1 succeeds."""
        calls, sleeps, stderr_text, outcome = self._run_scripted([b"payload"])
        self.assertEqual(outcome, b"payload")
        self.assertEqual(calls, 1)
        self.assertEqual(sleeps, [])
        self.assertEqual(stderr_text, "")

    def test_positive_succeeds_on_third_attempt_with_expected_delays(self) -> None:
        """Retry twice with delays 2.0 and 4.0, close retried HTTPError, and return attempt 3."""
        err1, fp1 = _make_http_error(503, "Service Unavailable")
        self.addCleanup(err1.close)
        calls, sleeps, stderr_text, outcome = self._run_scripted(
            [err1, TimeoutError("second timeout"), b"recovered"]
        )
        self.assertEqual(outcome, b"recovered")
        self.assertEqual(calls, 3)
        self.assertEqual(sleeps, [2.0, 4.0])
        self.assertTrue(fp1.closed)
        lines = stderr_text.splitlines()
        self.assertEqual(
            lines,
            [
                "test-download: download attempt 1/3 failed: HTTP Error 503: Service Unavailable; retrying in 2s",
                "test-download: download attempt 2/3 failed: second timeout; retrying in 4s",
            ],
        )

    def test_negative_stops_after_three_attempts_with_last_error(self) -> None:
        """Stop after 3 attempts, close all HTTPErrors, and raise the 3rd attempt's error."""
        err1, fp1 = _make_http_error(502, "Bad Gateway")
        err2, fp2 = _make_http_error(503, "Service Unavailable")
        err3, fp3 = _make_http_error(504, "Gateway Timeout")
        for err in (err1, err2, err3):
            self.addCleanup(err.close)
        calls, sleeps, stderr_text, outcome = self._run_scripted([err1, err2, err3])
        self.assertIs(outcome, err3)
        self.assertEqual(calls, 3)
        self.assertEqual(sleeps, [2.0, 4.0])
        self.assertTrue(fp1.closed and fp2.closed and fp3.closed)
        self.assertEqual(len(stderr_text.splitlines()), 2)

    def test_negative_http_404_stops_at_once_and_closes_error(self) -> None:
        """Raise HTTP 404 immediately without retry or sleep while still closing HTTPError."""
        err404, fp404 = _make_http_error(404, "Not Found")
        self.addCleanup(err404.close)
        calls, sleeps, stderr_text, outcome = self._run_scripted([err404, b"unused"])
        self.assertIs(outcome, err404)
        self.assertEqual(calls, 1)
        self.assertEqual(sleeps, [])
        self.assertEqual(stderr_text, "")
        self.assertTrue(fp404.closed)

    def test_negative_local_os_error_enospc_stops_at_once(self) -> None:
        """Raise local filesystem and validation errors immediately without retry or sleep."""
        errors: tuple[Exception, ...] = (
            OSError(errno.ENOSPC, "No space left on device"),
            PermissionError(errno.EACCES, "Permission denied"),
            ValueError("malformed payload"),
        )
        for planted in errors[:8]:
            with self.subTest(error=planted):
                calls, sleeps, stderr_text, outcome = self._run_scripted(
                    [planted, b"unused"]
                )
                self.assertIs(outcome, planted)
                self.assertEqual(calls, 1)
                self.assertEqual(sleeps, [])
                self.assertEqual(stderr_text, "")

    def _assert_interrupted_body_retried(self, mid_error: Exception) -> None:
        """Verify retry_download discards partial buffer bytes after mid_error."""
        attempts = 0
        sleeps: list[float] = []

        def read_body() -> bytes:
            """Buffer a fresh stream per attempt, failing mid-body on attempt 1."""
            nonlocal attempts
            attempts += 1
            buf = bytearray(b"partial-")
            if attempts == 1:
                raise mid_error
            buf.clear()
            buf.extend(b"complete-body")
            return bytes(buf)

        with contextlib.redirect_stderr(io.StringIO()):
            got = download_retry.retry_download(read_body, "stream", sleeps.append)
        self.assertEqual(got, b"complete-body")
        self.assertEqual(attempts, 2)
        self.assertEqual(sleeps, [2.0])

    def test_positive_interrupted_body_is_retried_from_scratch(self) -> None:
        """Retry mid-stream IncompleteRead and ConnectionResetError without keeping partial bytes."""
        mid_errors: tuple[Exception, ...] = (
            http.client.IncompleteRead(b"half", 10),
            ConnectionResetError("connection reset mid-body"),
        )
        for mid_error in mid_errors[:4]:
            with self.subTest(error=mid_error):
                self._assert_interrupted_body_retried(mid_error)

    def test_positive_fetch_sha256_discards_partial_hash_after_interrupted_body(
        self,
    ) -> None:
        """Start a fresh SHA-256 digest in regenerate.fetch_sha256 after a broken response body."""
        url = "https://example.com/release/tool.tar.gz"
        payload = b"clean second attempt payload"
        responses: list[io.BufferedIOBase] = [
            _MidStreamBreak(b"corrupted-first-attempt-prefix"),
            io.BytesIO(payload),
        ]
        sleeps: list[float] = []
        opener = unittest.mock.Mock()
        opener.open.side_effect = responses
        with (
            unittest.mock.patch.object(
                regenerate, "_https_opener", return_value=opener
            ),
            unittest.mock.patch.object(regenerate, "SLEEP", side_effect=sleeps.append),
            contextlib.redirect_stderr(io.StringIO()),
        ):
            digest = regenerate.fetch_sha256(url)
        self.assertEqual(digest, hashlib.sha256(payload).hexdigest())
        self.assertEqual(opener.open.call_count, 2)
        self.assertEqual(sleeps, [2.0])

    def test_boundary_is_transient_download_error_allow_list(self) -> None:
        """Accept only allow-listed HTTP statuses and network error types."""
        http_cases = (
            (408, True),
            (429, True),
            (500, True),
            (503, True),
            (400, False),
            (401, False),
            (403, False),
            (404, False),
            (499, False),
        )
        for code, expected in http_cases[:16]:
            err, _fp = _make_http_error(code)
            self.addCleanup(err.close)
            with self.subTest(code=code):
                self.assertIs(
                    download_retry.is_transient_download_error(err), expected
                )
        other_cases: tuple[tuple[BaseException, bool], ...] = (
            (urllib.error.URLError("dns temporary failure"), True),
            (TimeoutError("socket timed out"), True),
            (ConnectionResetError("peer reset"), True),
            (http.client.IncompleteRead(b""), True),
            (http.client.RemoteDisconnected("closed"), True),
            (OSError(errno.ENOSPC, "disk full"), False),
            (FileNotFoundError("missing"), False),
            (regenerate.CheckError("exceeds limit"), False),
        )
        for error, expected in other_cases[:16]:
            with self.subTest(error=error):
                self.assertIs(
                    download_retry.is_transient_download_error(error), expected
                )

    def test_ci_python_tests_registers_suite(self) -> None:
        """Verify python-tests.sh registers download_retry_test.py and rejects its removal."""
        runner = (ROOT / "scripts/ci/python-tests.sh").read_text(encoding="utf-8")
        _assert_runner_registers_suite(runner)
        mutant = runner.replace(f"'{SUITE_ENTRY}'", "")
        with self.assertRaises(AssertionError):
            _assert_runner_registers_suite(mutant)


if __name__ == "__main__":
    unittest.main()
