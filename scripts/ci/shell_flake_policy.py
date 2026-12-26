# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Enforce shell hygiene against SIGPIPE on early-exit readers and bare module downloads."""

from __future__ import annotations

import json
import re
import subprocess  # Runs only fixed git commands without a shell. # nosec B404
import sys
from fnmatch import fnmatch
from pathlib import Path
from typing import NamedTuple, TextIO

BARE_DOWNLOAD_RE = re.compile(
    r"(?:^|[;&|({]|(?:\$\()|\b(?:then|do|run:))\s*"
    r"((?:[A-Za-z_][A-Za-z0-9_]*=[^\s;&|()]+\s+)*)"
    r"(?:(\$\(GO\)\s+install)|(go\s+(?:install|get|mod\s+download))|(setup-envtest\s+use))\b"
)

SCOPE_PATTERNS = (
    ".github/**/*.yml",
    ".github/**/*.yaml",
    ".gitea/**/*.yml",
    ".gitea/**/*.yaml",
    "scripts/**/*.sh",
    "tools/*.sh",
    ".claude/hooks/*.sh",
)

EXCLUDED_EXACT = {
    ".config/lefthook/engine.sh",
    "tools/.pre-commit-config.yaml",
}

YAML_BLOCK_SCALAR_RE = re.compile(
    r"^\s*(?:-\s+)?(?:[a-zA-Z0-9_-]+:\s*)?(?:&[^\s\[\]{},]+\s+)?[|>][-+0-9]*\s*$"
)
MAX_SCAN_FILES = 20000
MAX_LISTED_PATHS = 1_000_000  # Scalar bound on one raw git listing before scope filtering.
MAX_FILE_LINES = 10000
MAX_PUSH_REFS = 4096  # Matches merge-comments.sh max_refs.
# Finding rules indicating the scan itself failed and must exit with code 3.
OPERATIONAL_RULES = frozenset({"git-error", "pre-push-input", "read-error"})
OID_RE = re.compile(r"[0-9a-fA-F]{40}|[0-9a-fA-F]{64}")
# Git and lefthook give "/" paths; only Windows argv may carry "\" separators.
WINDOWS_PATHS = sys.platform == "win32"


class Finding(NamedTuple):
    """Represent one policy finding."""

    path: str
    line: int
    rule: str
    message: str


def parse_praetor_files(text: str) -> set[str]:
    """Extract praetor-managed paths from renovate.json packageRules JSON."""
    try:
        data = json.loads(text)
    except json.JSONDecodeError:
        return set()
    praetor_paths: set[str] = set()
    for rule in data.get("packageRules", [])[:64]:
        if rule.get("description", "").startswith("praetor-managed files"):
            for name in rule.get("matchFileNames", [])[:256]:
                praetor_paths.add(str(name))
    return praetor_paths


def get_praetor_files(repo_root: Path) -> set[str]:
    """Read praetor-managed files from worktree renovate.json packageRules."""
    renovate_path = repo_root / "renovate.json"
    if not renovate_path.is_file():
        return set()
    try:
        text = renovate_path.read_text(encoding="utf-8")
    except OSError:
        return set()
    return parse_praetor_files(text)


def policy_path(path_str: str) -> str:
    """Normalize path separators for policy matching when WINDOWS_PATHS is set."""
    return path_str.replace("\\", "/") if WINDOWS_PATHS else path_str


def get_committed_praetor_files(repo_root: Path, rev: str = "HEAD") -> set[str]:
    """Read praetor-managed files from the given commit renovate.json packageRules."""
    try:
        out = subprocess.check_output(  # noqa: S603 - fixed git command without shell. # nosec B603
            ["git", "-C", str(repo_root), "show", f"{rev}:renovate.json"],  # noqa: S607 - git executable on runner PATH. # nosec B607
            text=True,
            encoding="utf-8",
            errors="replace",
            stderr=subprocess.DEVNULL,
            timeout=60,
        )
    except (subprocess.SubprocessError, OSError):
        return set()
    return parse_praetor_files(out)


