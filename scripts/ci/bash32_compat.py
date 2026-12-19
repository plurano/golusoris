# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Refuse Bash 4+ constructs in shell scripts reachable from git hooks."""

from __future__ import annotations

import bisect
import itertools
import posixpath
import re
import sys
from pathlib import Path
from typing import NamedTuple

MAX_CLOSURE_ROUNDS = 10
MAX_FILES = 4096
MAX_FILE_LINES = 100_000
MAX_LINE_CHARS = 1_000_000
MAX_QUOTE_DEPTH = 1024
MAX_MATCHES_PER_LINE = 256
MAX_REFS_PER_FILE = 4096
DEFAULT_ROOT = Path(__file__).resolve().parents[2]

# Why: the lookbehind starts matches only at token starts, so a long non-matching token costs linear time.
SCRIPT_REF_RE = re.compile(r"(?<![A-Za-z0-9_./-])[A-Za-z0-9_./-]*[A-Za-z0-9_-]\.sh")
# A heredoc opener (not a <<< here-string): optional "-", optional quote, delimiter word.
_HEREDOC_RE = re.compile(r"(?<!<)<<(?!<)(-?)[ \t]*(['\"]?)([A-Za-z_][A-Za-z0-9_]*)\2")
_DOLLAR_VAR_PREFIX_RE = re.compile(r"^(?:[A-Za-z_][A-Za-z0-9_]*|[0-9])/")
_NEWLINE_RE = re.compile(r"\r\n|\r|\n")
_CODE_CONTEXTS = frozenset({"code", "cmd", "paren"})
_WORD_BREAK_CHARS = frozenset({";", "|", "&", "("})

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


class _LineLexer:
    """Strip single-quoted/ANSI-C literals and comments across one logical line."""

    def __init__(self) -> None:
        """Initialize unquoted code state for one logical shell line."""
        self.stack: list[str] = ["code"]
        self.escaped = False
        self.saw_dollar = False
        self.word_start = True
        self.out: list[str] = []
        self.char_count = 0
        self.line_starts: list[int] = []
        self.line_numbers: list[int] = []
        self.out_len = 0

    def _emit(self, text: str) -> None:
        """Append sanitized text and keep its running length for line mapping."""
        self.out.append(text)
        self.out_len += len(text)

    def _push(self, context: str, label: str, line_no: int) -> None:
        """Push one nested quote or subshell context within MAX_QUOTE_DEPTH."""
        if len(self.stack) >= MAX_QUOTE_DEPTH:
            raise CompatError(f"{label}:{line_no}: quote nesting exceeds {MAX_QUOTE_DEPTH}")
        self.stack.append(context)

    def _step_dollar_code(self, ch: str, label: str, line_no: int) -> None:
        """Handle the character immediately following an unquoted '$'."""
        self.saw_dollar = False
        if ch == "'":
            self._push("ansi", label, line_no)
            self._emit("'")
            self.word_start = False
        elif ch == "(":
            self._push("cmd", label, line_no)
            self._emit("(")
            self.word_start = True
        elif ch == '"':
            self._push("double", label, line_no)
            self._emit('"')
            self.word_start = False
        else:
            self._emit(ch)
            self.word_start = ch.isspace() or ch in _WORD_BREAK_CHARS

    def _step_plain_code(self, ch: str, label: str, line_no: int) -> None:
        """Handle one unescaped character in unquoted shell code."""
        if ch == "'":
            self._push("single", label, line_no)
            self.word_start = False
        elif ch == '"':
            self._push("double", label, line_no)
            self.word_start = False
        elif ch == "$":
            self.saw_dollar = True
            self.word_start = False
        elif ch == "(":
            self._push("paren", label, line_no)
            self.word_start = True
        elif ch == ")":
            if self.stack[-1] in ("cmd", "paren"):
                self.stack.pop()
            self.word_start = False
        else:
            self.word_start = ch.isspace() or ch in _WORD_BREAK_CHARS
        self._emit(ch)

    def _step_code(self, ch: str, label: str, line_no: int) -> bool:
        """Advance unquoted code by one character; return True if a comment begins."""
        if self.escaped:
            self.escaped = False
            self.saw_dollar = False
            self.word_start = False
            self._emit("\\" + ch)
            return False
        if ch == "\\":
            self.escaped = True
            return False
        if ch == "#" and self.word_start:
            return True
        if self.saw_dollar:
            self._step_dollar_code(ch, label, line_no)
            return False
        self._step_plain_code(ch, label, line_no)
        return False

    def _step_double(self, ch: str, label: str, line_no: int) -> None:
        """Advance double-quoted state, preserving expansions and command substitutions."""
        if self.escaped:
            self.escaped = False
            self.saw_dollar = False
            self._emit("\\" + ch)
            return
        if ch == "\\":
            self.escaped = True
            return
        if self.saw_dollar:
            self.saw_dollar = False
            if ch == "(":
                self._push("cmd", label, line_no)
                self.word_start = True
                self._emit("(")
                return
            if ch == '"':
                self.stack.pop()
                self.word_start = False
            self._emit(ch)
            return
        if ch == '"':
            self.stack.pop()
            self.word_start = False
        elif ch == "$":
            self.saw_dollar = True
        self._emit(ch)

    def _step_literal_quote(self, ch: str, top: str) -> None:
        """Drop literal characters inside single-quoted or $'...' strings."""
        if top == "ansi":
            if self.escaped:
                self.escaped = False
                return
            if ch == "\\":
                self.escaped = True
                return
        if ch == "'":
            self.stack.pop()
            self.word_start = False
            self._emit("'")

    def feed_physical_line(self, raw_line: str, label: str, line_no: int) -> bool:
        """Lex one physical line; return True when it ends in an unquoted continuation '\\'."""
        self.char_count += len(raw_line)
        self.line_starts.append(self.out_len)
        self.line_numbers.append(line_no)
        if self.char_count > MAX_LINE_CHARS:
            raise CompatError(f"{label}:{line_no}: line length exceeds limit {MAX_LINE_CHARS}")
        for ch in raw_line[:MAX_LINE_CHARS]:
            top = self.stack[-1]
            if top in _CODE_CONTEXTS:
                if self._step_code(ch, label, line_no):
                    break
            elif top == "double":
                self._step_double(ch, label, line_no)
            else:
                self._step_literal_quote(ch, top)
        if self.escaped and self.stack[-1] != "ansi":
            self.escaped = False
            return True
        if len(self.stack) > 1:
            # An open quote or substitution continues on the next physical line.
            if self.stack[-1] in _CODE_CONTEXTS or self.stack[-1] == "double":
                self._emit("\n")
            self.word_start = True
            return True
        return False

    def line_of(self, offset: int) -> int:
        """Map an offset in the sanitized logical line to the physical line it came from."""
        return self.line_numbers[max(bisect.bisect_right(self.line_starts, offset) - 1, 0)]

    def finish(self) -> str:
        """Return sanitized logical-line code ready for construct matching."""
        return "".join(self.out)


