# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Refuse Bash 4+ constructs in shell scripts reachable from git hooks."""

from __future__ import annotations

import itertools
import posixpath
import re
import sys
from pathlib import Path
from typing import NamedTuple

MAX_CLOSURE_ROUNDS = 10
MAX_FILES = 4096
MAX_FILE_LINES = 100_000
MAX_MATCHES_PER_LINE = 256
MAX_REFS_PER_FILE = 4096
DEFAULT_ROOT = Path(__file__).resolve().parents[2]

SCRIPT_REF_RE = re.compile(r"scripts/[A-Za-z0-9_./-]+\.sh")
_NEWLINE_RE = re.compile(r"\r\n|\r|\n")

_WORD_CONSTRUCT = r"(?<![A-Za-z0-9_./-])(?:mapfile|readarray|coproc)(?![A-Za-z0-9_./-])"
_DECL_CONSTRUCT = (
    r"(?<![A-Za-z0-9_./-])(?:declare|local|typeset)"
    r"(?:[ \t]+[-+][A-Za-z]+)*[ \t]+-[A-Za-z]*[An][A-Za-z]*(?![A-Za-z0-9_./=-])"
)
_PARAM_TARGET = r"(?:[A-Za-z_][A-Za-z0-9_]*(?:\[[^\]]+\])?|[0-9]+|[@*])"
_CASE_CHANGE_CONSTRUCT = rf"\$\{{{_PARAM_TARGET}(?:,,?|\^\^?)[^}}\n]*\}}"
_TRANSFORM_CONSTRUCT = rf"\$\{{{_PARAM_TARGET}@[A-Za-z]\}}"
_AMP_APPEND_CONSTRUCT = r"&>>"
_PIPE_AMP_CONSTRUCT = r"(?<![|\\])\|&(?!&)"
_CASE_TERM_CONSTRUCT = r";;&|;&"

CONSTRUCT_RE = re.compile(
    "|".join(
        (
            _WORD_CONSTRUCT,
            _DECL_CONSTRUCT,
            _CASE_CHANGE_CONSTRUCT,
            _TRANSFORM_CONSTRUCT,
            _AMP_APPEND_CONSTRUCT,
            _PIPE_AMP_CONSTRUCT,
            _CASE_TERM_CONSTRUCT,
        )
    )
)


class CompatError(Exception):
    """Operational or CLI validation failure requiring exit code 3."""


class Finding(NamedTuple):
    """Represent one Bash 4+ construct finding."""

    path: str
    line: int
    construct: str


class CliConfig(NamedTuple):
    """Parsed command-line mode and arguments."""

    hooks_mode: bool
    root: Path
    paths: tuple[str, ...]


def _set_root_once(current: Path | None, value: str) -> Path:
    """Validate a non-empty --root value and forbid duplicate --root flags."""
    if current is not None or not value:
        raise CompatError("--root requires one non-empty directory argument")
    return Path(value)


def _parse_hooks_args(args: list[str]) -> CliConfig:
    """Parse --hooks mode options and reject unexpected flags or positional paths."""
    if len(args) > 4:
        raise CompatError("too many arguments for --hooks")
    root: Path | None = None
    saw_hooks = False
    idx = 0
    total = len(args)
    for _ in range(4):
        if idx >= total:
            break
        tok = args[idx]
        if tok == "--hooks" and not saw_hooks:
            saw_hooks = True
            idx += 1
        elif tok == "--root" and idx + 1 < total:
            root = _set_root_once(root, args[idx + 1])
            idx += 2
        elif tok.startswith("--root="):
            root = _set_root_once(root, tok.partition("=")[2])
            idx += 1
        else:
            raise CompatError(f"bad argument: {tok}")
    resolved_root = DEFAULT_ROOT
    if root is not None:
        resolved_root = root
    return CliConfig(hooks_mode=True, root=resolved_root, paths=())


