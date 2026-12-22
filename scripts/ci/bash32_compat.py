# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Refuse a named set of Bash 4+ constructs in shell scripts reachable from git hooks.

Every line is scanned raw, including comments and heredoc bodies. Only array
expansions depend on enclosing text. A balanced same-array + guard protects
them until a single quote or physical comment interrupts it. A guard may span
lines only through backslash continuations, not plain newlines. Spans containing
both backticks and backslashes get no guard exemption. A line naming a construct
as plain text carries a trailing "# bash32-compat: allow <reason>" marker.
"""

from __future__ import annotations

import bisect
import itertools
import posixpath
import re
import sys
from collections.abc import Iterator
from pathlib import Path
from typing import NamedTuple

MAX_CLOSURE_ROUNDS = 10
MAX_FILES = 4096
MAX_FILE_LINES = 100_000
MAX_LINE_CHARS = 1_000_000
MAX_MATCHES_PER_LINE = 256
MAX_REFS_PER_FILE = 4096
DEFAULT_ROOT = Path(__file__).resolve().parents[2]

# Why: the lookbehind starts matches only at token starts, so a long non-matching token costs linear time.
SCRIPT_REF_RE = re.compile(r"(?<![A-Za-z0-9_./-])[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.sh")
# A per-line suppression needs a non-empty reason after the marker.
_ALLOW_RE = re.compile(r"#[ \t]*bash32-compat:[ \t]*allow[ \t]+\S")
_DOLLAR_VAR_PREFIX_RE = re.compile(r"^(?:[A-Za-z_][A-Za-z0-9_]*|[0-9])/")
_NEWLINE_RE = re.compile(r"\r\n|\r|\n")

_WORD_CONSTRUCT = r"(?<![A-Za-z0-9_./-])(?:mapfile|readarray|coproc)(?![A-Za-z0-9_./-])"
_DECL_CONSTRUCT = (
    r"(?<![A-Za-z0-9_./-])(?:declare|local|typeset)"
    r"(?:[ \t]+[-+][A-Za-z]+)*[ \t]+-[A-Za-z]*[An][A-Za-z]*(?![A-Za-z0-9_./=-])"
)
# Why: bounded subscript and body spans keep every match start to a fixed cost, so a line scans in linear time.
_PARAM_TARGET = r"(?:[A-Za-z_][A-Za-z0-9_]*(?:\[[^\]\n]{1,256}\])?|[0-9]+|[@*])"
_CASE_CHANGE_CONSTRUCT = rf"\$\{{{_PARAM_TARGET}(?:,,?|\^\^?)[^}}\n]{{0,256}}\}}"
_TRANSFORM_CONSTRUCT = rf"\$\{{{_PARAM_TARGET}@[A-Za-z]\}}"
_AMP_APPEND_CONSTRUCT = r"&>>"
_PIPE_AMP_CONSTRUCT = r"(?<![|\\])\|&(?!&)"
_CASE_TERM_CONSTRUCT = r";;&|;&"
# Why: Bash < 4.4 under set -u aborts on an empty array's ${a[@]} unless a matching guard protects it.
_ARRAY_TARGET = r"(?P<array>[A-Za-z_][A-Za-z0-9_]*)\[[@*]\]"
_EMPTY_ARRAY_CONSTRUCT = rf"\$\{{{_ARRAY_TARGET}\}}"
_EMPTY_ARRAY_RE = re.compile(_EMPTY_ARRAY_CONSTRUCT)
# Why: escape pairs and the PID parameter consume dollars that cannot open guards.
_PARAMETER_RE = re.compile(rf"\\.|\$\$|['\"]|\$\{{(?:{_ARRAY_TARGET}(?P<operator>\+|\}}))?|\}}")
_COMMENT_RE = re.compile(r"(?:^|(?<=[ \t;&|()<>`]))#")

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
            _EMPTY_ARRAY_CONSTRUCT,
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


def _ends_in_continuation(line: str) -> bool:
    """Report whether a physical line ends in an odd run of backslashes (a line continuation)."""
    stripped = line.rstrip("\\")
    return (len(line) - len(stripped)) % 2 == 1


class _Parameter:
    """An open parameter expansion: its guard array, if any, and its own double-quote state."""

    __slots__ = ("array", "quoted")

    def __init__(self, array: str | None) -> None:
        self.array = array
        self.quoted = False


def _track_delimiter(delimiter: str, stack: list[_Parameter], active: dict[str, int]) -> None:
    """Toggle the innermost quote or pop its brace without reviving an invalidated guard."""
    if not stack:
        return
    if delimiter == '"':
        stack[-1].quoted = not stack[-1].quoted
    elif not stack[-1].quoted:
        closed = stack.pop().array
        if closed is not None and active.get(closed):
            active[closed] -= 1


def _parameter_tokens(text: str, start: int, end: int) -> Iterator[re.Match[str]]:
    """Yield guard tokens only where a single pass can account for escapes."""
    # Why: backquote substitution can remove an escape before the inner shell parses a dollar.
    if text.find("`", start, end) >= 0 and text.find("\\", start, end) >= 0:
        return
    yield from _PARAMETER_RE.finditer(text, start, end)


def _guarded_in_span(text: str, start: int, end: int) -> set[int]:
    """Find protected expansion offsets in a bounded span of the joined line."""
    stack: list[_Parameter] = []
    active: dict[str, int] = {}
    guarded: set[int] = set()
    for token in _parameter_tokens(text, start, end):
        name = token["array"]
        if token[0].endswith("'"):
            # Why: even a backslash can be literal inside single quotes, so keep only brace ownership.
            active.clear()
        elif token[0] in ('"', "}"):
            _track_delimiter(token[0], stack, active)
        elif token["operator"] == "}":
            if active.get(name, 0):
                guarded.add(token.start())
        elif token[0].startswith("${"):
            # Why: every nested parameter owns a closing brace, even when it guards no array.
            stack.append(_Parameter(name))
            if name is not None:
                active[name] = active.get(name, 0) + 1
    # Why: an unfinished parameter leaves the extent of its guard uncertain.
    return set() if stack else guarded


def _guarded_offsets(logical: str, physical: list[tuple[int, str]], starts: list[int]) -> set[int]:
    """Split guard tracking at physical comments without changing other joined matches."""
    if "+" not in logical or "${" not in logical:
        return set()
    guarded: set[int] = set()
    start = 0
    for index, (_, text) in enumerate(physical):
        if comment := _COMMENT_RE.search(text):
            # Why: Bash ignores a backslash in a comment, so the next physical line starts fresh.
            guarded.update(_guarded_in_span(logical, start, starts[index] + comment.start()))
            start = starts[index + 1] if index + 1 < len(physical) else len(logical)
    guarded.update(_guarded_in_span(logical, start, len(logical)))
    return guarded


def _constructs(text: str) -> Iterator[re.Match[str]]:
    """Include nested array expansions in source order without rescanning overlapping spans."""
    for match in CONSTRUCT_RE.finditer(text):
        yield match
        # Why: a case conversion can consume the closing brace of an inner array expansion.
        if match["array"] is None and match[0].startswith("${"):
            yield from _EMPTY_ARRAY_RE.finditer(text, match.start() + 2, match.end())


def _matches(
    display_path: str, text: str, first_line: int, guarded: set[int], offset: int = 0
) -> list[re.Match[str]]:
    """Return construct matches in text, failing closed past MAX_MATCHES_PER_LINE."""
    candidates = (match for match in _constructs(text) if offset + match.start() not in guarded)
    matches = list(itertools.islice(candidates, MAX_MATCHES_PER_LINE + 1))
    if len(matches) > MAX_MATCHES_PER_LINE:
        raise CompatError(f"{display_path}:{first_line}: match count exceeds {MAX_MATCHES_PER_LINE}")
    return matches


def _join_continued(display_path: str, physical: list[tuple[int, str]]) -> tuple[str, list[int]]:
    """Join continued physical lines as Bash does; return the text and each line's start offset."""
    starts: list[int] = []
    parts: list[str] = []
    offset = 0
    for index, (_line_no, text) in enumerate(physical):
        starts.append(offset)
        # Bash removes each backslash-newline pair when it joins continued lines.
        part = text[:-1] if index < len(physical) - 1 else text
        parts.append(part)
        offset += len(part)
    if offset > MAX_LINE_CHARS:
        raise CompatError(f"{display_path}:{physical[0][0]}: joined line length exceeds limit {MAX_LINE_CHARS}")
    return "".join(parts), starts


