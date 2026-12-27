#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Retry bounded CI HTTP downloads across allow-listed transient network errors."""

from __future__ import annotations

import http.client
import sys
import urllib.error
from collections.abc import Callable

DOWNLOAD_ATTEMPTS = 3
RETRY_DELAYS = (2.0, 4.0)


def is_transient_download_error(error: BaseException) -> bool:
    """Allow-list transient network errors eligible for download retry."""
    if isinstance(error, urllib.error.HTTPError):
        return error.code == 408 or error.code == 429 or error.code >= 500
    if isinstance(error, urllib.error.URLError):
        return True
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