def _parse_path_args(argv: list[str]) -> tuple[str, ...]:
    """Validate positional file path arguments in non-hooks mode."""
    if argv[0] == "--":
        paths = argv[1:]
    else:
        for arg in argv[: MAX_FILES + 4]:
            if arg.startswith("-"):
                raise CompatError(f"unknown option: {arg}")
        paths = argv
    if not paths:
        raise CompatError("at least one file path is required")
    _check_file_cap(len(paths))
    return tuple(paths)


def parse_cli(argv: list[str]) -> CliConfig:
    """Validate CLI arguments and return the execution configuration."""
    if not argv:
        raise CompatError("usage: bash32_compat.py (--hooks [--root DIR] | PATH...)")
    if len(argv) > MAX_FILES + 4:
        raise CompatError(f"file count exceeds limit {MAX_FILES}")
    if argv[0] != "--" and "--hooks" in argv:
        return _parse_hooks_args(argv)
    return CliConfig(hooks_mode=False, root=DEFAULT_ROOT, paths=_parse_path_args(argv))


def read_utf8_file(target: Path, label: str) -> str:
    """Read a regular UTF-8 text file or raise CompatError."""
    if not target.is_file():
        raise CompatError(f"{label}: missing or non-regular file")
    try:
        return target.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as err:
        raise CompatError(f"{label}: cannot read file: {err}") from err


def split_lines(text: str, label: str) -> list[str]:
    """Split text on LF, CRLF, or CR newlines with an explicit line-count bound."""
    if not text:
        return []
    lines = _NEWLINE_RE.split(text)
    if lines and lines[-1] == "" and text.endswith(("\n", "\r")):
        lines.pop()
    if len(lines) > MAX_FILE_LINES:
        raise CompatError(f"{label}: line count {len(lines)} exceeds limit {MAX_FILE_LINES}")
    return lines


def scan_text(display_path: str, text: str) -> list[Finding]:
    """Scan file text for Bash 4+ constructs, skipping #-comment lines."""
    lines = split_lines(text, display_path)
    findings: list[Finding] = []
    for line_no, line in enumerate(lines[:MAX_FILE_LINES], start=1):
        if line.lstrip().startswith("#"):
            continue
        matches = list(itertools.islice(CONSTRUCT_RE.finditer(line), MAX_MATCHES_PER_LINE + 1))
        if len(matches) > MAX_MATCHES_PER_LINE:
            raise CompatError(
                f"{display_path}:{line_no}: match count exceeds {MAX_MATCHES_PER_LINE}"
            )
        findings.extend(Finding(display_path, line_no, match.group(0)) for match in matches)
    return findings


def _resolve_root(root: Path) -> Path:
    """Resolve and validate the repository root directory."""
    try:
        resolved = root.resolve(strict=True)
    except (OSError, RuntimeError) as err:
        raise CompatError(f"{root}: invalid root directory: {err}") from err
    if not resolved.is_dir():
        raise CompatError(f"{root}: root is not a directory")
    return resolved


def _check_file_cap(count: int) -> None:
    """Fail closed when discovered file count exceeds MAX_FILES."""
    if count > MAX_FILES:
        raise CompatError(f"file count {count} exceeds limit {MAX_FILES}")


def _validate_hook_entry(root_dir: Path, entry: Path) -> str | None:
    """Validate one scripts/hooks/*.sh entry and return its relative POSIX path."""
    if entry.is_symlink() and not entry.exists():
        raise CompatError(f"scripts/hooks/{entry.name}: broken symlink")
    if not entry.is_file():
        return None
    if not entry.resolve().is_relative_to(root_dir):
        raise CompatError(f"scripts/hooks/{entry.name}: escapes root directory")
    return f"scripts/hooks/{entry.name}"