def is_in_repo_scope(path_str: str, praetor_files: set[str]) -> bool:
    """Check if a file path belongs to the general lint scope."""
    normalized = policy_path(path_str)
    if normalized in praetor_files or normalized in EXCLUDED_EXACT:
        return False
    return any(fnmatch(normalized, pat) for pat in SCOPE_PATTERNS)


def is_in_download_scope(path_str: str, praetor_files: set[str]) -> bool:
    """Check if a file path belongs to the bare module download check."""
    normalized = policy_path(path_str)
    if normalized == "Makefile":
        return True
    if normalized.endswith(("_test.sh", "_test.py")) or "-test.py" in normalized:
        return False
    if normalized == "scripts/ci/retry.sh":
        return False
    return is_in_repo_scope(normalized, praetor_files)


class QuoteState:
    """Track shell quote and context stack across characters."""

    def __init__(self, max_depth: int = 10000) -> None:
        self.stack: list[str] = ["code"]
        self.escaped = False
        self.saw_dollar = False
        self.word_start = True
        self.max_depth = max_depth

    def is_active(self) -> bool:
        """Check whether current position is outside quotes and unescaped."""
        return self.stack[-1] in ("code", "cmd", "paren") and not self.escaped

    def _push(self, context: str) -> None:
        """Push a new context onto stack if within bounds."""
        if len(self.stack) < self.max_depth:
            self.stack.append(context)

    def _consume_escape(self, char: str) -> bool:
        """Consume escaped characters without changing the surrounding quote context."""
        if self.escaped:
            self.escaped = False
            return True
        if char == "\\":
            self.escaped = True
            self.saw_dollar = False
            return True
        return False

    def _step_code(self, char: str) -> None:
        """Handle unquoted shell code, subshell parens, and command substitution."""
        if self._consume_escape(char):
            return
        if self.saw_dollar:
            self.saw_dollar = False
            if char == "(":
                self._push("cmd")
                return
            if char == "'":
                self._push("ansi")
                return
        self._step_code_tokens(char)

    def _step_code_tokens(self, char: str) -> None:
        """Handle syntax tokens in code context outside escapes and dollar sequences."""
        if char == "'":
            self._push("single")
        elif char == '"':
            self._push("double")
        elif char == "$":
            self.saw_dollar = True
        elif char == "(":
            self._push("paren")
        elif char == ")" and self.stack[-1] in ("cmd", "paren"):
            self.stack.pop()

    def _step_double(self, char: str) -> None:
        """Handle double-quote context tracking escapes, closing quote, and command substitution."""
        if self._consume_escape(char):
            return
        if self.saw_dollar:
            self.saw_dollar = False
            if char == "(":
                self._push("cmd")
                return
        if char == '"':
            self.stack.pop()
        elif char == "$":
            self.saw_dollar = True

    def _step_single(self, char: str) -> None:
        """Handle single-quote context where only unescaped quote exits."""
        if char == "'":
            self.stack.pop()

    def _step_ansi(self, char: str) -> None:
        """Handle ANSI-C quote context where backslash escapes next char."""
        if self.escaped:
            self.escaped = False
            return
        if char == "\\":
            self.escaped = True
        elif char == "'":
            self.stack.pop()

    def step(self, char: str) -> None:
        """Advance scanner state by one character."""
        was_escaped = self.escaped
        top = self.stack[-1]
        if top in ("code", "cmd", "paren"):
            self._step_code(char)
        elif top == "double":
            self._step_double(char)
        elif top == "single":
            self._step_single(char)
        elif top == "ansi":
            self._step_ansi(char)
        self.word_start = char.isspace() and not was_escaped and top in ("code", "cmd", "paren")


def strip_comment(line: str) -> str:
    """Strip shell comment outside quotes."""
    out: list[str] = []
    state = QuoteState(max_depth=max(1, len(line)))
    for char in line:
        if state.is_active() and char == "#" and state.word_start:
            break
        state.step(char)
        out.append(char)
    return "".join(out).rstrip()


