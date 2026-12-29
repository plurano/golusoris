#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Positive, negative, and boundary tests for scripts/ci/download_retry.py."""

from __future__ import annotations

import contextlib
import errno
import gzip
import hashlib
import http.client
import io
import socket
import ssl
import tempfile
import unittest
import unittest.mock
import urllib.error
from email.message import Message
from pathlib import Path

import download_retry
import pact_ffi
import regenerate
from http_response_fakes import http_response, incomplete_chunked_response

ROOT = Path(__file__).resolve().parents[2]
SUITE_ENTRY = "scripts/ci/download_retry_test.py"
ASSET_URL = "https://example.com/release/tool.tar.gz"
PRESET_TEST_URL = "https://raw.githubusercontent.com/example/preset/HEAD/default.json"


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


def _pact_fixture() -> tuple[bytes, bytes, pact_ffi.Asset]:
    """Return raw library bytes, their gzip archive, and a matching Asset lock."""
    payload = b"verified pact ffi binary payload"
    compressed = gzip.compress(payload)
    asset = pact_ffi.Asset(
        filename="fixture.so.gz",
        sha256=hashlib.sha256(compressed).hexdigest(),
        library="libpact_ffi.so",
    )
    return payload, compressed, asset


class DownloadRetryTests(unittest.TestCase):
    """Exercise transient retry backoff, immediate non-transient refusal, and cleanup."""

    def _run_scripted(
        self, steps: list[bytes | Exception]
    ) -> tuple[int, list[float], str, bytes | Exception]:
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
            if isinstance(item, Exception):
                raise item
            return item

        with contextlib.redirect_stderr(stderr_buf):
            try:
                outcome: bytes | Exception = download_retry.retry_download(
                    one_attempt, "test-download", sleeps.append
                )
            except Exception as error:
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
        payload = b"clean second attempt payload"
        responses = [
            incomplete_chunked_response(b"a" * regenerate.DIGEST_CHUNK_BYTES),
            http_response(payload),
        ]
        sleeps: list[float] = []
        stderr_buf = io.StringIO()
        opener = unittest.mock.Mock()
        opener.open.side_effect = responses
        with (
            unittest.mock.patch.object(
                regenerate, "_https_opener", return_value=opener
            ),
            unittest.mock.patch.object(regenerate, "SLEEP", side_effect=sleeps.append),
            contextlib.redirect_stderr(stderr_buf),
        ):
            digest = regenerate.fetch_sha256(ASSET_URL)
        self.assertEqual(digest, hashlib.sha256(payload).hexdigest())
        self.assertEqual(opener.open.call_count, 2)
        self.assertEqual(sleeps, [2.0])
        self.assertTrue(
            stderr_buf.getvalue().startswith(
                f"regenerate: {ASSET_URL}: download attempt 1/3 failed:"
            )
        )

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
        cert_err = ssl.SSLCertVerificationError(1, "certificate verify failed")
        dns_err = socket.gaierror(-3, "temporary failure in name resolution")
        other_cases: tuple[tuple[Exception, bool], ...] = (
            (urllib.error.URLError("dns temporary failure"), True),
            (urllib.error.URLError(dns_err), True),
            (urllib.error.URLError(cert_err), False),
            (cert_err, False),
            (http.client.InvalidURL("URL can't contain control characters"), False),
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


class CompleteBodyDownloadTests(unittest.TestCase):
    """Verify real HTTPResponse Content-Length truncation handling across all three callers."""

    def _run_sha256(
        self,
        steps: list[http.client.HTTPResponse | Exception],
        *,
        limit: int = regenerate.MAX_DIGEST_BYTES,
    ) -> tuple[int, list[float], str, str | Exception]:
        """Run regenerate.fetch_sha256 with scripted responses and capture calls and sleeps."""
        opener = unittest.mock.Mock()
        opener.open.side_effect = list(steps)
        sleeps: list[float] = []
        stderr_buf = io.StringIO()
        with (
            unittest.mock.patch.object(
                regenerate, "_https_opener", return_value=opener
            ),
            unittest.mock.patch.object(regenerate, "SLEEP", side_effect=sleeps.append),
            unittest.mock.patch.object(regenerate, "MAX_DIGEST_BYTES", limit),
            contextlib.redirect_stderr(stderr_buf),
        ):
            try:
                outcome: str | Exception = regenerate.fetch_sha256(ASSET_URL)
            except Exception as error:
                outcome = error
        return opener.open.call_count, sleeps, stderr_buf.getvalue(), outcome

    def _run_preset(
        self,
        steps: list[http.client.HTTPResponse | Exception],
        *,
        limit: int = regenerate.MAX_PRESET_BYTES,
    ) -> tuple[int, list[float], str, bytes | Exception]:
        """Run regenerate.fetch_preset with scripted responses and capture calls and sleeps."""
        opener = unittest.mock.Mock()
        opener.open.side_effect = list(steps)
        sleeps: list[float] = []
        stderr_buf = io.StringIO()
        with (
            unittest.mock.patch.object(
                regenerate, "_https_opener", return_value=opener
            ),
            unittest.mock.patch.object(regenerate, "SLEEP", side_effect=sleeps.append),
            unittest.mock.patch.object(regenerate, "MAX_PRESET_BYTES", limit),
            contextlib.redirect_stderr(stderr_buf),
        ):
            try:
                outcome: bytes | Exception = regenerate.fetch_preset(PRESET_TEST_URL)
            except Exception as error:
                outcome = error
        return opener.open.call_count, sleeps, stderr_buf.getvalue(), outcome

    def _run_pact(
        self,
        asset: pact_ffi.Asset,
        directory: Path,
        steps: list[http.client.HTTPResponse | Exception],
        *,
        limit: int = pact_ffi.MAX_ARCHIVE_BYTES,
    ) -> tuple[int, list[float], str, Path | Exception]:
        """Run pact_ffi.download_archive with scripted responses and capture calls and sleeps."""
        sleeps: list[float] = []
        stderr_buf = io.StringIO()
        with (
            unittest.mock.patch.object(
                pact_ffi.urllib.request, "urlopen", side_effect=list(steps)
            ) as urlopen,
            unittest.mock.patch.object(pact_ffi, "SLEEP", side_effect=sleeps.append),
            unittest.mock.patch.object(pact_ffi, "MAX_ARCHIVE_BYTES", limit),
            contextlib.redirect_stderr(stderr_buf),
        ):
            try:
                outcome: Path | Exception = pact_ffi.download_archive(asset, directory)
            except Exception as error:
                outcome = error
        return urlopen.call_count, sleeps, stderr_buf.getvalue(), outcome

    def test_unit_require_complete_body_bounds_and_headers(self) -> None:
        """Accept missing or exact Content-Length, retry short bodies, and reject non-decimal values."""
        download_retry.require_complete_body(None, 0)
        download_retry.require_complete_body(None, 25)
        download_retry.require_complete_body("0", 0)
        download_retry.require_complete_body("25", 25)
        for header in (" 25", "25 ", "\t25\t", " \t025\t "):
            with self.subTest(header=header):
                download_retry.require_complete_body(header, 25)
                with self.assertRaises(http.client.HTTPException):
                    download_retry.require_complete_body(header, 24)
        with self.assertRaises(http.client.HTTPException) as short_ctx:
            download_retry.require_complete_body("2000", 1000)
        with self.assertRaises(http.client.HTTPException):
            download_retry.require_complete_body("2000", 1999)
        self.assertIn("1000", str(short_ctx.exception))
        self.assertIn("2000", str(short_ctx.exception))
        self.assertTrue(
            download_retry.is_transient_download_error(short_ctx.exception)
        )
        malformed = ("abc", "", "-1", "+5", "1_0", "5 0", "5\t0", "10, 10",
                     " \t", "\v5", "5\n", "\u00a05", "\u0661\u0660")
        for header in malformed[:16]:
            with self.subTest(header=header):
                with self.assertRaises(ValueError) as bad_ctx:
                    download_retry.require_complete_body(header, 5)
                self.assertFalse(
                    download_retry.is_transient_download_error(bad_ctx.exception)
                )

    def test_positive_short_body_recovers_on_second_attempt_all_three_paths(
        self,
    ) -> None:
        """Retry a truncated real HTTPResponse once with 2.0s sleep across all three callers."""
        payload = b"complete release asset bytes"
        opens, sleeps, stderr_text, sha_out = self._run_sha256(
            [
                http_response(b"x" * 1000, content_length=2000),
                http_response(payload),
            ]
        )
        self.assertEqual(sha_out, hashlib.sha256(payload).hexdigest())
        self.assertEqual((opens, sleeps), (2, [2.0]))
        self.assertIn(f"regenerate: {ASSET_URL}: download attempt 1/3 failed:", stderr_text)
        self.assertIn("1000", stderr_text)
        self.assertIn("2000", stderr_text)

        preset = b'{"minimumReleaseAge": "3 days"}\n'
        opens, sleeps, stderr_text, pre_out = self._run_preset(
            [
                http_response(b'{"min', content_length=200),
                http_response(preset),
            ]
        )
        self.assertEqual(pre_out, preset)
        self.assertEqual((opens, sleeps), (2, [2.0]))
        self.assertIn(
            f"regenerate: {PRESET_TEST_URL}: download attempt 1/3 failed:", stderr_text
        )

        lib_bytes, compressed, asset = _pact_fixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            opens, sleeps, stderr_text, pact_out = self._run_pact(
                asset,
                root,
                [
                    http_response(compressed[:8], content_length=len(compressed) + 50),
                    http_response(compressed),
                ],
            )
            self.assertIsInstance(pact_out, Path)
            if isinstance(pact_out, Path):
                self.assertEqual(pact_out.read_bytes(), compressed)
                extracted = pact_ffi.extract_archive(pact_out, root, asset)
                self.assertEqual(extracted.read_bytes(), lib_bytes)
            self.assertEqual((opens, sleeps), (2, [2.0]))
            self.assertIn("pact-ffi: download attempt 1/3 failed:", stderr_text)

    def test_negative_three_short_responses_refused_all_three_paths(self) -> None:
        """Fail with CheckError or InstallError after three short responses and sleeps 2.0, 4.0."""
        short_sha = [http_response(b"x" * 1000, content_length=2000) for _ in range(3)]
        opens, sleeps, _stderr, sha_out = self._run_sha256(short_sha)
        self.assertIsInstance(sha_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))

        short_pre = [http_response(b'{"min', content_length=200) for _ in range(3)]
        opens, sleeps, _stderr, pre_out = self._run_preset(short_pre)
        self.assertIsInstance(pre_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))

        _lib, compressed, asset = _pact_fixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            short_pact = [
                http_response(compressed[:8], content_length=len(compressed) + 50)
                for _ in range(3)
            ]
            opens, sleeps, _stderr, pact_out = self._run_pact(asset, root, short_pact)
            self.assertIsInstance(pact_out, pact_ffi.InstallError)
            self.assertIn("failed after 3 attempts", str(pact_out))
            self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))
            self.assertEqual(list(root.iterdir()), [])

    def test_boundary_missing_and_exact_content_length_accepted_all_paths(self) -> None:
        """Accept responses without Content-Length and with exact Content-Length on attempt 1."""
        payload = b"complete release asset bytes"
        preset = b'{"minimumReleaseAge": "3 days"}\n'
        _lib, compressed, asset = _pact_fixture()
        modes: tuple[str | None, ...] = (None, "auto")
        for mode in modes[:4]:
            with self.subTest(content_length=mode):
                opens, sleeps, _err, sha_out = self._run_sha256(
                    [http_response(payload, content_length=mode)]
                )
                self.assertEqual(sha_out, hashlib.sha256(payload).hexdigest())
                self.assertEqual((opens, sleeps), (1, []))

                opens, sleeps, _err, pre_out = self._run_preset(
                    [http_response(preset, content_length=mode)]
                )
                self.assertEqual(pre_out, preset)
                self.assertEqual((opens, sleeps), (1, []))

                with tempfile.TemporaryDirectory() as tmp:
                    root = Path(tmp)
                    opens, sleeps, _err, pact_out = self._run_pact(
                        asset,
                        root,
                        [http_response(compressed, content_length=mode)],
                    )
                    self.assertIsInstance(pact_out, Path)
                    if isinstance(pact_out, Path):
                        self.assertEqual(pact_out.read_bytes(), compressed)
                    self.assertEqual((opens, sleeps), (1, []))

    def test_negative_invalid_content_length_abc_refused_at_once_all_paths(self) -> None:
        """Refuse Content-Length: abc immediately on attempt 1 without sleeping or retrying."""
        opens, sleeps, stderr_text, sha_out = self._run_sha256(
            [http_response(b"payload", content_length="abc")]
        )
        self.assertIsInstance(sha_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        opens, sleeps, stderr_text, pre_out = self._run_preset(
            [http_response(b"{}", content_length="abc")]
        )
        self.assertIsInstance(pre_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        _lib, compressed, asset = _pact_fixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            opens, sleeps, stderr_text, pact_out = self._run_pact(
                asset,
                root,
                [http_response(compressed, content_length="abc")],
            )
            self.assertIsInstance(pact_out, pact_ffi.InstallError)
            self.assertNotIn("after 3 attempts", str(pact_out))
            self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_oversized_body_with_large_content_length_refused_at_once(
        self,
    ) -> None:
        """Refuse oversized bodies with Content-Length above limit at once with today's message."""
        limit = 16
        oversized = b"x" * 24
        opens, sleeps, stderr_text, sha_out = self._run_sha256(
            [http_response(oversized, content_length=32)], limit=limit
        )
        self.assertIsInstance(sha_out, regenerate.CheckError)
        self.assertEqual(str(sha_out), f"release asset exceeds {limit} bytes")
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        opens, sleeps, stderr_text, pre_out = self._run_preset(
            [http_response(oversized, content_length=32)], limit=limit
        )
        self.assertIsInstance(pre_out, regenerate.CheckError)
        self.assertEqual(
            str(pre_out), f"Renovate preset {PRESET_TEST_URL} exceeds {limit} bytes"
        )
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        _lib, _compressed, asset = _pact_fixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            opens, sleeps, stderr_text, pact_out = self._run_pact(
                asset,
                root,
                [http_response(oversized, content_length=32)],
                limit=limit,
            )
            self.assertIsInstance(pact_out, pact_ffi.InstallError)
            self.assertEqual(str(pact_out), f"Pact FFI archive exceeds {limit} bytes")
            self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_three_incomplete_reads_raise_check_error_and_install_error(
        self,
    ) -> None:
        """Wrap three IncompleteRead failures in CheckError or InstallError after retries."""
        sha_steps = [incomplete_chunked_response(b"part") for _ in range(3)]
        opens, sleeps, _err, sha_out = self._run_sha256(sha_steps)
        self.assertIsInstance(sha_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))

        pre_steps = [incomplete_chunked_response(b"part") for _ in range(3)]
        opens, sleeps, _err, pre_out = self._run_preset(pre_steps)
        self.assertIsInstance(pre_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))

        _lib, _compressed, asset = _pact_fixture()
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            pact_steps = [incomplete_chunked_response(b"part") for _ in range(3)]
            opens, sleeps, _err, pact_out = self._run_pact(asset, root, pact_steps)
            self.assertIsInstance(pact_out, pact_ffi.InstallError)
            self.assertEqual((opens, sleeps), (3, [2.0, 4.0]))
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_pact_body_error_with_unlink_failure_combines_install_error(
        self,
    ) -> None:
        """Keep the body error and the cleanup failure in one InstallError without retry."""
        _lib, _compressed, asset = _pact_fixture()
        for announced, expected in ((50, "of 50 bytes"), ("abc", "abc")):
            with self.subTest(announced=announced), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                with unittest.mock.patch.object(
                    Path, "unlink", side_effect=OSError("unlink denied")
                ):
                    opens, sleeps, _err, pact_out = self._run_pact(
                        asset,
                        root,
                        [http_response(b"short", content_length=announced)],
                    )
                self.assertIsInstance(pact_out, pact_ffi.InstallError)
                self.assertIn(expected, str(pact_out))
                self.assertIn("unlink denied", str(pact_out))
                self.assertEqual((opens, sleeps), (1, []))

    def test_boundary_cert_and_invalid_url_stop_at_once_while_dns_error_retries(
        self,
    ) -> None:
        """Do not retry SSLCertVerificationError or InvalidURL, while retrying DNS URLError."""
        cert_url_err = urllib.error.URLError(
            ssl.SSLCertVerificationError(1, "certificate verify failed")
        )
        opens, sleeps, stderr_text, cert_out = self._run_sha256([cert_url_err])
        self.assertIsInstance(cert_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        bad_url_err = http.client.InvalidURL("URL can't contain control characters")
        opens, sleeps, stderr_text, url_out = self._run_sha256([bad_url_err])
        self.assertIsInstance(url_out, regenerate.CheckError)
        self.assertEqual((opens, sleeps, stderr_text), (1, [], ""))

        payload = b"recovered after transient dns failure"
        dns_url_err = urllib.error.URLError(
            socket.gaierror(-3, "temporary failure in name resolution")
        )
        opens, sleeps, _err, dns_out = self._run_sha256(
            [dns_url_err, http_response(payload)]
        )
        self.assertEqual(dns_out, hashlib.sha256(payload).hexdigest())
        self.assertEqual((opens, sleeps), (2, [2.0]))


if __name__ == "__main__":
    unittest.main()
