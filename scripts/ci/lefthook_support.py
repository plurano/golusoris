#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Read lefthook.yml for the tests that check pre-push wiring."""

from __future__ import annotations

from pathlib import Path


def pre_push_block(lefthook: Path) -> list[str]:
    """Return the lines under the top-level pre-push key of a lefthook file."""
    lines = lefthook.read_text(encoding="utf-8").splitlines()
    start = next(i for i, line in enumerate(lines) if line.startswith("pre-push:"))
    block: list[str] = []
    for line in lines[start + 1 :]:
        if line and not line[0].isspace():
            break
        block.append(line)
    return block