def split_pipeline_stages(line: str) -> list[str]:
    """Split line on unquoted pipe operators outside logical OR."""
    stages: list[str] = []
    curr: list[str] = []
    state = QuoteState(max_depth=max(1, len(line)))
    idx = 0
    total = len(line)
    while idx < total:
        char = line[idx]
        if state.is_active() and char == "|":
            if idx + 1 < total and line[idx + 1] == "|":
                curr.append("||")
                state.step("|")
                state.step("|")
                idx += 2
                continue
            stages.append("".join(curr))
            curr = []
            state.step("|")
            if idx + 1 < total and line[idx + 1] == "&":
                state.step("&")
                idx += 2
            else:
                idx += 1
            continue
        state.step(char)
        curr.append(char)
        idx += 1
    stages.append("".join(curr))
    return stages


def has_early_exit_grep_flag(rest: str) -> bool:
    """Check whether grep arguments contain early-exit options."""
    if re.search(r"(?:^|[\s&])1?>>?\s*/dev/null", rest):
        return True
    long_flags = ("--quiet", "--silent", "--files-with-matches")
    for tok in rest.split():
        if tok in long_flags or tok.startswith("--max-count"):
            return True
        if tok.startswith("-") and not tok.startswith("--"):
            if any(c in "qmlL" for c in tok.lstrip("-")):
                return True
        elif not tok.startswith("-"):
            break
    return False


def is_early_exit_reader(stage: str) -> bool:
    """Detect if a pipeline stage is an early-exit reader."""
    cleaned = stage.strip()
    match = re.match(
        r"^(?:if\s+|while\s+|until\s+|!\s+|\{\s*|\(\s*)*(?:[A-Za-z_][A-Za-z0-9_]*=[^\s;&|()]+\s+)*([a-zA-Z0-9_.-]+)\b(.*)$",
        cleaned,
        re.DOTALL,
    )
    if not match:
        return False
    cmd, rest = match.group(1), match.group(2)
    if cmd == "head":
        return True
    if cmd == "grep":
        return has_early_exit_grep_flag(rest)
    return False


def join_continuations(raw_lines: list[str]) -> list[tuple[int, str]]:
    """Join line continuations ending in backslash or pipe."""
    joined: list[tuple[int, str]] = []
    idx = 0
    total = min(len(raw_lines), MAX_FILE_LINES)
    while idx < total:
        start_line = idx + 1
        current = raw_lines[idx].rstrip("\r\n")
        idx += 1
        while idx < total:
            stripped = strip_comment(current).rstrip()
            if YAML_BLOCK_SCALAR_RE.match(stripped):
                break
            if stripped.endswith("\\") or stripped.endswith(("|", "|&")):
                if stripped.endswith("\\"):
                    stripped = stripped[:-1].rstrip()
                next_part = raw_lines[idx].rstrip("\r\n").lstrip()
                current = f"{stripped} {next_part}"
                idx += 1
            else:
                break
        joined.append((start_line, current))
    return joined


def check_early_exit_reader(path: str, raw_lines: list[str]) -> list[Finding]:
    """Flag pipes whose reader can exit early causing SIGPIPE."""
    findings: list[Finding] = []
    for lno, text in join_continuations(raw_lines):
        stripped = strip_comment(text)
        stages = split_pipeline_stages(stripped)
        if len(stages) <= 1:
            continue
        for stage in stages[1:]:
            if is_early_exit_reader(stage):
                findings.append(
                    Finding(
                        path,
                        lno,
                        "early-exit-reader",
                        f"pipe reader can exit before reading all input: {stage.strip()}",
                    )
                )
                break
    return findings


def check_bare_module_download(path: str, raw_lines: list[str]) -> list[Finding]:
    """Flag bare go install/get/mod download and setup-envtest use commands missing retry.sh."""
    findings: list[Finding] = []
    for lno, line in enumerate(raw_lines[:MAX_FILE_LINES], 1):
        stripped = strip_comment(line)
        match = BARE_DOWNLOAD_RE.search(stripped)
        if not match:
            continue
        cmd_text = match.group(0).strip()
        findings.append(
            Finding(
                path,
                lno,
                "bare-module-download",
                f"bare module download not wrapped with retry.sh: {cmd_text}",
            )
        )
    return findings