def _collect_hook_dir_scripts(root_dir: Path) -> set[str]:
    """Collect scripts/hooks/*.sh under root_dir, failing closed on broken entries."""
    hooks_dir = root_dir / "scripts" / "hooks"
    if not hooks_dir.exists() and not hooks_dir.is_symlink():
        return set()
    if hooks_dir.is_symlink() or not hooks_dir.is_dir():
        raise CompatError("scripts/hooks: not a regular directory")
    entries = list(itertools.islice(sorted(hooks_dir.glob("*.sh")), MAX_FILES + 1))
    _check_file_cap(len(entries))
    found: set[str] = set()
    for entry in entries[:MAX_FILES]:
        rel = _validate_hook_entry(root_dir, entry)
        if rel is not None:
            found.add(rel)
    return found


def _extract_existing_refs(root_dir: Path, text: str, label: str) -> set[str]:
    """Extract existing in-root scripts/...sh paths matched in text."""
    matches = list(itertools.islice(SCRIPT_REF_RE.finditer(text), MAX_REFS_PER_FILE + 1))
    if len(matches) > MAX_REFS_PER_FILE:
        raise CompatError(f"{label}: script reference count exceeds {MAX_REFS_PER_FILE}")
    found: set[str] = set()
    for match in matches[:MAX_REFS_PER_FILE]:
        norm = posixpath.normpath(match.group(0))
        if norm == ".." or norm.startswith("../"):
            continue
        candidate = root_dir / norm
        try:
            resolved = candidate.resolve()
        except (OSError, RuntimeError) as err:
            raise CompatError(f"{norm}: cannot resolve path: {err}") from err
        if resolved.is_relative_to(root_dir) and candidate.is_file():
            found.add(norm)
    return found


def collect_hook_reachable(root: Path) -> tuple[list[str], dict[str, str]]:
    """Build the hook-reachable script set (at most 10 closure rounds) and cache texts."""
    root_dir = _resolve_root(root)
    lefthook_text = read_utf8_file(root_dir / "lefthook.yml", "lefthook.yml")
    reachable = _collect_hook_dir_scripts(root_dir)
    reachable.update(_extract_existing_refs(root_dir, lefthook_text, "lefthook.yml"))
    _check_file_cap(len(reachable))

    expanded: set[str] = set()
    contents: dict[str, str] = {}
    for _ in range(MAX_CLOSURE_ROUNDS):
        pending = sorted(reachable - expanded)
        if not pending:
            break
        new_refs: set[str] = set()
        for rel in pending[:MAX_FILES]:
            text = read_utf8_file(root_dir / rel, rel)
            contents[rel] = text
            expanded.add(rel)
            new_refs.update(_extract_existing_refs(root_dir, text, rel))
        added = new_refs - reachable
        if not added:
            break
        reachable.update(added)
        _check_file_cap(len(reachable))

    ordered = sorted(reachable)
    for rel in ordered[:MAX_FILES]:
        if rel not in contents:
            contents[rel] = read_utf8_file(root_dir / rel, rel)
    return ordered, contents


def scan_hooks(root: Path) -> list[Finding]:
    """Scan every shell script in the hook-reachable set under root."""
    ordered, contents = collect_hook_reachable(root)
    findings: list[Finding] = []
    for rel in ordered[:MAX_FILES]:
        findings.extend(scan_text(rel, contents[rel]))
    return findings


def scan_paths(paths: tuple[str, ...]) -> list[Finding]:
    """Scan explicitly named file paths in argument order."""
    _check_file_cap(len(paths))
    findings: list[Finding] = []
    for path_str in paths[:MAX_FILES]:
        text = read_utf8_file(Path(path_str), path_str)
        findings.extend(scan_text(path_str, text))
    return findings


def main(argv: list[str] | None = None) -> int:
    """Run Bash 3.2 compatibility checks; return 0 clean, 1 findings, or 3 error."""
    raw_args = sys.argv[1:] if argv is None else argv
    try:
        cfg = parse_cli(raw_args)
        findings = scan_hooks(cfg.root) if cfg.hooks_mode else scan_paths(cfg.paths)
    except CompatError as err:
        print(f"bash32-compat: error: {err}", file=sys.stderr)
        return 3
    for finding in findings[: MAX_FILES * MAX_MATCHES_PER_LINE]:
        print(f"{finding.path}:{finding.line}: {finding.construct}")
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main())
