#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Write workflow YAML anchors and aliases out for the CI checks that read workflows line by line.

The result reads as if every aliased step and value were written where it is used. Forms read:
a step (`- &name` alone, `- *name`) and a mapping value (`key: &name ...`, `key: *name`).
A step alias with no earlier anchor is an error. A value alias with no earlier anchor stays as
written, so the check that needs the value fails. `steps: *name` stays for its own reader.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path
from typing import NamedTuple

NAME = r"([^\s\[\]{},]+)"
STEP_ANCHOR = re.compile(rf"^      - &{NAME}\s*(?:#.*)?$")
STEP_ALIAS = re.compile(rf"^      - \*{NAME}\s*(?:#.*)?$")
VALUE_ANCHOR = re.compile(rf"^(\s*(?:- )?)([\w-]+): +&{NAME}(?: +(.*))?$")
VALUE_ALIAS = re.compile(rf"^(\s*(?:- )?)([\w-]+): +\*{NAME}\s*(?:#.*)?$")
BLOCK_HEADER = re.compile(r"^(?:[|>][1-9+-]*)?\s*(?:#.*)?$")
STEP_INDENT = 6


class Value(NamedTuple):
    """An anchored value: the text on the key line, the key column, and the nested lines."""

    head: str
    indent: int
    body: list[str]


class Open(NamedTuple):
    """An anchor whose nested lines are still being read."""

    name: str
    indent: int
    head: str | None  # None for a step
    start: int


class Expander:
    """One pass over one workflow."""

    def __init__(self) -> None:
        """Start with no output, no anchors and no open block."""
        self.out: list[str] = []
        self.steps: dict[str, list[str]] = {}
        self.values: dict[str, Value] = {}
        self.open: list[Open] = []
        self.dash = False

    def close(self, indent: int) -> None:
        """Store every open anchor that a line at this column ends."""
        while self.open and indent <= self.open[-1].indent:
            anchor = self.open.pop()
            body = self.out[anchor.start :]
            while body and (not body[-1].strip() or body[-1].lstrip().startswith("#")):
                body.pop()
            if anchor.head is None:
                self.steps[anchor.name] = body
            else:
                self.values[anchor.name] = Value(anchor.head, anchor.indent, body)

    def step(self, line: str) -> bool:
        """Read a step anchor or alias line; False for any other line."""
        anchor = STEP_ANCHOR.match(line)
        if anchor:
            self.open.append(Open(anchor.group(1), STEP_INDENT, None, len(self.out)))
            self.dash = True
            return True
        alias = STEP_ALIAS.match(line)
        if not alias:
            return False
        if alias.group(1) not in self.steps:
            raise ValueError(f"step alias *{alias.group(1)} has no earlier step anchor")
        self.out.extend(self.steps[alias.group(1)])
        return True

    def value(self, line: str) -> None:
        """Append one ordinary line, writing out a value anchor or alias."""
        anchor = VALUE_ANCHOR.match(line)
        alias = VALUE_ALIAS.match(line)
        if anchor and anchor.group(2) != "steps":
            prefix, key, name, rest = anchor.groups()
            head = rest or ""
            self.out.append(f"{prefix}{key}: {head}".rstrip())
            if BLOCK_HEADER.match(head):
                self.open.append(Open(name, len(prefix), head, len(self.out)))
            else:
                self.values[name] = Value(head, len(prefix), [])
        elif alias and alias.group(2) != "steps" and alias.group(3) in self.values:
            prefix, key, name = alias.groups()
            stored = self.values[name]
            shift = len(prefix) - stored.indent
            self.out.append(f"{prefix}{key}: {stored.head}".rstrip())
            self.out.extend(
                " " * (len(text) - len(text.lstrip(" ")) + shift) + text.lstrip(" ")
                if text
                else ""
                for text in stored.body
            )
        else:
            self.out.append(line)

    def read(self, line: str) -> None:
        """Read one input line."""
        content = line.strip() and not line.lstrip().startswith("#")
        if content:
            self.close(len(line) - len(line.lstrip(" ")))
        if self.step(line):
            return
        if content and self.dash:
            line = line[:STEP_INDENT] + "- " + line[STEP_INDENT + 2 :]
            self.dash = False
        self.value(line)


def expand(lines: list[str]) -> list[str]:
    """Return lines with every step and value alias written out."""
    expander = Expander()
    for line in lines:
        expander.read(line)
    return expander.out


def expand_text(path: Path) -> str:
    """Read one workflow and return its text with every alias written out."""
    lines = path.read_text(encoding="utf-8").splitlines()
    return "".join(f"{line}\n" for line in expand(lines))


def main(argv: list[str]) -> int:
    """Print one expanded workflow; exit 1 on an unknown step alias, 3 on usage or read error."""
    if len(argv) != 1:
        sys.stderr.write("usage: workflow_aliases.py WORKFLOW\n")
        return 3
    try:
        text = expand_text(Path(argv[0]))
    except (OSError, UnicodeDecodeError) as err:
        sys.stderr.write(f"workflow_aliases: read: {err}\n")
        return 3
    except ValueError as err:
        sys.stderr.write(f"{argv[0]}: {err}\n")
        return 1
    sys.stdout.write(text)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