def scan_lines(path_str: str, raw_lines: list[str], check_download: bool) -> list[Finding]:
    """Apply scan limits and content rules to already-read file lines."""
    findings: list[Finding] = []
    if len(raw_lines) > MAX_FILE_LINES:
        findings.append(
            Finding(
                path_str,
                MAX_FILE_LINES,
                "scan-limit",
                f"file line count exceeds scan limit {MAX_FILE_LINES}: {len(raw_lines)}",
            )
        )
    findings.extend(check_early_exit_reader(path_str, raw_lines))
    if check_download:
        findings.extend(check_bare_module_download(path_str, raw_lines))
    return findings


def scan_file(
    path_str: str, check_download: bool, root: Path | None = None
) -> list[Finding]:
    """Run applicable rules on one file path."""
    target = root / path_str if root is not None else Path(path_str)
    if not target.is_file():
        return []
    try:
        raw_lines = target.read_text(encoding="utf-8", errors="ignore").splitlines()
    except OSError as err:
        return [Finding(path_str, 0, "read-error", f"cannot read file: {err}")]
    return scan_lines(path_str, raw_lines, check_download)


def split_nul_paths(raw: bytes) -> list[str]:
    """Decode NUL-separated git path bytes; text mode would rewrite embedded carriage returns."""
    return [entry.decode("utf-8", "surrogateescape") for entry in raw.split(b"\0") if entry]


def list_git_paths(repo_root: Path, argv: list[str]) -> tuple[list[str], list[Finding]]:
    """List paths from a fixed git file-listing command with a raw listing bound."""
    try:
        res = subprocess.check_output(  # noqa: S603 - fixed git command without shell. # nosec B603
            ["git", "-C", str(repo_root), argv[0], "-z", *argv[1:]],  # noqa: S607 - git executable on runner PATH. # nosec B607
            timeout=60,
        )
    except (subprocess.SubprocessError, OSError) as err:
        return [], [Finding(".", 0, "git-error", f"git {argv[0]} failed: {err}")]
    paths = split_nul_paths(res)
    findings: list[Finding] = []
    if len(paths) > MAX_LISTED_PATHS:
        findings.append(
            Finding(
                ".",
                0,
                "scan-limit",
                f"git {argv[0]} listing exceeds scan limit {MAX_LISTED_PATHS}: {len(paths)}",
            )
        )
    return paths[:MAX_LISTED_PATHS], findings


def collect_git_files(repo_root: Path, argv: list[str]) -> tuple[list[str], list[Finding]]:
    """Run a fixed git file-listing command and return paths with scan-limit findings."""
    all_files, findings = list_git_paths(repo_root, argv)
    if len(all_files) > MAX_SCAN_FILES:
        findings.append(
            Finding(
                ".",
                0,
                "scan-limit",
                f"tracked file count exceeds scan limit {MAX_SCAN_FILES}: {len(all_files)}",
            )
        )
    return all_files[:MAX_SCAN_FILES], findings


def collect_repo_files(repo_root: Path) -> tuple[list[str], list[Finding]]:
    """Collect tracked files via git ls-files."""
    return collect_git_files(repo_root, ["ls-files"])


def scan_arguments(args: list[str]) -> list[Finding]:
    """Scan explicitly provided file paths."""
    findings: list[Finding] = []
    for arg in args:
        norm = policy_path(arg)
        dl_scope = (
            not norm.endswith(("_test.sh", "_test.py"))
            and "-test.py" not in norm
            and norm != "scripts/ci/retry.sh"
        )
        findings.extend(scan_file(arg, dl_scope))
    return findings


def select_repository_files(
    repo_root: Path, praetor: set[str]
) -> tuple[list[str], list[Finding]]:
    """Return in-scope tracked paths and any collection findings."""
    files, findings = collect_repo_files(repo_root)
    kept = [
        rel
        for rel in files
        if is_in_repo_scope(rel, praetor) or is_in_download_scope(rel, praetor)
    ]
    return kept, findings


