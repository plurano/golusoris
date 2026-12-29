# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Report shell test statements that discard or obscure bash, sh or python3 stdout.

Without CLI arguments, scans every regular *_test.sh file at any depth below scripts/ in
sorted order. Decides each statement's redirections by a fixed allow-list: <, <<, <<- and
<<< on fd 0, >, >> and >| on fd 2, 2>&1, and 2>&- leave stdout untouched; >, >> and >| on
fd 1 plus unnumbered &>, &>> and >&word to a target that is not /dev/null send stdout to a
file; >&2 and 1>&2 copy fd 2's current target to fd 1 (refused after 2>&-); any /dev/null
output target and every other form, >&- and 1>&- included, are reported on calls
that run bash, sh or python3 directly, by path basename, through env, or inside a
redirected subshell, { } block, && or || chain, loop, if or case whose inner statement
does not send stdout to a file or pipe it. A call through env is accepted only as env,
plain NAME=value words, and a plain command name that is neither an interpreter nor env;
any other env call is reported. Excludes conditions of if, elif, while and until, negated
(!) statements, and the left side of || whose right side is a single NAME=$? or NAME="$?"
assignment. Outside its reach: shell functions, eval, exec, command, coproc, other wrapper
programs, command words from a variable or with a $'...' escape (for calls without env), a
process substitution that drops its input, a target that reaches /dev/null through a
variable or another spelling such as /dev/stderr, a call behind time inside a redirected
construct (block, subshell or if), and a call that copies stdout to fd 2 either inside a
block or subshell whose fd 2 alone goes to /dev/null, or on the left of a pipe inside any
construct whose fd 2 goes to /dev/null, as in { bash a >&2 | cat; } &>/dev/null.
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
UNTOUCHED_INPUT_REDIRS = frozenset(
    (op, fd) for op in ("<", "<<", "<<-", "<<<") for fd in (None, "0")
)
FD_STDOUT = "stdout"
FD_STDERR = "stderr"
FD_FILE = "file"
FD_NULL = "/dev/null"
FD_CLOSED = "closed"
FD1_OUT_REDIRS = frozenset((op, fd) for op in (">", ">>", ">|") for fd in (None, "1"))
FD2_OUT_REDIRS = frozenset((op, "2") for op in (">", ">>", ">|"))
BOTH_OUT_REDIRS = frozenset({("&>", None), ("&>>", None)})
DUP_ACTIONS = {
    ("2", "1"): "copy_fd1",
    ("2", "-"): "close_fd2",
    (None, "2"): "copy_fd2",
    ("1", "2"): "copy_fd2",
}
FD2_STATE_BY_TAG = {
    "fd2_file": FD_FILE,
    "fd2_null": FD_NULL,
    "close_fd2": FD_CLOSED,
}
DUP_FD_RE = re.compile(r"[0-9]+-?")
DBL_QUOTE_ESCAPES = frozenset({"$", "`", '"', "\\"})
PLAIN_WORD_RE = re.compile(r"[A-Za-z0-9_./:,@%+=-]+")
ASSIGN_NAME_RE = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")
DISALLOWED_ENV_COMMANDS = INTERPRETERS | {"env"}
COMPOUND_STMTS_KEY = {
    "Subshell": "Stmts",
    "Block": "Stmts",
    "WhileClause": "Do",
    "ForClause": "Do",
}
FINDING_MESSAGE = "interpreter stdout discarded to /dev/null; use expect_success"
UNSUPPORTED_REDIR_MESSAGE = (
    "unsupported redirection on an interpreter call; use expect_success or a plain form"
)
REFUSED_MESSAGES = frozenset({FINDING_MESSAGE, UNSUPPORTED_REDIR_MESSAGE})
RESULT_BY_FD1: dict[str, str | bool | None] = {
    FD_NULL: FINDING_MESSAGE,
    FD_FILE: False,
    FD_STDOUT: None,
    FD_STDERR: None,
}


class PolicyError(RuntimeError):
    """Operational, limit, or parse error that fails the policy closed."""


