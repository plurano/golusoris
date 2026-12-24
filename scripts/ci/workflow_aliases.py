#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Write workflow YAML anchors and aliases out for the CI checks that read workflows line by line.

The result reads as if every aliased step and value were written where it is used. Forms read:
a step (`- &name` alone, `- *name`) and a mapping value (`key: &name ...`, `key: *name`).
Any other anchor or alias form, an alias with no earlier anchor and an anchor name used twice are
errors. Block scalar text is copied as written. `steps: *name` stays for its own reader.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path
from typing import NamedTuple

NAME = r"([^\s\[\]{},]+)"
KEY = r"[^\s:#&*\[{][^:#]*:"
STEP_ANCHOR = re.compile(rf"^      - &{NAME}\s*(?:#.*)?$")
STEP_ALIAS = re.compile(rf"^      - \*{NAME}\s*(?:#.*)?$")
VALUE_ANCHOR = re.compile(rf"^(\s*(?:- )?)([\w-]+): +&{NAME}(?: +(.*))?$")
VALUE_ALIAS = re.compile(rf"^(\s*(?:- )?)([\w-]+): +\*{NAME}\s*(?:#.*)?$")
# Where a node starts, optionally inside a flow collection: any anchor or alias not read above.
OTHER_FORM = re.compile(rf"^\s*(?:- +)*(?:{KEY}\s+)?(?:[\[{{](?:.*[\[{{,:])?\s*)?[&*][^\s&*]")
BLOCK_SCALAR = re.compile(
    rf"^(?P<prefix>\s*(?:- +)*)(?P<key>{KEY}\s+)?(?:&{NAME}\s+)?[|>][-+0-9]*\s*(?:#.*)?$"
)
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
        self.names: set[str] = set()
        self.dash = False
        self.scalar: int | None = None  # column that block scalar text stands behind

    def define(self, name: str) -> None:
        """Record one anchor name; each may be used once."""
        if name in self.names:
            raise ValueError(f"anchor &{name} is defined twice")
        self.names.add(name)

    def close(self, indent: int) -> None:
        """Store every open anchor that a line at this column ends."""
        while self.open and indent <= self.open[-1].indent:
            anchor = self.open.pop()
            body = self.out[anchor.start :]
            while body and after_body(body[-1], anchor.indent):
                body.pop()
            if anchor.head is None:
                self.steps[anchor.name] = body
            else:
                self.values[anchor.name] = Value(anchor.head, anchor.indent, body)

    def step(self, line: str) -> bool:
        """Read a step anchor or alias line; False for any other line."""
        anchor = STEP_ANCHOR.match(line)
        if anchor:
            self.define(anchor.group(1))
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

    def alias(self, prefix: str, key: str, name: str) -> None:
        """Append the value an alias stands for, moved to the column of its key."""
        if name not in self.values:
            raise ValueError(f"value alias *{name} has no earlier value anchor")
        stored = self.values[name]
        shift = len(prefix) - stored.indent
        self.out.append(f"{prefix}{key}: {stored.head}".rstrip())
        self.out.extend(
            " " * (len(text) - len(text.lstrip(" ")) + shift) + text.lstrip(" ") if text else ""
            for text in stored.body
        )

    def value(self, line: str) -> None:
        """Append one ordinary line, writing out a value anchor or alias."""
        anchor = VALUE_ANCHOR.match(line)
        alias = VALUE_ALIAS.match(line)
        if anchor:
            self.anchor(line, *anchor.groups(default=""))
        elif alias and alias.group(2) != "steps":
            self.alias(*alias.groups())
        elif not alias and OTHER_FORM.match(line):
            raise ValueError(f"anchor or alias form not read: {line.strip()}")
        else:
            self.out.append(line)

    def anchor(self, line: str, prefix: str, key: str, name: str, head: str) -> None:
        """Append an anchored value without its anchor and start reading its nested lines."""
        self.define(name)
        if key == "steps":
            self.out.append(line)
            return
        self.out.append(f"{prefix}{key}: {head}".rstrip())
        self.open.append(Open(name, len(prefix), head, len(self.out)))

    def first_key(self, line: str, indent: int) -> str:
        """Return the first line of an anchored step with its dash written in front."""
        self.dash = False
        if indent != STEP_INDENT + 2:
            raise ValueError(f"step anchor with no step in front of: {line.strip()}")
        return line[:STEP_INDENT] + "- " + line[STEP_INDENT + 2 :]

    def read(self, line: str) -> None:
        """Read one input line."""
        indent = len(line) - len(line.lstrip(" "))
        in_scalar = self.scalar is not None and indent > self.scalar
        if in_scalar or not line.strip() or line.lstrip().startswith("#"):
            self.out.append(line)
            return
        if self.open and self.open[-1].head is not None and indent == self.open[-1].indent:
            if line.lstrip().startswith("-"):
                raise ValueError(f"list at the column of its anchored key not read: {line.strip()}")
        self.close(indent)
        if self.dash:
            line = self.first_key(line, indent)
        self.scalar = scalar_column(line)
        if not self.step(line):
            self.value(line)


def after_body(line: str, indent: int) -> bool:
    """Report whether a line behind an anchored value is blank or a comment outside that value."""
    text = line.lstrip(" ")
    return not text or (text.startswith("#") and len(line) - len(text) <= indent)


def scalar_column(line: str) -> int | None:
    """Return the column that block scalar text stands behind, None when line starts none."""
    match = BLOCK_SCALAR.match(line)
    if not match:
        return None
    prefix = match.group("prefix")
    return len(prefix) if match.group("key") else max(prefix.rfind("-"), 0)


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
    """Print one expanded workflow; exit 1 on a form it cannot read, 3 on usage or read error."""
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
