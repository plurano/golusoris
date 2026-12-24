# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Refuse Go comments that state how a dependency version behaves without naming a test that shows it.

A comment that names a version of a module its go.mod directly requires must name a Test function of
its own package directory. The gate cannot judge whether that test covers the statement; a reviewer
does. Statements without a version and indirect modules are out of reach.
"""

from __future__ import annotations

import functools
import re
import sys
from collections.abc import Iterator
from pathlib import Path

import gomod
import repo_git

# Comments first; strings and runes are consumed so that "//" inside them is not a comment.
TOKEN = re.compile(
    r"""(?P<comment>//[^\n]*|/\*.*?\*/)|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'|`[^`]*`""",
    re.DOTALL,
)
MARKER = re.compile(r"^[ \t]*(?://|/\*|\*(?!/))|\*/", re.MULTILINE)
MENTION = re.compile(
    r"(?<![\w./-])(?P<name>[A-Za-z][\w./-]*)(?:['\u2019]s)?(?:@|[\s,:(\[]+)(?P<version>v\d+\.\d+(?:\.\d+)?)"
)
MAJOR_SUFFIX = re.compile(r"(?:/|\.)v\d+$")
GENERATED = re.compile(r"^// Code generated .* DO NOT EDIT\.$", re.MULTILINE)
TEST_NAME = re.compile(r"\bTest\w+")
TEST_FUNC = re.compile(r"^func (Test\w*)\(\w+ \*testing\.T\)", re.MULTILINE)


def comment_groups(source: str) -> Iterator[tuple[int, str]]:
    """Yield the offset and text of each comment group; adjacent comment lines form one group."""
    start = end = -1
    for token in TOKEN.finditer(source):
        if token["comment"] is None:
            continue
        gap = source[end : token.start()] if end >= 0 else ""
        if end >= 0 and not gap.strip() and gap.count("\n") <= 1:
            end = token.end()
            continue
        if end >= 0:
            yield start, source[start:end]
        start, end = token.span()
    if end >= 0:
        yield start, source[start:end]


def names_module(name: str, module: str) -> bool:
    """Report whether name is one element of the module path, a tail of it, or a package below it."""
    parts = name.lower().split("/")
    path = MAJOR_SUFFIX.sub("", module.lower()).split("/")
    if len(parts) == 1:
        return name.lower() in path[1:]
    for index, part in enumerate(parts):
        if part == path[-1] and path[-index - 1 :] == parts[: index + 1]:
            return True
    return False


@functools.cache
def direct_modules(directory: Path, root: Path) -> frozenset[str]:
    """Return the modules directly required by the nearest go.mod between directory and root."""
    for parent in (directory, *directory.parents):
        if (parent / "go.mod").is_file():
            return gomod.read_go_mod(parent / "go.mod").direct
        if parent == root:
            break
    raise gomod.GoModError(f"no go.mod at or above {directory}")


@functools.cache
def package_tests(directory: Path) -> frozenset[str]:
    """Return the Test functions declared in the _test.go files of directory."""
    found: set[str] = set()
    for path in directory.glob("*_test.go"):
        found.update(TEST_FUNC.findall(path.read_text(encoding="utf-8")))
    return frozenset(found)


def file_findings(path: Path, root: Path) -> tuple[int, list[str]]:
    """Count the dependency version mentions of one file and describe those without a proof."""
    source = path.read_text(encoding="utf-8")
    findings: list[str] = []
    count = 0
    if GENERATED.search(source):
        return count, findings
    for offset, group in comment_groups(source):
        # Same-length blanks keep offsets valid while a name and its version may sit on two lines.
        text = MARKER.sub(lambda marker: " " * len(marker[0]), group)
        for mention in MENTION.finditer(text):
            name = mention["name"].rstrip(".-/")
            if not any(names_module(name, module) for module in direct_modules(path.parent, root)):
                continue
            count += 1
            if package_tests(path.parent).isdisjoint(TEST_NAME.findall(text)):
                line = source.count("\n", 0, offset + mention.start()) + 1
                findings.append(
                    f"{path.relative_to(root).as_posix()}:{line}: comment states {name} {mention['version']} "
                    "without a proof: name the Test function of this package that shows the behaviour"
                )
    return count, findings


def main(argv: list[str]) -> int:
    """Check every Go file below the root; exit 1 on findings and 2 when the check cannot run."""
    if len(argv) > 1:
        print("usage: comment_proof_policy.py [ROOT]", file=sys.stderr)
        return 2
    root = Path(argv[0] if argv else Path(__file__).parents[2]).resolve()
    count = 0
    findings: list[str] = []
    try:
        files = [path for path in repo_git.worktree_files(root, "*.go") if not path.is_symlink()]
        if not files:
            raise repo_git.GitError(f"no Go files below {root}")
        for path in files:
            mentions, found = file_findings(path, root)
            count += mentions
            findings.extend(found)
    except (repo_git.GitError, gomod.GoModError, OSError, UnicodeError) as error:
        print(f"comment-proof-policy: {error}", file=sys.stderr)
        return 2
    if findings:
        print("\n".join(findings), file=sys.stderr)
        return 1
    print(f"comment-proof-policy: {count} dependency version comments name a test")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
