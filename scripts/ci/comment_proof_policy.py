# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Refuse Go comments that state how a dependency version behaves without naming a test that shows it.

When one sentence of a comment holds a full version (v1.2.3) and the name of a module that its go.mod
directly requires, in any order and wording, the comment must name a Test function of its own package
directory. The name is the last element of the module path without its major version, alone, as part of a
longer path or before an exported identifier (gobot.NewRobot); the word "Go" alone is the language. The
gate cannot judge whether the test covers the statement; a reviewer does. Out of reach: name and version
in different sentences, a comment behind code that goes on in the next line, a shortened version, a
version glued to a word or path (dir/v1.2.3, gobot-v2.6.0) or with a capital V, any other name of the module, indirect modules,
and generated files. A sentence ends at a full stop, question mark or exclamation mark before a capital
letter, except after e.g., i.e., cf. and vs. A test behind a build tag other than "ignore" is a proof.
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
SENTENCE_END = re.compile(r"(?<!\be\.g)(?<!\bi\.e)(?<!\bcf)(?<!\bvs)[.!?][^\w\s]*\s[\s/*]*(?=[A-Z])")
VERSION = re.compile(r"(?<![\w/])v\d+\.\d+\.\d+")
WORD = re.compile(r"[\w./-]+")
IDENTIFIER = re.compile(r"\.[A-Z].*")
MAJOR_SUFFIX = re.compile(r"(?:/|\.)v\d+$")
GENERATED = re.compile(r"// Code generated .* DO NOT EDIT\.")
TEST_NAME = re.compile(r"\bTest\w+")
TEST_FUNC = re.compile(r"func\s+(Test\w*)\s*\(\s*\w*\s*\*\s*testing\s*\.\s*T\s*,?\s*\)\s*\{")
NEVER_BUILT = re.compile(r"//go:build\s+ignore\s*")


def header_comments(source: str) -> list[str]:
    """Return the comments before the first code of a Go file."""
    found: list[str] = []
    end = 0
    for token in TOKEN.finditer(source):
        if source[end : token.start()].strip():
            break
        found.append(token[0])
        end = token.end()
    return found


def is_generated(source: str) -> bool:
    """Report whether a line comment before the first code holds the marker of a generated file."""
    return any(GENERATED.fullmatch(comment) for comment in header_comments(source))


def comment_groups(source: str) -> Iterator[tuple[int, str]]:
    """Yield the offset and text of each comment group.

    Adjacent comment lines form one group; a comment behind code is a group of its own.
    """
    start = end = -1
    for token in TOKEN.finditer(source):
        if token["comment"] is None:
            continue
        if end >= 0:
            gap = source[end : token.start()]
            behind_code = source[source.rfind("\n", 0, start) + 1 : start].strip()
            if not behind_code and not gap.strip() and gap.count("\n") <= 1:
                end = token.end()
                continue
            yield start, source[start:end]
        start, end = token.span()
    if end >= 0:
        yield start, source[start:end]


def names_module(word: str, module: str) -> bool:
    """Report whether word is the last element of the module path, a tail of it, or a package below it."""
    parts = [MAJOR_SUFFIX.sub("", part) for part in IDENTIFIER.sub("", word).lower().split("/")]
    path = MAJOR_SUFFIX.sub("", module.lower()).split("/")
    return any(path[-length:] == parts[:length] for length in range(1, len(parts) + 1))


def sentences(text: str) -> Iterator[tuple[int, str]]:
    """Yield the offset and text of each sentence."""
    start = 0
    for end in SENTENCE_END.finditer(text):
        yield start, text[start : end.end()]
        start = end.end()
    yield start, text[start:]


def named_module(text: str, modules: frozenset[str]) -> str | None:
    """Return the first word of text that names one of the modules."""
    for match in WORD.finditer(text):
        word = match[0].strip("./")
        if word.lower() != "go" and any(names_module(word, module) for module in modules):
            return word
    return None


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
    """Return the Test functions in directory that go test can run."""
    found: set[str] = set()
    for path in directory.glob("*_test.go"):
        if path.is_symlink():  # Its target may lie outside the checkout.
            continue
        source = path.read_text(encoding="utf-8-sig")
        if path.name.startswith(("_", ".")) or any(map(NEVER_BUILT.fullmatch, header_comments(source))):
            continue
        # Comments and strings may hold the text of a test that does not exist.
        names = TEST_FUNC.findall(TOKEN.sub(" ", source))
        found.update(name for name in names if not name.removeprefix("Test")[:1].islower())
    return frozenset(found)


def file_findings(path: Path, root: Path) -> tuple[int, list[str]]:
    """Count the dependency version mentions of one file and describe those without a proof."""
    source = path.read_text(encoding="utf-8-sig")  # Go accepts a leading byte order mark.
    findings: list[str] = []
    count = 0
    if is_generated(source):
        return count, findings
    for offset, group in comment_groups(source):
        for start, sentence in sentences(group):
            version = VERSION.search(sentence)
            name = named_module(sentence, direct_modules(path.parent, root)) if version else None
            if not version or not name:
                continue
            count += 1
            if not package_tests(path.parent).isdisjoint(TEST_NAME.findall(group)):
                continue
            line = source.count("\n", 0, offset + start + version.start()) + 1
            findings.append(
                f"{path.relative_to(root).as_posix()}:{line}: comment states {name} {version[0]} without "
                "a proof: name the Test function of this package that shows the behaviour"
            )
    return count, findings


def main(argv: list[str]) -> int:
    """Check every Go file below the root; exit 1 on findings and 3 when the check cannot run."""
    if len(argv) > 1:
        print("usage: comment_proof_policy.py [ROOT]", file=sys.stderr)
        return 3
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
        return 3
    if findings:
        print("\n".join(findings), file=sys.stderr)
        return 1
    print(f"comment-proof-policy: {count} dependency version comments name a test")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
