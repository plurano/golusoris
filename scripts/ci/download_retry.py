#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Retry bounded CI HTTP downloads across allow-listed transient network errors."""

from __future__ import annotations

import http.client
import ssl
import sys
import urllib.error
from collections.abc import Callable

DOWNLOAD_ATTEMPTS = 3
RETRY_DELAYS = (2.0, 4.0)


def require_complete_body(announced: str | None, received: int) -> None:
    """Require received byte count to reach an announced decimal Content-Length."""
    if announced is None:
        return
    # RFC 9112 section 5 and RFC 9110 section 5.6.3 allow SP and HTAB.
    announced = announced.strip(" \t")
    if not announced.isascii() or not announced.isdigit():
        raise ValueError(f"invalid Content-Length header: {announced!r}")
    expected = int(announced)
    if received < expected:
        raise http.client.HTTPException(
            f"incomplete response body: received {received} of {expected} bytes"
        )


def is_transient_download_error(error: BaseException) -> bool:
    """Allow-list transient network errors eligible for download retry."""
    if isinstance(error, urllib.error.HTTPError):
        return error.code == 408 or error.code == 429 or error.code >= 500
    if isinstance(error, urllib.error.URLError):
        return not isinstance(error.reason, ssl.SSLCertVerificationError)
    if isinstance(error, http.client.InvalidURL):
        return False
    return isinstance(
        error, (TimeoutError, ConnectionError, http.client.HTTPException)
    )


def retry_download[T](
    attempt_fn: Callable[[], T],
    label: str,
    sleep: Callable[[float], None],
) -> T:
    """Run up to DOWNLOAD_ATTEMPTS attempts, sleeping only after transient errors."""
    for attempt in range(DOWNLOAD_ATTEMPTS):
        try:
            return attempt_fn()
        except Exception as error:
            if isinstance(error, urllib.error.HTTPError):
                error.close()
            if (
                not is_transient_download_error(error)
                or attempt + 1 >= DOWNLOAD_ATTEMPTS
            ):
                raise
            delay = RETRY_DELAYS[min(attempt, len(RETRY_DELAYS) - 1)]
            sys.stderr.write(
                f"{label}: download attempt {attempt + 1}/{DOWNLOAD_ATTEMPTS} "
                f"failed: {error}; retrying in {delay:g}s\n"
            )
            sleep(delay)
    raise RuntimeError(f"{label}: DOWNLOAD_ATTEMPTS must be at least 1")