class Finding(NamedTuple):
    """One discarded-stdout or unsupported-redirection finding at a 1-based line."""

    path: str
    line: int
    message: str = FINDING_MESSAGE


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
        if in_dbl and nxt not in DBL_QUOTE_ESCAPES:
            out.append("\\")
        out.append(nxt)
        idx += 2
    return "".join(out)


def _word_value(word: dict[str, Any], budget: _Budget) -> tuple[str, str | None]:
    """Extract (static_prefix, full_static_value_or_None) from a shfmt Word dict."""
    chunks: list[str] = []
    stack = [(part, False) for part in reversed(word.get("Parts", ()))]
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
                return "".join([*chunks, raw.partition("\\")[0]]), None
            chunks.append(raw)
        elif kind == "DblQuoted":
            stack.extend((sub, True) for sub in reversed(part.get("Parts", ())))
        else:
            return "".join(chunks), None
    text = "".join(chunks)
    return text, text


def _classify_dup_redir(raw_fd: str | None, target: str | None) -> str:
    """Classify one >& redirection into a state tag or finding message."""
    action = DUP_ACTIONS.get((raw_fd, target))
    if action is not None:
        return action
    if raw_fd is None and target is not None and target != "-" and not DUP_FD_RE.fullmatch(target):
        return FINDING_MESSAGE if target == FD_NULL else "both_file"
    return UNSUPPORTED_REDIR_MESSAGE


def _classify_redir(redir: dict[str, Any], budget: _Budget) -> str:
    """Classify one shfmt Redir node into a state tag or finding message."""
    key = (str(redir.get("Op", "")), redir.get("N", {}).get("Value"))
    if key in UNTOUCHED_INPUT_REDIRS:
        return "untouched"
    _prefix, target = _word_value(redir["Word"], budget)
    if key in FD1_OUT_REDIRS:
        return FINDING_MESSAGE if target == FD_NULL else "fd1_file"
    if key in FD2_OUT_REDIRS:
        return "fd2_null" if target == FD_NULL else "fd2_file"
    if key in BOTH_OUT_REDIRS:
        return FINDING_MESSAGE if target == FD_NULL else "both_file"
    if key[0] == ">&":
        return _classify_dup_redir(key[1], target)
    return UNSUPPORTED_REDIR_MESSAGE


def _stdout_redirect(redirs: list[dict[str, Any]], budget: _Budget) -> str | bool | None:
    """Return a finding message if refused, False if stdout goes to a file, or None."""
    fd1 = FD_STDOUT
    fd2 = FD_STDERR
    for redir in redirs[: MAX_AST_NODES + 1]:
        budget.step()
        tag = _classify_redir(redir, budget)
        if tag in REFUSED_MESSAGES:
            return tag
        # Redirections apply left to right; N>&M copies M's target at that moment.
        if tag == "fd1_file":
            fd1 = FD_FILE
        elif tag == "both_file":
            fd1 = fd2 = FD_FILE
        elif tag in FD2_STATE_BY_TAG:
            fd2 = FD2_STATE_BY_TAG[tag]
        elif tag == "copy_fd1":
            fd2 = fd1
        elif tag == "copy_fd2":
            if fd2 == FD_CLOSED:
                return UNSUPPORTED_REDIR_MESSAGE
            fd1 = fd2
    return RESULT_BY_FD1[fd1]


def _command_name(exact: str | None) -> str:
    """Return the final path component of a static command word, or empty string."""
    return (exact or "").rsplit("/", 1)[-1]


def _env_runs_interpreter(args: list[dict[str, Any]], budget: _Budget) -> bool:
    """Return False only for optional plain NAME=value words and an optional allowed command."""
    for arg in args[: MAX_AST_NODES + 1]:
        budget.step()
        _prefix, exact = _word_value(arg, budget)
        if exact is None or PLAIN_WORD_RE.fullmatch(exact) is None:
            return True
        name, sep, _val = exact.partition("=")
        if sep and ASSIGN_NAME_RE.fullmatch(name) is not None:
            continue
        return (
            bool(sep)
            or exact.startswith("-")
            or _command_name(exact) in DISALLOWED_ENV_COMMANDS
        )
    return False


