# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Report shell test statements that run bash, sh or python3 with stdout sent to /dev/null.

Without CLI arguments, scans every regular *_test.sh file at any depth below scripts/ in
sorted order. Covers statements whose ordered redirects and descriptor copies (>, >>, >|,
<>, <, &>, &>>, >&, <&) leave descriptor 1 at /dev/null and that run bash, sh or python3
directly, by path basename, through env (splitting plain static -S and --split-string
values on blanks, and failing closed on dynamic values, \\, quotes, $, # or nested -S), or
inside a redirected subshell, { } block, && or || chain, loop, if or case whose stdout is
not redirected again or piped. Excludes conditions of if, elif, while and until, negated
(!) statements, and the left side of || whose right side is a single NAME=$? or NAME="$?"
assignment. Shell functions, exec, command and coproc in front of the interpreter, other
wrapper programs (timeout, xargs), command words taken from a variable, a command name
after a dynamic env argument, a copy from a descriptor that only a surrounding block sends
to /dev/null, as in { bash a >&2; } 2>/dev/null, and a call behind time inside a { }
block, as in { time bash a; } >/dev/null, are outside its reach.
"""

from __future__ import annotations

import itertools
import os
import re
import stat
import sys
from pathlib import Path
from typing import Any, NamedTuple, NoReturn

from docstring_coverage_policy import ShellParserUnavailable, parse_shell

MAX_AST_NODES = 500_000
MAX_WALK_ENTRIES = 50_000
INTERPRETERS = frozenset({"bash", "sh", "python3"})
INPUT_REDIR_OPS = frozenset({"<", "<>", "<&"})
FILE_REDIR_OPS = frozenset({">", ">>", ">|", "<>", "<"})
BOTH_REDIR_OPS = frozenset({"&>", "&>>"})
DUP_REDIR_OPS = frozenset({">&", "<&"})
REDIR_OPS = FILE_REDIR_OPS | BOTH_REDIR_OPS | DUP_REDIR_OPS
DBL_QUOTE_ESCAPES = frozenset({"$", "`", '"', "\\"})
ENV_SHORT_VALUE_CHARS = frozenset({"u", "C", "a"})
ENV_LONG_VALUE_OPTS = frozenset({"--unset", "--chdir", "--argv0"})
ENV_SPLIT_UNSAFE_CHARS = frozenset({"\\", "'", '"', "$", "#"})
ASCII_BLANKS_RE = re.compile(r"[^ \t\n\r\f\v]+")
FINDING_MESSAGE = "interpreter stdout discarded to /dev/null; use expect_success"


class PolicyError(RuntimeError):
    """Operational, limit, or parse error that fails the policy closed."""


class Finding(NamedTuple):
    """One discarded-stdout finding at a 1-based line in a shell test file."""

    path: str
    line: int


class _Budget:
    """Shared step counter enforcing a fixed upper bound per scan or walk."""

    def __init__(self, limit: int, message: str | None = None) -> None:
        """Initialize remaining step budget and exhaustion message."""
        self.remaining = limit
        self.message = message or f"shell AST exceeds {limit} nodes"

    def step(self) -> None:
        """Consume one step or raise PolicyError when exhausted."""
        if self.remaining <= 0:
            raise PolicyError(self.message)
        self.remaining -= 1


def _unescape_lit(raw: str, in_dbl: bool) -> str:
    """Apply shell backslash quote-removal rules to one shfmt Lit value."""
    if "\\" not in raw:
        return raw
    out: list[str] = []
    idx = 0
    limit = len(raw)
    for _ in range(limit):
        if idx >= limit:
            break
        ch = raw[idx]
        if ch != "\\" or idx + 1 >= limit:
            out.append(ch)
            idx += 1
            continue
        nxt = raw[idx + 1]
        if nxt == "\n":
            idx += 2
        elif not in_dbl or nxt in DBL_QUOTE_ESCAPES:
            out.append(nxt)
            idx += 2
        else:
            out.append("\\")
            out.append(nxt)
            idx += 2
    return "".join(out)


def _word_value(word: dict[str, Any], budget: _Budget) -> tuple[str, str | None]:
    """Extract (static_prefix, full_static_value_or_None) from a shfmt Word dict."""
    chunks: list[str] = []
    stack: list[tuple[dict[str, Any], bool]] = [
        (part, False) for part in reversed(word.get("Parts", ()))
    ]
    for _ in range(MAX_AST_NODES + 1):
        if not stack:
            break
        budget.step()
        part, in_dbl = stack.pop()
        kind = part.get("Type")
        if kind == "Lit":
            chunks.append(_unescape_lit(str(part.get("Value", "")), in_dbl))
        elif kind == "SglQuoted":
            raw = str(part.get("Value", ""))
            if part.get("Dollar") and "\\" in raw:
                chunks.append(raw.partition("\\")[0])
                return "".join(chunks), None
            chunks.append(raw)
        elif kind == "DblQuoted":
            stack.extend((sub, True) for sub in reversed(part.get("Parts", ())))
        else:
            return "".join(chunks), None
    text = "".join(chunks)
    return text, text


def _ascii_fd(text: str) -> int | None:
    """Parse a non-negative ASCII descriptor number, or return None."""
    return int(text) if text.isascii() and text.isdigit() else None


def _dest_for_path(target: str | None) -> str:
    """Return 'null' when target is /dev/null, otherwise 'other'."""
    return "null" if target == "/dev/null" else "other"


def _apply_dup_redir(
    fds: dict[int, int | str],
    op: str,
    explicit_fd: bool,
    dst_fd: int,
    target: str | None,
) -> None:
    """Update descriptor destinations in fds for one >& or <& redirection."""
    if target is None or target == "-":
        fds[dst_fd] = "other"
        return
    move = target.endswith("-")
    src_fd = _ascii_fd(target[:-1] if move else target)
    if src_fd is not None:
        fds[dst_fd] = fds.get(src_fd, src_fd)
        if move and src_fd != dst_fd:
            fds[src_fd] = "other"
        return
    if op == ">&" and not explicit_fd:
        dest = _dest_for_path(target)
        fds[1] = dest
        fds[2] = dest
        return
    fds[dst_fd] = "other"


def _stdout_redirect(
    redirs: list[dict[str, Any]], budget: _Budget
) -> bool | None:
    """Return True if fd 1 ends at /dev/null, False if elsewhere, None if untouched."""
    fds: dict[int, int | str] = {}
    for redir in redirs[: MAX_AST_NODES + 1]:
        budget.step()
        op = str(redir.get("Op", ""))
        if op not in REDIR_OPS:
            continue
        fd_node = redir.get("N")
        dst_fd = 0 if op in INPUT_REDIR_OPS else 1
        if fd_node is not None:
            parsed_fd = _ascii_fd(str(fd_node.get("Value", "")))
            if parsed_fd is None:
                continue
            dst_fd = parsed_fd
        _prefix, target = _word_value(redir["Word"], budget)
        if op in BOTH_REDIR_OPS:
            dest = _dest_for_path(target)
            fds[1] = dest
            fds[2] = dest
        elif op in FILE_REDIR_OPS:
            fds[dst_fd] = _dest_for_path(target)
        else:
            _apply_dup_redir(fds, op, fd_node is not None, dst_fd, target)
    final = fds.get(1, 1)
    if final == 1:
        return None
    return final == "null"


def _command_name(exact: str | None) -> str:
    """Return the final path component of a static command word, or empty string."""
    return (exact or "").rsplit("/", 1)[-1]


def _step_long_env_option(
    prefix: str, exact: str | None
) -> tuple[int, bool, str | None]:
    """Return (extra_words, is_split, inline_split) for a --long env option."""
    if exact == "--split-string":
        return 1, True, None
    if prefix.startswith("--split-string="):
        val = None if exact is None else exact.removeprefix("--split-string=")
        return 0, True, val
    return int(exact in ENV_LONG_VALUE_OPTS), False, None


def _step_env_option(
    prefix: str, exact: str | None
) -> tuple[int, bool, str | None]:
    """Return (extra_words, is_split, inline_split) for one env option word."""
    if prefix.startswith("--"):
        return _step_long_env_option(prefix, exact)
    for pos, ch in enumerate(prefix[1 : MAX_AST_NODES + 1], start=1):
        if ch == "S":
            if exact is None:
                return 0, True, None
            if pos == len(exact) - 1:
                return 1, True, None
            return 0, True, exact[pos + 1 :]
        if ch in ENV_SHORT_VALUE_CHARS:
            separate = exact is not None and pos == len(exact) - 1
            return int(separate), False, None
    return 0, False, None


def _pop_env_word(
    pending: list[tuple[dict[str, Any] | str, bool]], budget: _Budget
) -> tuple[str, str | None, bool]:
    """Pop one pending env token and return (prefix, exact, from_split)."""
    raw, from_split = pending.pop()
    if isinstance(raw, str):
        budget.step()
        return raw, raw, from_split
    prefix, exact = _word_value(raw, budget)
    return prefix, exact, from_split


def _push_split_words(
    pending: list[tuple[dict[str, Any] | str, bool]],
    extra: int,
    inline_split: str | None,
    budget: _Budget,
) -> bool:
    """Expand an env -S string onto pending; return False when fail-closed."""
    split_val = inline_split
    if extra == 1:
        if not pending:
            return False
        _prefix, split_val, _nested = _pop_env_word(pending, budget)
    if split_val is None or any(ch in ENV_SPLIT_UNSAFE_CHARS for ch in split_val):
        return False
    words = ASCII_BLANKS_RE.findall(split_val)
    pending.extend((word, True) for word in reversed(words))
    return True


def _consume_env_option(
    prefix: str,
    exact: str | None,
    from_split: bool,
    pending: list[tuple[dict[str, Any] | str, bool]],
    budget: _Budget,
) -> tuple[bool, bool]:
    """Process one env option; return (still_in_opts, must_report_fail_closed)."""
    if exact in {"--", "-"}:
        return False, False
    extra, is_split, inline_split = _step_env_option(prefix, exact)
    if is_split:
        if from_split:
            return True, True
        ok = _push_split_words(pending, extra, inline_split, budget)
        return True, not ok
    if extra == 1 and pending:
        _pop_env_word(pending, budget)
    return True, False


def _env_runs_interpreter(args: list[dict[str, Any]], budget: _Budget) -> bool:
    """Return whether arguments after env invoke bash, sh, python3, or unsafe -S."""
    pending: list[tuple[dict[str, Any] | str, bool]] = [
        (arg, False) for arg in reversed(args)
    ]
    in_opts = True
    for _ in range(MAX_AST_NODES + 1):
        if not pending:
            break
        prefix, exact, from_split = _pop_env_word(pending, budget)
        if in_opts and prefix.startswith("-"):
            in_opts, report = _consume_env_option(
                prefix, exact, from_split, pending, budget
            )
            if report:
                return True
            continue
        in_opts = False
        if "=" in prefix:
            continue
        return _command_name(exact) in INTERPRETERS
    return False


def _call_runs_interpreter(cmd: dict[str, Any], budget: _Budget) -> bool:
    """Return whether a CallExpr runs bash, sh, python3, or env with one of them."""
    args = cmd.get("Args", ())
    if not args:
        return False
    _prefix, first = _word_value(args[0], budget)
    name = _command_name(first)
    if name in INTERPRETERS:
        return True
    if name == "env":
        return _env_runs_interpreter(args[1:], budget)
    return False


def _is_status_assign(stmt: dict[str, Any], budget: _Budget) -> bool:
    """Return whether stmt is a bare single assignment NAME=$? or NAME=\"$?\"."""
    budget.step()
    cmd = stmt.get("Cmd", {})
    if cmd.get("Args"):
        return False
    assigns = cmd.get("Assigns", ())
    if len(assigns) != 1:
        return False
    parts = assigns[0].get("Value", {}).get("Parts", ())
    if len(parts) == 1 and parts[0].get("Type") == "DblQuoted":
        parts = parts[0].get("Parts", ())
    if len(parts) != 1:
        return False
    part = parts[0]
    return bool(part.get("Short")) and part.get("Param", {}).get("Value") == "?"


def _push_inner_stmts(
    stack: list[tuple[str, dict[str, Any]]], stmts: list[dict[str, Any]]
) -> None:
    """Push inner statements onto the stdout-inheriting command stack."""
    stack.extend(("stmt", stmt) for stmt in reversed(stmts))


def _expand_compound_cmd(
    cmd: dict[str, Any],
    stack: list[tuple[str, dict[str, Any]]],
    budget: _Budget,
) -> None:
    """Push child statements of a compound command that inherit its stdout."""
    kind = cmd.get("Type")
    if kind in {"Subshell", "Block"}:
        _push_inner_stmts(stack, cmd.get("Stmts", ()))
    elif kind == "BinaryCmd":
        op = cmd.get("Op")
        stack.append(("stmt", cmd["Y"]))
        if op == "&&" or (op == "||" and not _is_status_assign(cmd["Y"], budget)):
            stack.append(("stmt", cmd["X"]))
    elif kind in {"WhileClause", "ForClause"}:
        _push_inner_stmts(stack, cmd.get("Do", ()))
    elif kind == "CaseClause":
        for item in reversed(cmd.get("Items", ())):
            _push_inner_stmts(stack, item.get("Stmts", ()))
    elif "Then" in cmd:
        if "Else" in cmd:
            stack.append(("cmd", cmd["Else"]))
        _push_inner_stmts(stack, cmd.get("Then", ()))


def _cmd_runs_interpreter(root_cmd: dict[str, Any], budget: _Budget) -> bool:
    """Return whether root_cmd runs an interpreter without redirecting or piping stdout."""
    stack: list[tuple[str, dict[str, Any]]] = [("cmd", root_cmd)]
    for _ in range(MAX_AST_NODES + 1):
        if not stack:
            break
        budget.step()
        mode, node = stack.pop()
        if mode == "stmt":
            if node.get("Negated"):
                continue
            if _stdout_redirect(node.get("Redirs", ()), budget) is not None:
                continue
            stack.append(("cmd", node.get("Cmd", {})))
        elif node.get("Type") == "CallExpr":
            if _call_runs_interpreter(node, budget):
                return True
        else:
            _expand_compound_cmd(node, stack, budget)
    return False


def _push_ast_children(
    node: dict[str, Any],
    exempt: bool,
    stack: list[tuple[dict[str, Any], bool]],
    budget: _Budget,
) -> None:
    """Push child AST dicts of node onto stack with updated exemption state."""
    saved_or = node.get("Op") == "||" and _is_status_assign(node["Y"], budget)
    for key, val in node.items():
        if key == "Hdoc":
            continue
        child_exempt = exempt or key == "Cond" or saved_or
        if isinstance(val, dict):
            stack.append((val, child_exempt))
        elif isinstance(val, list):
            stack.extend((item, child_exempt) for item in reversed(val))


def scan_tree(path: str, tree: dict[str, Any]) -> list[Finding]:
    """Walk a shfmt JSON AST iteratively and return discarded-stdout findings."""
    budget = _Budget(MAX_AST_NODES)
    findings: list[Finding] = []
    stack: list[tuple[dict[str, Any], bool]] = [(tree, False)]
    for _ in range(MAX_AST_NODES + 1):
        if not stack:
            break
        budget.step()
        node, exempt = stack.pop()
        if node.get("Negated"):
            exempt = True
        if (
            not exempt
            and _stdout_redirect(node.get("Redirs", ()), budget) is True
            and _cmd_runs_interpreter(node.get("Cmd", {}), budget)
        ):
            findings.append(Finding(path, int(node["Position"]["Line"])))
        _push_ast_children(node, exempt, stack, budget)
    findings.sort(key=lambda item: item.line)
    return findings


def check_source(path: str, source: str) -> list[Finding]:
    """Parse bash source text via shfmt and return discarded-stdout findings."""
    parsed = parse_shell(source)
    if parsed.tree is None:
        raise PolicyError(f"{path}:{parsed.line}: {parsed.message}")
    return scan_tree(path, parsed.tree)


def check_file(raw_path: str) -> list[Finding]:
    """Read, parse, and scan one shell test file."""
    try:
        source = Path(raw_path).read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as err:
        raise PolicyError(f"unreadable test file {raw_path}: {err}") from err
    return check_source(raw_path, source)


def check_paths(paths: list[str]) -> list[Finding]:
    """Check every path in paths, failing closed when no files are given."""
    if not paths:
        raise PolicyError("no test files supplied")
    findings: list[Finding] = []
    for raw_path in paths:
        findings.extend(check_file(raw_path))
    return findings


def repository_root() -> Path:
    """Return the root directory of the repository containing this script."""
    return Path(__file__).resolve().parents[2]


def _raise_walk_error(err: OSError) -> NoReturn:
    """Raise PolicyError when os.walk cannot read a directory under scripts/."""
    target = err.filename or "scripts"
    raise PolicyError(f"unreadable directory {target}: {err}") from err


def _collect_dir_tests(
    dirpath: str, filenames: list[str], budget: _Budget
) -> list[str]:
    """Return regular non-symlink *_test.sh paths in dirpath within budget."""
    base = Path(dirpath)
    matched: list[str] = []
    for name in filenames[: MAX_WALK_ENTRIES + 1]:
        budget.step()
        if not name.endswith("_test.sh"):
            continue
        path = base / name
        if path.is_file() and not path.is_symlink():
            matched.append(str(path))
    return matched


def default_test_files(root: Path) -> list[str]:
    """List sorted regular *_test.sh paths at any depth below root/scripts."""
    scripts_dir = root / "scripts"
    try:
        st = scripts_dir.lstat()
    except FileNotFoundError:
        return []
    except OSError as err:
        _raise_walk_error(err)
    if stat.S_ISLNK(st.st_mode):
        return []
    walk_budget = _Budget(
        MAX_WALK_ENTRIES, f"scripts tree exceeds {MAX_WALK_ENTRIES} entries"
    )
    found: list[str] = []
    walker = os.walk(scripts_dir, onerror=_raise_walk_error, followlinks=False)
    for dirpath, _dirnames, filenames in itertools.islice(walker, MAX_WALK_ENTRIES + 1):
        walk_budget.step()
        found.extend(_collect_dir_tests(dirpath, filenames, walk_budget))
    found.sort()
    return found


def main() -> int:
    """Run the discarded-stdout policy; return 0 clean, 1 findings, or 3 error."""
    try:
        paths = sys.argv[1:] or default_test_files(repository_root())
        findings = check_paths(paths)
    except (PolicyError, ShellParserUnavailable) as err:
        print(f"discarded-stdout-policy: {err}", file=sys.stderr)
        return 3
    for finding in findings:
        print(f"{finding.path}:{finding.line}: {FINDING_MESSAGE}")
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main())
