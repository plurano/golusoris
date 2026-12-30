# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Build a repository Go helper into a process-private directory and return its argv."""

from __future__ import annotations

import atexit
import os
import shutil
import subprocess  # Runs only a fixed go build. # nosec B404
import tempfile
from pathlib import Path


def build_command(directory: Path, label: str, timeout: int) -> list[str]:
    """Build the Go command in directory and return the argv that runs it.

    Raises OSError when no Go compiler is on PATH; a failed build raises
    CalledProcessError and a slow one TimeoutExpired, so callers fail closed.
    """
    go = shutil.which("go")
    if go is None:
        raise OSError(f"{label}: Go compiler unavailable")
    build_dir = tempfile.mkdtemp(prefix=f"{directory.name.replace('_', '-')}-")
    atexit.register(shutil.rmtree, build_dir, ignore_errors=True)
    output = Path(build_dir) / directory.name
    if os.name == "nt":
        output = output.with_suffix(".exe")
    subprocess.run(  # noqa: S603 - fixed argv and build paths. # nosec B603
        [go, "build", "-p=2", "-o", str(output), "./..."],
        cwd=directory,
        check=True,
        capture_output=True,
        timeout=timeout,
    )
    return [str(output)]