def _call_runs_interpreter(cmd: dict[str, Any], budget: _Budget) -> bool:
    """Return whether a CallExpr runs bash, sh, python3, or env beyond plain assignments."""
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
    kind = str(cmd.get("Type", ""))
    if kind in COMPOUND_STMTS_KEY:
        _push_inner_stmts(stack, cmd.get(COMPOUND_STMTS_KEY[kind], ()))
    elif kind == "BinaryCmd":
        op = cmd.get("Op")
        stack.append(("stmt", cmd["Y"]))
        if op == "&&" or (op == "||" and not _is_status_assign(cmd["Y"], budget)):
            stack.append(("stmt", cmd["X"]))
    elif kind == "CaseClause":
        for item in reversed(cmd.get("Items", ())):
            _push_inner_stmts(stack, item.get("Stmts", ()))
    elif "Then" in cmd:
        if "Else" in cmd:
            stack.append(("cmd", cmd["Else"]))
        _push_inner_stmts(stack, cmd.get("Then", ()))


def _cmd_runs_interpreter(root_cmd: dict[str, Any], budget: _Budget) -> bool:
    """Return whether root_cmd runs an interpreter or disallowed env call unredirected."""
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
        if not exempt:
            msg = _stdout_redirect(node.get("Redirs", ()), budget)
            if isinstance(msg, str) and _cmd_runs_interpreter(node.get("Cmd", {}), budget):
                findings.append(Finding(path, int(node["Position"]["Line"]), msg))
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
    return [finding for raw_path in paths for finding in check_file(raw_path)]


def repository_root() -> Path:
    """Return the root directory of the repository containing this script."""
    return Path(__file__).resolve().parents[2]


def _raise_walk_error(err: OSError) -> NoReturn:
    """Raise PolicyError when os.walk cannot read a directory under scripts/."""
    target = err.filename or "scripts"
    raise PolicyError(f"unreadable directory {target}: {err}") from err


def _collect_dir_tests(dirpath: str, filenames: list[str], budget: _Budget) -> list[str]:
    """Return regular non-symlink *_test.sh paths in dirpath within budget."""
    base = Path(dirpath)
    matched: list[str] = []
    for name in filenames[: MAX_WALK_ENTRIES + 1]:
        budget.step()
        if not name.endswith("_test.sh"):
            continue
        path = base / name
        try:
            mode = path.lstat().st_mode
        except OSError as err:
            raise PolicyError(f"unreadable test file {path}: {err}") from err
        if stat.S_ISREG(mode):
            matched.append(str(path))
    return matched


def default_test_files(root: Path) -> list[str]:
    """List sorted regular *_test.sh paths at any depth below root/scripts."""
    scripts_dir = root / "scripts"
    try:
        if stat.S_ISLNK(scripts_dir.lstat().st_mode):
            return []
    except FileNotFoundError:
        return []
    except OSError as err:
        _raise_walk_error(err)
    walk_budget = _Budget(MAX_WALK_ENTRIES, f"scripts tree exceeds {MAX_WALK_ENTRIES} entries")
    found: list[str] = []
    walker = os.walk(scripts_dir, onerror=_raise_walk_error, followlinks=False)
    for dirpath, _dirnames, filenames in itertools.islice(walker, MAX_WALK_ENTRIES + 1):
        walk_budget.step()
        found.extend(_collect_dir_tests(dirpath, filenames, walk_budget))
    return sorted(found)


def main() -> int:
    """Run the discarded-stdout policy; return 0 clean, 1 findings, or 3 error."""
    try:
        paths = sys.argv[1:] or default_test_files(repository_root())
        findings = check_paths(paths)
    except (PolicyError, ShellParserUnavailable) as err:
        print(f"discarded-stdout-policy: {err}", file=sys.stderr)
        return 3
    for finding in findings:
        print(f"{finding.path}:{finding.line}: {finding.message}")
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main())