def scan_selected(
    repo_root: Path, selected: list[str], praetor: set[str]
) -> list[Finding]:
    """Scan a bounded list of in-scope relative paths."""
    findings: list[Finding] = []
    for rel in selected[:MAX_SCAN_FILES]:
        dl_ok = is_in_download_scope(rel, praetor)
        findings.extend(scan_file(rel, dl_ok, repo_root))
    return findings


def scan_repository(repo_root: Path, praetor_files: set[str]) -> list[Finding]:
    """Scan all in-scope repository files."""
    files, findings = select_repository_files(repo_root, praetor_files)
    findings.extend(scan_selected(repo_root, files, praetor_files))
    return findings


def git_output(repo_root: Path, args: list[str]) -> bytes:
    """Run a fixed git command and return raw stdout bytes."""
    return subprocess.check_output(  # noqa: S603 - fixed git command without shell. # nosec B603
        ["git", "-C", str(repo_root), *args],  # noqa: S607 - git executable on runner PATH. # nosec B607
        stderr=subprocess.PIPE,
        timeout=60,
    )


def parse_push_line(line: str) -> str:
    """Parse one pre-push stdin line and return the local oid, or empty for ref deletion."""
    fields = line.split()
    if len(fields) != 4:
        msg = f"malformed pre-push line (expected 4 fields, got {len(fields)})"
        raise ValueError(msg)
    local_oid = fields[1]
    if not OID_RE.fullmatch(local_oid):
        raise ValueError(f"invalid local oid: {local_oid}")
    if all(ch == "0" for ch in local_oid):
        return ""
    return local_oid.lower()


def read_push_oids(stream: TextIO) -> list[str]:
    """Read pre-push ref oids from stdin, deduplicated in first-seen order; every line read counts toward MAX_PUSH_REFS."""
    oids: list[str] = []
    seen: set[str] = set()
    lines_read = 0
    for _ in range(MAX_PUSH_REFS + 1):
        line = stream.readline()
        if line == "":
            break
        lines_read += 1
        if lines_read > MAX_PUSH_REFS:
            raise ValueError(f"pre-push ref count exceeds {MAX_PUSH_REFS}")
        stripped = line.strip()
        if not stripped:
            continue
        oid = parse_push_line(stripped)
        if not oid or oid in seen:
            continue
        seen.add(oid)
        oids.append(oid)
    return oids


def push_base(repo_root: Path, oid: str) -> str:
    """Return merge-base between origin/main and the pushed commit."""
    return git_output(repo_root, ["merge-base", "origin/main", oid]).decode("ascii").strip()


def origin_main_present(repo_root: Path) -> bool:
    """Return whether origin/main resolves to a commit."""
    try:
        git_output(repo_root, ["rev-parse", "--verify", "--quiet", "origin/main^{commit}"])
    except subprocess.CalledProcessError as err:
        if err.returncode == 1:
            return False
        raise
    return True


def parse_batch_blob(stdout: bytes, rel: str) -> bytes:
    """Extract blob bytes from git cat-file --batch --follow-symlinks -Z output."""
    raw_header, sep, rest = stdout.partition(b"\0")
    fields = raw_header.split()
    if sep and len(fields) == 3 and fields[1] == b"blob" and fields[2].isdigit():
        size = int(fields[2])
        if len(rest) >= size:
            return rest[:size]
    header = raw_header.decode("utf-8", errors="replace")[:200]
    raise ValueError(f"unsupported blob target for {rel}: {header}")


def read_blob_lines(repo_root: Path, oid: str, rel: str) -> list[str]:
    """Read one committed file at a commit, following in-tree symlinks, as UTF-8 lines."""
    proc = subprocess.run(  # noqa: S603 - fixed git command without shell. # nosec B603
        ["git", "-C", str(repo_root), "cat-file", "--batch", "--follow-symlinks", "-Z"],  # noqa: S607 - git executable on runner PATH. # nosec B607
        input=f"{oid}:{rel}\0".encode("utf-8", "surrogateescape"),
        capture_output=True,
        timeout=60,
        check=True,
    )
    content = parse_batch_blob(proc.stdout, rel)
    return content.decode("utf-8", "ignore").splitlines()


