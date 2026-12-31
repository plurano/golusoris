#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""File writing shared by tests that work in a scratch git repository."""

from __future__ import annotations

from pathlib import Path


class ScratchWriteMixin:
    """Give a TestCase with `root` and `git` a staging file writer."""

    root: Path

    def git(self, *args: str) -> None:
        """Run one git command in the scratch repository; the test class supplies it."""
        raise NotImplementedError

    def write(self, name: str, text: str, *, stage: bool = True) -> None:
        """Write a UTF-8 file into the scratch repository and optionally stage it."""
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(text.encode("utf-8"))
        if stage:
            self.git("add", "--", name)