def _scan_logical_line(display_path: str, physical: list[tuple[int, str]]) -> list[Finding]:
    """Match constructs in the joined logical line and in each physical line; findings name physical lines."""
    allowed = {line_no for line_no, text in physical if _ALLOW_RE.search(text)}
    logical, starts = _join_continued(display_path, physical)
    guarded = _guarded_offsets(logical, physical, starts)
    found: dict[tuple[int, str], None] = {}
    for match in _matches(display_path, logical, physical[0][0], guarded):
        found[(physical[max(bisect.bisect_right(starts, match.start()) - 1, 0)][0], match.group(0))] = None
    if len(physical) > 1:
        # Why: a comment line ending in a backslash is not continued by Bash, so each physical line is scanned too.
        for index, (line_no, text) in enumerate(physical):
            for match in _matches(display_path, text, line_no, guarded, starts[index]):
                found.setdefault((line_no, match.group(0)), None)
    return [Finding(display_path, line_no, construct) for line_no, construct in found if line_no not in allowed]


def scan_text(display_path: str, text: str) -> list[Finding]:
    """Scan every raw logical line (backslash continuations joined); a heredoc body line may start with #."""
    findings: list[Finding] = []
    physical: list[tuple[int, str]] = []
    for line_no, line in enumerate(split_lines(text, display_path)[:MAX_FILE_LINES], start=1):
        if len(line) > MAX_LINE_CHARS:
            raise CompatError(f"{display_path}:{line_no}: line length exceeds limit {MAX_LINE_CHARS}")
        physical.append((line_no, line))
        if _ends_in_continuation(line):
            continue
        findings.extend(_scan_logical_line(display_path, physical))
        physical = []
    if physical:
        findings.extend(_scan_logical_line(display_path, physical))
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


