# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Report shell test statements that run bash, sh or python3 with stdout sent to /dev/null.

Without CLI arguments, scans every regular *_test.sh file at any depth below scripts/ in
sorted order. Covers statements whose ordered descriptor-1 redirects (>, >>, >|, &>, &>>,
>&) end at /dev/null and that run bash, sh or python3 directly, by path basename, through
env (including -S and --split-string), or inside a redirected subshell, { } block, && or
|| chain, loop, if or case whose stdout is not redirected again or piped. Excludes
conditions of if, elif, while and until, negated (!) statements, and the left side of ||
whose right side is a single NAME=$? or NAME="$?" assignment. Shell functions, other
wrapper programs (timeout, xargs), command words taken from a variable, and a call behind
time inside a { } block, as in { time bash a; } >/dev/null, are outside its reach.
"""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any, NamedTuple

from docstring_coverage_policy import ShellParserUnavailable, parse_shell

MAX_AST_NODES = 500_000
INTERPRETERS = frozenset({"bash", "sh", "python3"})
STDOUT_REDIR_OPS = frozenset({">", ">>", ">|", "&>", "&>>", ">&"})
ENV_SHORT_VALUE_CHARS = frozenset({"u", "C", "a"})
ENV_LONG_VALUE_OPTS = frozenset({"--unset", "--chdir", "--argv0"})
FINDING_MESSAGE = "interpreter stdout discarded to /dev/null; use expect_success"


class PolicyError(RuntimeError):
    """Operational, limit, or parse error that fails the policy closed."""


class Finding(NamedTuple):
    """One discarded-stdout finding at a 1-based line in a shell test file."""

    path: str
    line: int


class _Budget:
    """Shared node-visit counter enforcing MAX_AST_NODES per file."""

    def __init__(self, limit: int) -> None:
        """Initialize remaining node budget."""
        self.remaining = limit

    def step(self) -> None:
        """Consume one node step or raise PolicyError when exhausted."""
        if self.remaining <= 0:
            raise PolicyError(f"shell AST exceeds {MAX_AST_NODES} nodes")
        self.remaining -= 1


def _word_value(word: dict[str, Any], budget: _Budget) -> tuple[str, str | None]:
    """Extract (static_prefix, full_static_value_or_None) from a shfmt Word dict."""
    chunks: list[str] = []
    stack = list(reversed(word.get("Parts", ())))
    for _ in range(MAX_AST_NODES + 1):
        if not stack:
            break
        budget.step()
        part = stack.pop()
        kind = part.get("Type")
        if kind in {"Lit", "SglQuoted"}:
            chunks.append(str(part.get("Value", "")))
        elif kind == "DblQuoted":
            stack.extend(reversed(part.get("Parts", ())))
        else:
            return "".join(chunks), None
    text = "".join(chunks)
    return text, text


def _stdout_redirect(
    redirs: list[dict[str, Any]], budget: _Budget
) -> bool | None:
    """Return True if fd 1 ends at /dev/null, False if elsewhere, None if untouched."""
    state: bool | None = None
    for redir in redirs:
        budget.step()
        if redir.get("Op") not in STDOUT_REDIR_OPS:
            continue
        fd_node = redir.get("N")
        if fd_node is not None and fd_node.get("Value") != "1":
            continue
        _prefix, target = _word_value(redir["Word"], budget)
        state = target == "/dev/null"
    return state


def _command_name(exact: str | None) -> str:
    """Return the final path component of a static command word, or empty string."""
    return (exact or "").rsplit("/", 1)[-1]


def _step_env_option(prefix: str, exact: str | None) -> tuple[int, bool]:
    """Return (words_consumed, is_split_string) for one env option argument."""
    if prefix.startswith("--"):
        if exact == "--split-string" or prefix.startswith("--split-string="):
            return 0, True
        return (2 if exact in ENV_LONG_VALUE_OPTS else 1), False
    for pos, ch in enumerate(prefix[1:], start=1):
        if ch == "S":
            return 0, True
        if ch in ENV_SHORT_VALUE_CHARS:
            separate = exact is not None and pos == len(exact) - 1
            return (2 if separate else 1), False
    return 1, False


def _env_runs_interpreter(args: list[dict[str, Any]], budget: _Budget) -> bool:
    """Return whether arguments after env invoke bash, sh, python3, or split-string."""
    idx = 0
    in_opts = True
    for _ in range(len(args)):
        if idx >= len(args):
            break
        prefix, exact = _word_value(args[idx], budget)
        if in_opts and prefix.startswith("-"):
            if exact == "--":
                in_opts = False
                idx += 1
                continue
            step, is_split = _step_env_option(prefix, exact)
            if is_split:
                return True
            idx += step
            continue
        in_opts = False
        if "=" in prefix:
            idx += 1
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


def default_test_files(root: Path) -> list[str]:
    """List sorted regular *_test.sh paths at any depth below root/scripts."""
    return [
        str(path)
        for path in sorted((root / "scripts").rglob("*_test.sh"))
        if path.is_file() and not path.is_symlink()
    ]


def main() -> int:
    """Run the discarded-stdout policy; return 0 clean, 1 findings, or 3 error."""
    paths = sys.argv[1:] or default_test_files(repository_root())
    try:
        findings = check_paths(paths)
    except (PolicyError, ShellParserUnavailable) as err:
        print(f"discarded-stdout-policy: {err}", file=sys.stderr)
        return 3
    for finding in findings:
        print(f"{finding.path}:{finding.line}: {FINDING_MESSAGE}")
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main())
