# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Report shell test statements that discard or obscure bash, sh or python3 stdout.

Without CLI arguments, scans every regular *_test.sh file at any depth below scripts/ in
sorted order. Track inherited stdout and stderr through compound commands, pipelines
and time. Apply redirections left to right, so >&2 and 1>&2 copy stderr's current
target. A pipe supplies stdout before redirections and |& copies the resulting stdout
to stderr afterwards. Report calls whose stdout ends at /dev/null, explicit stdout
redirects to /dev/null even if overridden, and unsupported forms including >&- and
copies from closed stderr. Attribute an unredirected call to its enclosing redirect.
A substitution in a redirect, such as in an unquoted here-document, sees only the
redirects before it on that statement. One in an argument or assignment of a simple
command, export and similar builtins included, sees none of that command's redirects.

Allowed forms are <, <<, <<- and <<< on fd 0, >, >> and >| on fd 1 or 2, unnumbered
&>, &>> and >&word, 2>&1, 2>&-, >&2 and 1>&2. Match bash, sh and python3 by path
basename. Treat env as a possible interpreter unless it has only plain NAME=value
assignments and an optional plain command other than an interpreter or env.

Exempt conditions of if, elif, while and until, negated (!) statements and the left
side of || followed by a single NAME=$? or NAME="$?" assignment.
The scan cannot follow shell function calls, eval, exec, command, coproc, other wrapper
programs, command words from a variable or with a $'...' escape (for calls without env), a
process substitution that drops its input, a target that reaches /dev/null through a
variable or another spelling such as /dev/stderr, and output consumed or discarded
by a downstream pipeline command.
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
# shfmt gives export, declare, typeset, local and readonly a node type of their own.
SIMPLE_COMMANDS = frozenset({"CallExpr", "DeclClause"})
INTERPRETERS = frozenset({"bash", "sh", "python3"})
UNTOUCHED_INPUT_REDIRS = frozenset(
    (op, fd) for op in ("<", "<<", "<<-", "<<<") for fd in (None, "0")
)
FD_STDOUT = "stdout"
FD_STDERR = "stderr"
FD_FILE = "file"
FD_PIPE = "pipe"
FD_NULL = "/dev/null"
FD_CLOSED = "closed"
FD_UNKNOWN = "unknown"
FD1_OUT_REDIRS = frozenset((op, fd) for op in (">", ">>", ">|") for fd in (None, "1"))
FD2_OUT_REDIRS = frozenset((op, "2") for op in (">", ">>", ">|"))
BOTH_OUT_REDIRS = frozenset({("&>", None), ("&>>", None)})
DUP_ACTIONS = {
    ("2", "1"): "copy_fd1",
    ("2", "-"): "close_fd2",
    (None, "2"): "copy_fd2",
    ("1", "2"): "copy_fd2",
}
FD1_STATE_BY_TAG = {"fd1_file": FD_FILE, "fd1_null": FD_NULL}
FD2_STATE_BY_TAG = {
    "fd2_file": FD_FILE,
    "fd2_null": FD_NULL,
    "close_fd2": FD_CLOSED,
}
BOTH_STATE_BY_TAG = {"both_file": FD_FILE, "both_null": FD_NULL}
DUP_FD_RE = re.compile(r"[0-9]+-?")
DBL_QUOTE_ESCAPES = frozenset({"$", "`", '"', "\\"})
PLAIN_WORD_RE = re.compile(r"[A-Za-z0-9_./:,@%+=-]+")
ASSIGN_NAME_RE = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")
DISALLOWED_ENV_COMMANDS = INTERPRETERS | {"env"}
FINDING_MESSAGE = "interpreter stdout discarded to /dev/null; use expect_success"
UNSUPPORTED_REDIR_MESSAGE = (
    "unsupported redirection on an interpreter call; use expect_success or a plain form"
)
REFUSALS = {
    "fd1_null": FINDING_MESSAGE,
    "both_null": FINDING_MESSAGE,
    "unsupported": UNSUPPORTED_REDIR_MESSAGE,
}
LOST_TARGETS = {FD_NULL: FINDING_MESSAGE, FD_UNKNOWN: UNSUPPORTED_REDIR_MESSAGE}


class PolicyError(RuntimeError):
    """Operational, limit, or parse error that fails the policy closed."""


class Finding(NamedTuple):
    """One discarded-stdout or unsupported-redirection finding at a 1-based line."""

    path: str
    line: int
    message: str = FINDING_MESSAGE


class _Report(NamedTuple):
    """Identify a redirecting statement even when several share one line."""

    line: int
    offset: int
    message: str


class _Flow(NamedTuple):
    """Carry both targets and the nearest reportable statement down one AST branch."""

    fd1: str = FD_STDOUT
    fd2: str = FD_STDERR
    report: _Report | None = None
    pipe_stderr: bool = False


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
    """Classify one >& redirection into a state tag."""
    action = DUP_ACTIONS.get((raw_fd, target))
    if action is not None:
        return action
    if raw_fd is None and target is not None and target != "-" and not DUP_FD_RE.fullmatch(target):
        return "both_null" if target == FD_NULL else "both_file"
    return "unsupported"


def _classify_redir(redir: dict[str, Any], budget: _Budget) -> str:
    """Classify one shfmt Redir node into a state tag."""
    key = (str(redir.get("Op", "")), redir.get("N", {}).get("Value"))
    if key in UNTOUCHED_INPUT_REDIRS:
        return "untouched"
    _prefix, target = _word_value(redir["Word"], budget)
    if key in FD1_OUT_REDIRS:
        return "fd1_null" if target == FD_NULL else "fd1_file"
    if key in FD2_OUT_REDIRS:
        return "fd2_null" if target == FD_NULL else "fd2_file"
    if key in BOTH_OUT_REDIRS:
        return "both_null" if target == FD_NULL else "both_file"
    if key[0] == ">&":
        return _classify_dup_redir(key[1], target)
    return "unsupported"