def _normalize_ref_token(text: str, match: re.Match[str]) -> str:
    """Strip a leading '$VAR/' shell parameter prefix and leading slashes from a match."""
    raw = match.group(0)
    start = match.start()
    if start > 0 and text[start - 1] == "$" and (start < 2 or text[start - 2] != "\\"):
        raw = _DOLLAR_VAR_PREFIX_RE.sub("/", raw, count=1)
    return raw.lstrip("/")


def _resolve_in_root(root_dir: Path, candidate_rel: str) -> str | None:
    """Normalize a relative POSIX path and return it if it is a regular file inside root_dir."""
    norm = posixpath.normpath(candidate_rel)
    if norm in ("", ".", "..") or norm.startswith(("../", "/")):
        return None
    candidate = root_dir / norm
    try:
        resolved = candidate.resolve()
    except (OSError, RuntimeError) as err:
        raise CompatError(f"{norm}: cannot resolve path: {err}") from err
    if resolved.is_relative_to(root_dir) and candidate.is_file():
        return norm
    return None


def _extract_existing_refs(root_dir: Path, text: str, label: str) -> set[str]:
    """Extract existing in-root .sh paths resolved from root_dir and label's directory."""
    matches = list(itertools.islice(SCRIPT_REF_RE.finditer(text), MAX_REFS_PER_FILE + 1))
    if len(matches) > MAX_REFS_PER_FILE:
        raise CompatError(f"{label}: script reference count exceeds {MAX_REFS_PER_FILE}")
    ref_dir = posixpath.dirname(label)
    found: set[str] = set()
    for match in matches[:MAX_REFS_PER_FILE]:
        token = _normalize_ref_token(text, match)
        if not token:
            continue
        root_hit = _resolve_in_root(root_dir, token)
        if root_hit is not None:
            found.add(root_hit)
        if ref_dir:
            rel_hit = _resolve_in_root(root_dir, posixpath.join(ref_dir, token))
            if rel_hit is not None:
                found.add(rel_hit)
    return found


def collect_hook_reachable(root: Path) -> tuple[list[str], dict[str, str]]:
    """Build the hook-reachable script set and cache texts; fail closed past 10 closure rounds."""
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

    if reachable - expanded:
        # Why: a partial closure would report unscanned dependencies as compatible.
        raise CompatError(f"hook closure exceeds {MAX_CLOSURE_ROUNDS} rounds")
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