def _scan_logical_line(display_path: str, lexer: _LineLexer) -> list[Finding]:
    """Match Bash 4+ constructs in one sanitized logical line, each at its physical line."""
    logical_code = lexer.finish()
    line_no = lexer.line_numbers[0] if lexer.line_numbers else 0
    if not logical_code.strip():
        return []
    matches = list(
        itertools.islice(CONSTRUCT_RE.finditer(logical_code), MAX_MATCHES_PER_LINE + 1)
    )
    if len(matches) > MAX_MATCHES_PER_LINE:
        raise CompatError(
            f"{display_path}:{line_no}: match count exceeds {MAX_MATCHES_PER_LINE}"
        )
    return [Finding(display_path, lexer.line_of(match.start()), match.group(0)) for match in matches]


def _heredoc_ends(raw_logical: str) -> list[tuple[str, bool]]:
    """Return (delimiter, strip_tabs) for each heredoc opened on one logical line, in order."""
    return [(m.group(3), m.group(1) == "-") for m in _HEREDOC_RE.finditer(raw_logical)]


def _scan_heredoc_bodies(
    display_path: str, lines: list[str], index: int, ends: list[tuple[str, bool]]
) -> tuple[list[Finding], int]:
    """Scan heredoc body lines one physical line at a time; return findings and the next index."""
    findings: list[Finding] = []
    for delimiter, strip_tabs in ends:
        while index < len(lines):
            body = lines[index]
            index += 1
            if (body.lstrip("\t") if strip_tabs else body) == delimiter:
                break
            lexer = _LineLexer()
            lexer.feed_physical_line(body, display_path, index)
            findings.extend(_scan_logical_line(display_path, lexer))
    return findings, index


def _scan_each_line(display_path: str, lines: list[str]) -> list[Finding]:
    """Scan every physical line with a fresh lexer, so no quote state carries over."""
    findings: list[Finding] = []
    for line_no, raw_line in enumerate(lines, start=1):
        lexer = _LineLexer()
        lexer.feed_physical_line(raw_line, display_path, line_no)
        findings.extend(_scan_logical_line(display_path, lexer))
    return findings


def scan_text(display_path: str, text: str) -> list[Finding]:
    """Scan file text for Bash 4+ constructs; an unclosed quote at the end falls back to per-line scanning."""
    lines = split_lines(text, display_path)[:MAX_FILE_LINES]
    findings, balanced = _scan_logical_lines(display_path, lines)
    if balanced:
        return findings
    # Why: a quote the lexer misread would otherwise hide the rest of the file.
    merged = set(findings) | set(_scan_each_line(display_path, lines))
    return sorted(merged, key=lambda finding: (finding.line, finding.construct))


def _scan_logical_lines(display_path: str, lines: list[str]) -> tuple[list[Finding], bool]:
    """Scan logical lines with quote state carried across them; report whether every quote closed."""
    findings: list[Finding] = []
    lexer = _LineLexer()
    raw: list[str] = []
    index = 0
    while index < len(lines):
        raw.append(lines[index])
        index += 1
        if lexer.feed_physical_line(lines[index - 1], display_path, index):
            continue
        findings.extend(_scan_logical_line(display_path, lexer))
        body_findings, index = _scan_heredoc_bodies(
            display_path, lines, index, _heredoc_ends("\n".join(raw))
        )
        findings.extend(body_findings)
        lexer = _LineLexer()
        raw = []
    if raw:
        findings.extend(_scan_logical_line(display_path, lexer))
        return findings, False
    return findings, True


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