def _apply_redirect(tag: str, fd1: str, fd2: str) -> tuple[str, str]:
    """Copy targets at the instant of duplication and fail closed on unknown forms."""
    if tag in FD1_STATE_BY_TAG:
        return FD1_STATE_BY_TAG[tag], fd2
    if tag in FD2_STATE_BY_TAG:
        return fd1, FD2_STATE_BY_TAG[tag]
    if tag in BOTH_STATE_BY_TAG:
        return BOTH_STATE_BY_TAG[tag], BOTH_STATE_BY_TAG[tag]
    if tag == "copy_fd1":
        return fd1, fd1
    if tag == "copy_fd2":
        return fd2, fd2
    if tag == "untouched":
        return fd1, fd2
    return (
        FD_NULL if fd1 == FD_NULL else FD_UNKNOWN,
        FD_NULL if fd2 == FD_NULL else FD_UNKNOWN,
    )


def _stdout_redirect(stmt: dict[str, Any], flow: _Flow, budget: _Budget) -> _Flow:
    """Apply local redirects, retaining explicit refusals while tracking both targets."""
    redirs = stmt.get("Redirs", ())
    # A chained pipeline passes the pending |& copy to its last command.
    if not redirs and (not flow.pipe_stderr or stmt["Cmd"]["Type"] == "BinaryCmd"):
        return flow
    fd1, fd2 = flow.fd1, flow.fd2
    refusal = None
    for redir in redirs[: MAX_AST_NODES + 1]:
        budget.step()
        tag = _classify_redir(redir, budget)
        if tag == "copy_fd2" and fd2 == FD_CLOSED:
            tag = "unsupported"
        refusal = refusal or REFUSALS.get(tag)
        fd1, fd2 = _apply_redirect(tag, fd1, fd2)
    if flow.pipe_stderr:
        fd2 = fd1
    message = refusal or LOST_TARGETS.get(fd1)
    pos = stmt["Position"]
    report = _Report(pos["Line"], pos["Offset"], message) if message else None
    return _Flow(fd1, fd2, report)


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


def _child_flow(node: dict[str, Any], key: str, flow: _Flow) -> _Flow:
    """Connect pipeline inputs and isolate captured output and deferred function bodies."""
    kind = node.get("Type")
    if kind == "BinaryCmd" and key == "X" and node["Op"] in {"|", "|&"}:
        return _Flow(FD_PIPE, flow.fd2, pipe_stderr=node["Op"] == "|&")
    if kind == "CmdSubst" or (kind == "ProcSubst" and node["Op"] == "<("):
        return _Flow(FD_PIPE, flow.fd2)
    if kind == "ProcSubst":
        return flow._replace(pipe_stderr=False)
    if kind in {"FuncDecl", "CoprocClause"}:
        return _Flow()
    return flow


def _push_ast_children(
    node: dict[str, Any],
    exempt: bool,
    flow: _Flow,
    stack: list[tuple[dict[str, Any], bool, _Flow]],
    budget: _Budget,
) -> None:
    """Push child AST dicts with branch-local exemptions and descriptor targets."""
    saved_or = node.get("Op") == "||" and _is_status_assign(node["Y"], budget)
    for key, val in node.items():
        if key == "Redirs":
            continue
        child_exempt = exempt or key == "Cond" or saved_or
        child_flow = _child_flow(node, key, flow)
        if isinstance(val, dict):
            stack.append((val, child_exempt, child_flow))
        elif isinstance(val, list):
            stack.extend((item, child_exempt, child_flow) for item in reversed(val))


def _push_redirects(
    node: dict[str, Any],
    exempt: bool,
    flow: _Flow,
    stack: list[tuple[dict[str, Any], bool, _Flow]],
    budget: _Budget,
) -> None:
    """Push each redirect with the targets left by the redirects before it."""
    redirs = node.get("Redirs", ())
    # The implied 2>&1 of |& runs only after every explicit redirect.
    before = flow._replace(pipe_stderr=False)
    for idx, redir in enumerate(redirs[: MAX_AST_NODES + 1]):
        earlier = {**node, "Redirs": redirs[:idx]}
        stack.append((redir, exempt, _stdout_redirect(earlier, before, budget)))


def scan_tree(path: str, tree: dict[str, Any]) -> list[Finding]:
    """Report each redirecting statement once when an interpreter uses its output."""
    budget = _Budget(MAX_AST_NODES)
    reports: set[_Report] = set()
    stack = [(tree, False, _Flow())]
    for _ in range(MAX_AST_NODES + 1):
        if not stack:
            break
        budget.step()
        node, exempt, flow = stack.pop()
        exempt = exempt or bool(node.get("Negated"))
        _push_redirects(node, exempt, flow, stack, budget)
        cmd = node.get("Cmd")
        if cmd and not exempt:
            redirected = _stdout_redirect(node, flow, budget)
            # Simple command arguments expand before the command's redirects.
            if cmd["Type"] not in SIMPLE_COMMANDS:
                flow = redirected
            elif redirected.report and _call_runs_interpreter(cmd, budget):
                reports.add(redirected.report)
        _push_ast_children(node, exempt, flow, stack, budget)
    return [Finding(path, report.line, report.message) for report in sorted(reports)]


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
