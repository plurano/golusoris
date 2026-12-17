#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Install the Pact FFI release artifact only after pinned SHA-256 verification."""

from __future__ import annotations

import argparse
import gzip
import hashlib
import http.client
import os
import platform
import re
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import BinaryIO

PACT_GO_VERSION = "2.9.1"
FFI_VERSION = "0.5.12"
RELEASE_BASE = (
    "https://github.com/pact-foundation/pact-reference/releases/download/"
    f"libpact_ffi-v{FFI_VERSION}"
)
MAX_ARCHIVE_BYTES = 16 << 20
MAX_LIBRARY_BYTES = 64 << 20
CHUNK_BYTES = 64 << 10
DOWNLOAD_ATTEMPTS = 3
RETRY_DELAYS = (2.0, 4.0)
SLEEP: Callable[[float], None] = time.sleep


# scripts/ci exit-code contract: 3 = error, fail closed.
EXIT_ERROR = 3


class InstallError(RuntimeError):
    """Report a fail-closed Pact FFI installation error."""


@dataclass(frozen=True)
class Asset:
    """One immutable upstream release artifact."""

    filename: str
    sha256: str
    library: str


# Digests are GitHub release-asset SHA-256 values for libpact_ffi-v0.5.12.
ASSETS = {
    ("Linux", "x86_64"): Asset(
        "libpact_ffi-linux-x86_64.so.gz",
        "b2a985ae39646fb103a2592862e6d86291a28de6b1e109bd6a77bd8032cf3336",
        "libpact_ffi.so",
    ),
    ("Linux", "aarch64"): Asset(
        "libpact_ffi-linux-aarch64.so.gz",
        "338fe4bbde955ec066e9e61306a6dd437ddd900bd3c258c3c9432e85e49d809e",
        "libpact_ffi.so",
    ),
    ("Darwin", "x86_64"): Asset(
        "libpact_ffi-macos-x86_64.dylib.gz",
        "e5bab65b627a9820ef0b711482cbf4d37ca1e14dd1e880f7a277d401b1a22353",
        "libpact_ffi.dylib",
    ),
    ("Darwin", "aarch64"): Asset(
        "libpact_ffi-macos-aarch64.dylib.gz",
        "02b0f11b1462067246a71e86ed1f659ff81a7981c0b0bb52662d54230d6424f1",
        "libpact_ffi.dylib",
    ),
    ("Windows", "x86_64"): Asset(
        "pact_ffi-windows-x86_64.dll.gz",
        "bf21f3ec5ce6fd267c84c6a3f3cff2842cc2f16f67591c5ac953597a3ecd2202",
        "pact_ffi.dll",
    ),
    ("Windows", "aarch64"): Asset(
        "pact_ffi-windows-aarch64.dll.gz",
        "e2a71645092c69843aa3641b0d26be4c85fecbe3ddf5bba36f51b3bcd2e52858",
        "pact_ffi.dll",
    ),
}


def normalized_arch(machine: str) -> str:
    """Map hosted-runner architecture names to upstream asset names."""
    aliases = {
        "amd64": "x86_64",
        "x64": "x86_64",
        "x86_64": "x86_64",
        "aarch64": "aarch64",
        "arm64": "aarch64",
    }
    try:
        return aliases[machine.lower()]
    except KeyError as error:
        raise InstallError(f"unsupported architecture: {machine}") from error


def select_asset(system_name: str, machine: str) -> Asset:
    """Select an exact asset or reject an unsupported host."""
    key = (system_name, normalized_arch(machine))
    try:
        return ASSETS[key]
    except KeyError as error:
        raise InstallError(f"unsupported Pact FFI host: {key!r}") from error


def verify_pact_go_pin(module: Path) -> None:
    """Reject dependency updates not paired with a reviewed FFI pin update."""
    if module.is_symlink() or not module.is_file():
        raise InstallError(f"Pact module is not a regular file: {module}")
    if module.stat().st_size > 64 << 10:
        raise InstallError(f"Pact module exceeds 65536 bytes: {module}")
    content = module.read_text(encoding="utf-8")
    match = re.search(
        r"(?m)^\s*(?:require\s+)?github\.com/pact-foundation/pact-go/v2\s+v([^\s]+)",
        content,
    )
    actual = match.group(1) if match else "missing"
    if actual != PACT_GO_VERSION:
        raise InstallError(
            f"pact-go pin is {actual}; expected v{PACT_GO_VERSION} for FFI v{FFI_VERSION}"
        )


