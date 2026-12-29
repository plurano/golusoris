# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Real http.client responses over prepared bytes, for offline download tests."""

from __future__ import annotations

import http.client
import io


class FakeSocket:
    """Serve prebuilt HTTP/1.1 response bytes through socket.makefile."""

    def __init__(self, raw: bytes) -> None:
        """Store raw HTTP status, header, and body bytes."""
        self._raw = raw

    def makefile(self, mode: str = "rb", buffering: int = -1) -> io.BytesIO:
        """Return a readable stream for HTTPResponse.begin."""
        del mode, buffering
        return io.BytesIO(self._raw)

    def close(self) -> None:
        """Accept socket close calls from HTTPResponse."""


def _begun_response(headers: bytes, body: bytes) -> http.client.HTTPResponse:
    """Return a stdlib HTTPResponse that has read its status and headers."""
    raw = b"HTTP/1.1 200 OK\r\n" + headers + b"\r\n" + body
    response = http.client.HTTPResponse(FakeSocket(raw))
    response.begin()
    return response


def http_response(
    body: bytes, *, content_length: int | str | None = "auto"
) -> http.client.HTTPResponse:
    """Build a response with the exact, a planted, or no Content-Length."""
    if content_length is None:
        return _begun_response(b"", body)
    announced = len(body) if content_length == "auto" else content_length
    return _begun_response(f"Content-Length: {announced}\r\n".encode("ascii"), body)


def incomplete_chunked_response(prefix: bytes = b"") -> http.client.HTTPResponse:
    """Build a chunked response that yields prefix and then breaks off."""
    first = f"{len(prefix):x}\r\n".encode("ascii") + prefix + b"\r\n" if prefix else b""
    return _begun_response(
        b"Transfer-Encoding: chunked\r\n", first + b"10\r\nhalf"
    )