def filter_in_scope(
    paths: list[str], praetor: set[str], *, bound: int | None = None
) -> list[str]:
    """Keep paths that fall in reader or download scan scope."""
    limit = MAX_SCAN_FILES if bound is None else bound
    selected: list[str] = []
    for rel in paths[:limit]:
        in_reader = is_in_repo_scope(rel, praetor)
        in_dl = is_in_download_scope(rel, praetor)
        if in_reader or in_dl:
            selected.append(rel)
    return selected


def scan_pushed_ref(repo_root: Path, oid: str) -> list[Finding]:
    """Scan in-scope files changed between origin/main merge-base and one pushed oid."""
    base = push_base(repo_root, oid)
    argv = [
        "diff",
        "--name-only",
        "--no-renames",
        "--no-relative",
        "--diff-filter=d",
        base,
        oid,
        "--",
    ]
    paths, findings = list_git_paths(repo_root, argv)
    praetor = get_committed_praetor_files(repo_root, oid)
    selected = filter_in_scope(paths, praetor, bound=MAX_LISTED_PATHS)
    if len(selected) > MAX_SCAN_FILES:
        msg = f"pushed in-scope file count exceeds scan limit {MAX_SCAN_FILES}: {len(selected)}"
        findings.append(Finding(".", 0, "scan-limit", msg))
    for rel in selected[:MAX_SCAN_FILES]:
        try:
            lines = read_blob_lines(repo_root, oid, rel)
        except (subprocess.SubprocessError, OSError, ValueError) as err:
            blob = f"cannot read {oid[:12]}:{rel}: {err}"
            findings.append(Finding(rel, 0, "read-error", blob))
            continue
        dl_ok = is_in_download_scope(rel, praetor)
        findings.extend(scan_lines(rel, lines, dl_ok))
    return findings


def scan_pre_push(repo_root: Path, stream: TextIO) -> list[Finding]:
    """Scan every pushed ref from pre-push stdin against origin/main."""
    try:
        if not origin_main_present(repo_root):
            print("shell-flake-policy: origin/main not found, skipping", file=sys.stderr)
            return []
    except (subprocess.SubprocessError, OSError) as err:
        return [Finding(".", 0, "git-error", f"git failed for pushed ref: {err}")]
    try:
        oids = read_push_oids(stream)
    except ValueError as err:
        return [Finding(".", 0, "pre-push-input", str(err))]
    if not oids:
        print("shell-flake-policy: no pushed refs, skipping", file=sys.stderr)
        return []
    findings: list[Finding] = []
    for oid in oids:
        try:
            findings.extend(scan_pushed_ref(repo_root, oid))
        except (subprocess.SubprocessError, OSError) as err:
            msg = f"git failed for pushed ref {oid[:12]}: {err}"
            findings.append(Finding(".", 0, "git-error", msg))
    return findings


def exit_code_for(findings: list[Finding]) -> int:
    """Return 3 on operational errors, 1 on policy violations, or 0 when clean."""
    if not findings:
        return 0
    if any(f.rule in OPERATIONAL_RULES for f in findings):
        return 3
    return 1


def main() -> int:
    """Run flake policy checks and return 0 ok, 1 policy finding, or 3 error."""
    repo_root = Path(__file__).resolve().parent.parent.parent
    argv = sys.argv[1:]
    if argv and argv[0].startswith("--"):
        if argv[0] == "--pre-push":
            if len(argv) != 1:
                print("shell-flake-policy: --pre-push takes no arguments", file=sys.stderr)
                return 3
            findings = scan_pre_push(repo_root, sys.stdin)
        else:
            print(f"shell-flake-policy: unknown option {argv[0]}", file=sys.stderr)
            return 3
    elif argv:
        findings = scan_arguments(argv)
    else:
        findings = scan_repository(repo_root, get_praetor_files(repo_root))

    findings.sort(key=lambda f: (f.path, f.line))
    for f in findings:
        print(f"{f.path}:{f.line}: {f.rule}: {f.message}")

    return exit_code_for(findings)


if __name__ == "__main__":
    sys.exit(main())