def copy_bounded(source: BinaryIO, target: BinaryIO, limit: int, label: str) -> None:
    """Copy through a scalar byte and iteration bound."""
    total = 0
    chunks = (limit // CHUNK_BYTES) + 2
    for _ in range(chunks):
        chunk = source.read(CHUNK_BYTES)
        if not chunk:
            return
        total += len(chunk)
        if total > limit:
            raise InstallError(f"Pact FFI {label} exceeds {limit} bytes")
        target.write(chunk)
    raise InstallError(f"Pact FFI {label} exceeded bounded copy iterations")


def archive_digest(archive: Path) -> str:
    """Hash one bounded regular archive."""
    if archive.is_symlink() or not archive.is_file():
        raise InstallError(f"Pact FFI archive is not a regular file: {archive}")
    if archive.stat().st_size > MAX_ARCHIVE_BYTES:
        raise InstallError(f"Pact FFI archive exceeds {MAX_ARCHIVE_BYTES} bytes")
    digest = hashlib.sha256()
    with archive.open("rb") as source:
        for _ in range((MAX_ARCHIVE_BYTES // CHUNK_BYTES) + 2):
            chunk = source.read(CHUNK_BYTES)
            if not chunk:
                return digest.hexdigest()
            digest.update(chunk)
    raise InstallError("Pact FFI archive exceeded bounded hash iterations")


def is_transient_download_error(error: BaseException) -> bool:
    """Allow-list transient network errors eligible for download retry."""
    if isinstance(error, urllib.error.HTTPError):
        return error.code == 408 or error.code == 429 or error.code >= 500
    if isinstance(error, urllib.error.URLError):
        return True
    return isinstance(
        error, (TimeoutError, ConnectionError, http.client.HTTPException)
    )


def download_attempt(asset: Asset, directory: Path) -> Path:
    """Execute one bounded download attempt and verify the asset digest."""
    temporary = tempfile.NamedTemporaryFile(
        mode="wb", prefix=".pact-ffi-", suffix=".gz", dir=directory, delete=False
    )
    archive = Path(temporary.name)
    complete = False
    failure: Exception | None = None
    try:
        url = f"{RELEASE_BASE}/{asset.filename}"
        with urllib.request.urlopen(url, timeout=60) as response:  # noqa: S310 - fixed HTTPS release origin and locked asset names.  # nosemgrep: python.lang.security.audit.dynamic-urllib-use-detected.dynamic-urllib-use-detected -- RELEASE_BASE is a fixed HTTPS origin and asset names come from the lock
            with temporary:
                copy_bounded(response, temporary, MAX_ARCHIVE_BYTES, "archive")
        actual = archive_digest(archive)
        if actual != asset.sha256:
            raise InstallError(
                f"Pact FFI digest mismatch: expected {asset.sha256}, got {actual}"
            )
        complete = True
    except (InstallError, OSError, http.client.HTTPException) as error:
        failure = error
    except BaseException:
        cleanup_temporary(temporary, archive, remove=True)
        raise
    cleanup_error = cleanup_temporary(temporary, archive, remove=not complete)
    raise_install_failure(failure, cleanup_error)
    return archive


def download_archive(asset: Asset, directory: Path) -> Path:
    """Download one bounded archive with bounded retries for transient failures."""
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    last_error: Exception | None = None
    for attempt in range(DOWNLOAD_ATTEMPTS):
        try:
            return download_attempt(asset, directory)
        except (OSError, http.client.HTTPException) as error:
            if not is_transient_download_error(error):
                raise InstallError(f"Pact FFI download failed: {error}") from error
            last_error = error
            if attempt + 1 < DOWNLOAD_ATTEMPTS:
                delay = RETRY_DELAYS[min(attempt, len(RETRY_DELAYS) - 1)]
                sys.stderr.write(
                    f"pact-ffi: download attempt {attempt + 1}/{DOWNLOAD_ATTEMPTS} failed: {error}; retrying in {delay:g}s\n"
                )
                SLEEP(delay)
    raise InstallError(
        f"Pact FFI download failed after {DOWNLOAD_ATTEMPTS} attempts: {last_error}"
    )


def extract_archive(
    archive: Path,
    directory: Path,
    asset: Asset,
    *,
    max_library_bytes: int = MAX_LIBRARY_BYTES,
) -> Path:
    """Verify, bound, and atomically extract one FFI library."""
    actual = archive_digest(archive)
    if actual != asset.sha256:
        raise InstallError(
            f"Pact FFI digest mismatch: expected {asset.sha256}, got {actual}"
        )
    if Path(asset.library).name != asset.library:
        raise InstallError(f"invalid Pact FFI library name: {asset.library!r}")
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    destination = directory / asset.library
    temporary = tempfile.NamedTemporaryFile(
        mode="wb", prefix=".pact-ffi-library-", dir=directory, delete=False
    )
    temporary_path = Path(temporary.name)
    failure: InstallError | None = None
    try:
        with gzip.open(archive, "rb") as source:
            with temporary:
                copy_bounded(source, temporary, max_library_bytes, "decompressed size")
        temporary_path.chmod(0o755)
        os.replace(temporary_path, destination)
    except InstallError as error:
        failure = error
    except (EOFError, OSError) as error:
        failure = InstallError(f"invalid Pact FFI gzip archive: {error}")
    except BaseException:
        cleanup_temporary(temporary, temporary_path, remove=True)
        raise
    cleanup_error = cleanup_temporary(temporary, temporary_path, remove=failure is not None)
    raise_install_failure(failure, cleanup_error)
    return destination


def cleanup_temporary(
    temporary: BinaryIO,
    path: Path,
    *,
    remove: bool,
) -> InstallError | None:
    """Close a temporary file and still attempt unlink after close failure."""
    failures: list[str] = []
    try:
        temporary.close()
    except OSError as error:
        failures.append(f"close {path.name}: {error}")
    if remove:
        try:
            path.unlink(missing_ok=True)
        except OSError as error:
            failures.append(f"unlink {path.name}: {error}")
    if failures:
        return InstallError("Pact FFI temporary cleanup failed: " + "; ".join(failures))
    return None


def raise_install_failure(
    failure: Exception | None,
    cleanup_error: InstallError | None,
) -> None:
    """Raise one primary or cleanup failure without discarding either."""
    if failure is not None and cleanup_error is not None:
        raise InstallError(f"{failure}; {cleanup_error}") from failure
    if failure is not None:
        raise failure
    if cleanup_error is not None:
        raise cleanup_error


def fix_macos_install_name(system_name: str, library: Path) -> None:
    """Apply the same absolute install name required by pact-go upstream."""
    if system_name != "Darwin":
        return
    try:
        subprocess.run(  # noqa: S603 - fixed Apple tool and verified library path.
            ("/usr/bin/install_name_tool", "-id", str(library), str(library)),
            check=True,
            timeout=30,
        )
    except (OSError, subprocess.SubprocessError) as error:
        raise InstallError(f"failed to set Pact FFI install name: {error}") from error


def cached_archive_path(asset: Asset, cache_dir: Path) -> Path:
    """Key the kept archive by its pinned digest so a pin change downloads the new asset."""
    return cache_dir / f"{asset.sha256}-{asset.filename}"


def cached_archive(asset: Asset, cache_dir: Path) -> Path:
    """Return the kept archive, downloading it once; extract_archive re-verifies its digest."""
    archive = cached_archive_path(asset, cache_dir)
    if archive.exists():
        return archive
    downloaded = download_archive(asset, cache_dir)
    try:
        os.replace(downloaded, archive)
    except OSError as error:
        failure = InstallError(f"failed to keep Pact FFI archive: {error}")
        try:
            downloaded.unlink(missing_ok=True)
        except OSError as cleanup:
            raise InstallError(f"{failure}; unlink {downloaded.name}: {cleanup}") from error
        raise failure from error
    return archive


def require_contained(cache_dir: Path, cache_root: Path | None) -> None:
    """Refuse a cache directory that resolves outside cache_root or lacks cache_root."""
    if cache_root is None:
        raise InstallError(f"cache_dir requires cache_root: {cache_dir}")
    if not cache_dir.resolve().is_relative_to(cache_root.resolve()):
        raise InstallError(f"Pact FFI cache directory resolves outside {cache_root}: {cache_dir}")


def install(
    module: Path,
    library_dir: Path,
    *,
    cache_dir: Path | None = None,
    cache_root: Path | None = None,
) -> Path:
    """Verify the dependency pin, then install the matching locked asset.

    With cache_dir, cache_dir must resolve beneath cache_root; the verified archive stays
    there and later runs re-verify it against the pinned digest instead of downloading.
    """
    verify_pact_go_pin(module)
    system_name = platform.system()
    asset = select_asset(system_name, platform.machine())
    if cache_dir is not None:
        require_contained(cache_dir, cache_root)
        cache_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
        archive = cached_archive(asset, cache_dir)
        library = extract_archive(archive, library_dir, asset)
    else:
        archive = download_archive(asset, library_dir)
        try:
            library = extract_archive(archive, library_dir, asset)
        finally:
            archive.unlink(missing_ok=True)
    fix_macos_install_name(system_name, library)
    return library


def print_asset_digest() -> int:
    """Print the pinned digest of the selected asset or fail on an unsupported host."""
    try:
        asset = select_asset(platform.system(), platform.machine())
    except InstallError as error:
        print(f"Pact FFI install failed: {error}", file=sys.stderr)
        return EXIT_ERROR
    print(asset.sha256)
    return 0


def main() -> int:
    """Parse bounded CI inputs and install the locked FFI artifact."""
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--asset-digest",
        action="store_true",
        help="print the pinned asset digest for the current platform and exit",
    )
    parser.add_argument("--lib-dir", type=Path)
    parser.add_argument("--module", type=Path, default=Path("testutil/pact/go.mod"))
    parser.add_argument(
        "--cache-dir",
        type=Path,
        metavar="DIR",
        help="keep the verified archive in DIR, which must resolve under the working directory; later runs re-verify it",
    )
    arguments = parser.parse_args()
    if arguments.asset_digest:
        return print_asset_digest()
    if arguments.lib_dir is None:
        parser.error("the following arguments are required: --lib-dir")
    try:
        library = install(
            arguments.module,
            arguments.lib_dir,
            cache_dir=arguments.cache_dir,
            cache_root=Path.cwd() if arguments.cache_dir is not None else None,
        )
    except InstallError as error:
        print(f"Pact FFI install failed: {error}", file=sys.stderr)
        return EXIT_ERROR
    print(f"installed verified Pact FFI v{FFI_VERSION}: {library}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
