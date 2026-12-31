# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Extract module dependencies with Go's official go.mod parser."""

from __future__ import annotations

import json
import subprocess  # Runs only the fixed go mod edit command below. # nosec B404
from dataclasses import dataclass
from pathlib import Path

MAX_ENTRIES = 10_000


class GoModError(Exception):
    """Raised when Go cannot read or parse a go.mod file."""


@dataclass(frozen=True)
class Replacement:
    """Both sides of a Go replace directive, with omitted versions represented by None."""

    old_path: str
    old_version: str | None
    new_path: str
    new_version: str | None


@dataclass(frozen=True)
class GoMod:
    """Module paths, replacements, direct requirements and all required versions."""

    requires: frozenset[str]
    replacements: tuple[Replacement, ...]
    direct: frozenset[str] = frozenset()
    versions: tuple[tuple[str, str], ...] = ()

    @property
    def replace_targets(self) -> tuple[str, ...]:
        """Return target paths in directive order for CI scope resolution."""
        return tuple(item.new_path for item in self.replacements)


def meets_release(version: str, minimum: str) -> bool:
    """Compare a Go-canonicalized version against a stable release, ignoring build metadata."""
    base, _, prerelease = version.partition("+")[0].partition("-")
    release = tuple(map(int, base.removeprefix("v").split(".")))
    floor = tuple(map(int, minimum.removeprefix("v").split(".")))
    return release > floor or (release == floor and not prerelease)


def read_go_mod(path: Path) -> GoMod:
    """Read module JSON through Go, bounding dependency extraction."""
    resolved = path.resolve()
    if resolved.name != "go.mod" or not resolved.is_file():
        raise GoModError(f"could not read {path}: not a regular go.mod file")
    try:
        proc = subprocess.run(  # noqa: S603 - fixed Go command without shell. # nosec B603 B607
            ["go", "mod", "edit", "-json", str(resolved)],  # noqa: S607 - setup-go supplies Go on PATH.
            capture_output=True,
            text=True,
            timeout=30,
            check=False,
        )
    except (OSError, subprocess.SubprocessError, UnicodeError) as error:
        raise GoModError(f"could not read {path}: {error}") from error
    if proc.returncode != 0:
        raise GoModError(
            f"go mod edit failed for {path} (exit {proc.returncode}): {proc.stderr.strip()}"
        )
    try:
        data = json.loads(proc.stdout)
        requires = data.get("Require") or []
        replaces = data.get("Replace") or []
        if not isinstance(requires, list) or not isinstance(replaces, list):
            raise GoModError(f"invalid dependency lists from Go for {path}")
        if len(requires) + len(replaces) > MAX_ENTRIES:
            raise GoModError(f"entry bound exceeded for {path}: max {MAX_ENTRIES}")
        return GoMod(
            frozenset(item["Path"] for item in requires),
            tuple(
                Replacement(
                    item["Old"]["Path"],
                    item["Old"].get("Version"),
                    item["New"]["Path"],
                    item["New"].get("Version"),
                )
                for item in replaces
            ),
            frozenset(item["Path"] for item in requires if not item.get("Indirect")),
            tuple((item["Path"], item["Version"]) for item in requires),
        )
    except (ValueError, TypeError, KeyError, AttributeError) as error:
        raise GoModError(f"invalid module JSON from Go for {path}: {error}") from error
