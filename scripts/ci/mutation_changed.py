# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Fail when a mutant of a branch-changed Go line survives the tests, run per Go module."""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess  # Runs only fixed git, go and go-mutesting invocations below. # nosec B404
import sys
import tempfile
import time
from collections.abc import Sequence
from pathlib import Path
from typing import NamedTuple

import docstring_coverage_policy as dcp

POLICY_ROOT = Path(__file__).resolve().parents[2]
MUTESTING_MODULE = "github.com/avito-tech/go-mutesting"
DEFAULT_MAX_MUTANTS = 600
MAX_FILES = 200
MAX_MODULE_DEPTH = 64
MAX_REPORT_ENTRIES = 100_000
EXEC_TIMEOUT_SECONDS = 300
GO_TEST_TIMEOUT_SECONDS = 900
# The CI job allows 45 minutes; the run stops before the job is killed and names the file.
MUTATION_BUDGET_SECONDS = 2400
TOOL_TIMEOUT_SECONDS = 60
# A run from outside the file's module type-checks against the wrong go.mod; go-mutesting
# then counts every mutant as killed, so these lines fail the run instead.
SETUP_FAILURE_RE = re.compile(
    r"\[setup failed\]|could not import |no required module provides package|does not contain package"
)
GENERATED_RE = re.compile(r"^// Code generated .* DO NOT EDIT\.$")
PACKAGE_RE = re.compile(r"^package\s")
ANNOTATION_RE = re.compile(r"^\s*// mutator-disable-(next-line|func|regexp)\b(.*)$")
REASON_RE = re.compile(r"^\s*// mutation-exception: \S")
MUTATOR_NAME_RE = re.compile(r"^(?:\*|[a-z_]+(?:/[a-z_*]+)?)$")


class Finding(NamedTuple):
    """One gate finding, printed as path:line: rule: message."""

    path: str
    line: int
    rule: str
    message: str


class ToolError(RuntimeError):
    """The pinned tool or the repository state cannot support a trustworthy run."""


class FileRun(NamedTuple):
    """go-mutesting result for one file: its report and combined output."""

    report: dict[str, object]
    output: str


class Target(NamedTuple):
    """One changed Go file: repository path, module root, module-relative path, touched lines, text lines."""

    path: str
    module: Path
    rel: str
    touched: set[int]
    lines: list[str]


def _run(argv: Sequence[str], cwd: Path, timeout: int) -> subprocess.CompletedProcess[str]:
    """Run one fixed argv without a shell and capture text output."""
    return subprocess.run(  # noqa: S603 - fixed argv lists only. # nosec B603
        list(argv), cwd=cwd, capture_output=True, text=True, timeout=timeout, check=False
    )


def pinned_version(root: Path = POLICY_ROOT) -> str:
    """Read GO_MUTESTING_VERSION from tools/tool-versions.env."""
    text = (root / "tools" / "tool-versions.env").read_text(encoding="utf-8")
    match = re.search(r"^GO_MUTESTING_VERSION=(\S+)$", text, re.MULTILINE)
    if match is None:
        raise ToolError("mutation: GO_MUTESTING_VERSION missing from tools/tool-versions.env")
    return match.group(1)


def mutesting_binary(version: str) -> str:
    """Return the go-mutesting binary after proving it was built from the pinned version."""
    binary = os.environ.get("GO_MUTESTING_BIN") or shutil.which("go-mutesting")
    go = shutil.which("go")
    if not binary or go is None:
        raise ToolError("mutation: go and go-mutesting are required; run make tools or set GO_MUTESTING_BIN")
    proc = _run([go, "version", "-m", binary], Path.cwd(), TOOL_TIMEOUT_SECONDS)
    want = f"\tmod\t{MUTESTING_MODULE}\t{version}"
    if proc.returncode != 0 or want not in proc.stdout:
        raise ToolError(f"mutation: {binary} is not {MUTESTING_MODULE} {version}")
    return binary


def in_scope(path: str) -> bool:
    """Keep non-test Go sources outside testdata directories."""
    return path.endswith(".go") and not path.endswith("_test.go") and "testdata" not in path.split("/")


def is_generated(lines: list[str]) -> bool:
    """Apply the Go convention: a generated-code marker before the package clause."""
    for line in lines:
        if PACKAGE_RE.match(line):
            return False
        if GENERATED_RE.match(line):
            return True
    return False


def module_root(repo: Path, path: str) -> Path | None:
    """Return the nearest directory holding go.mod that encloses path, or None."""
    directory = (repo / path).parent
    for _ in range(MAX_MODULE_DEPTH):
        if (directory / "go.mod").is_file():
            return directory
        if directory in (repo, directory.parent):
            return None
        directory = directory.parent
    return None


def _annotation_problems(kind: str, rest: str) -> bool:
    """Return whether an annotation carries text go-mutesting would misread as mutator names."""
    if kind == "func":
        return bool(rest)
    if kind == "regexp":
        return False
    return any(not MUTATOR_NAME_RE.match(name.strip()) for name in rest.split(","))


def annotation_findings(target: Target) -> list[Finding]:
    """Require a reason line above each annotation the branch adds and no text after its names."""
    findings: list[Finding] = []
    for number in sorted(n for n in target.touched if 1 <= n <= len(target.lines)):
        match = ANNOTATION_RE.match(target.lines[number - 1])
        if match is None:
            continue
        if _annotation_problems(match.group(1), match.group(2).strip()):
            findings.append(
                Finding(target.path, number, "annotation-trailing-text", "go-mutesting reads each comma-separated word as a mutator name; put the reason on the line above")
            )
        if number < 2 or not REASON_RE.match(target.lines[number - 2]):
            findings.append(
                Finding(target.path, number, "annotation-without-reason", "add a '// mutation-exception: <reason>' line directly above the annotation")
            )
    return findings


def collect_targets(repo: Path, base_sha: str, paths: list[str]) -> tuple[list[Target], list[Finding]]:
    """Resolve each in-scope changed file to its module and branch-touched lines."""
    targets: list[Target] = []
    findings: list[Finding] = []
    for path in [item for item in paths if in_scope(item)][:MAX_FILES]:
        source = repo / path
        if not source.is_file():
            continue
        lines = dcp.lf_lines(source.read_text(encoding="utf-8", errors="replace"))
        if is_generated(lines):
            continue
        module = module_root(repo, path)
        if module is None:
            findings.append(Finding(path, 1, "no-module", "no go.mod encloses this file"))
            continue
        diff = dcp.diff_touched_lines(repo, base_sha, path, "HEAD")
        touched = set(range(1, len(lines) + 1)) if diff is None else diff.lines
        targets.append(Target(path, module, source.relative_to(module).as_posix(), touched, lines))
    return targets, findings


def baseline_red(module: Path, packages: list[str]) -> str | None:
    """Run the module's tests unmutated; return the failure tail, or None when green."""
    proc = _run([shutil.which("go") or "go", "test", "-count=1", *packages], module, GO_TEST_TIMEOUT_SECONDS)
    if proc.returncode == 0:
        return None
    tail = (proc.stdout + proc.stderr).strip().splitlines()[-1:] or ["go test failed"]
    return tail[0]


def run_file(binary: str, target: Target, timeout: int = MUTATION_BUDGET_SECONDS) -> FileRun:
    """Run go-mutesting on one file from its module root and take its report out of the tree."""
    report_path = target.module / "report.json"
    if report_path.exists():
        raise ToolError(f"mutation: {report_path} exists; remove it first")
    proc = _run([binary, f"--exec-timeout={EXEC_TIMEOUT_SECONDS}", target.rel], target.module, timeout)
    if not report_path.is_file():
        raise ToolError(f"mutation: go-mutesting wrote no report for {target.path}: {proc.stderr.strip()[-200:]}")
    with tempfile.TemporaryDirectory(prefix="mutation-report-") as keep:
        moved = Path(keep) / "report.json"
        shutil.move(str(report_path), moved)
        report = json.loads(moved.read_text(encoding="utf-8"))
    if not isinstance(report, dict):
        raise ToolError(f"mutation: report for {target.path} is not a JSON object")
    return FileRun(report, proc.stdout + proc.stderr)


def _count(stats: object, key: str) -> int:
    """Read one integer counter from report stats; a missing or malformed count reads as -1."""
    value = stats.get(key) if isinstance(stats, dict) else None
    return value if type(value) is int else -1


def _escaped_entries(report: dict[str, object]) -> list[tuple[object, str]]:
    """Return (line, mutator name) for each escaped mutant in a report."""
    escaped = report.get("escaped") or []
    pairs: list[tuple[object, str]] = []
    for entry in escaped[:MAX_REPORT_ENTRIES] if isinstance(escaped, list) else []:
        mutator = entry.get("mutator") if isinstance(entry, dict) else None
        mutator = mutator if isinstance(mutator, dict) else {}
        pairs.append((mutator.get("originalStartLine"), str(mutator.get("mutatorName", "?"))))
    return pairs


def verdict(target: Target, run: FileRun) -> tuple[list[Finding], list[str]]:
    """Turn one report into findings on changed lines and notes on unchanged ones."""
    findings: list[Finding] = []
    notes: list[str] = []
    if SETUP_FAILURE_RE.search(run.output):
        findings.append(Finding(target.path, 1, "setup-failed", "mutants did not build; a run outside the module counts them as killed"))
    stats = run.report.get("stats")
    for key, rule in (("errorCount", "mutant-error"), ("timeOutCount", "mutant-timeout")):
        if _count(stats, key) != 0:
            findings.append(Finding(target.path, 1, rule, f"go-mutesting {key} is {_count(stats, key)}, want 0"))
    for line, name in _escaped_entries(run.report):
        if type(line) is not int:
            findings.append(Finding(target.path, 1, "report-malformed", "escaped mutant without a line number"))
        elif line in target.touched:
            findings.append(Finding(target.path, line, "escaped-on-changed-line", f"{name} mutant survives; no test fails when this changed line changes"))
        else:
            notes.append(f"{target.path}:{line}: note: {name} mutant survives on an unchanged line")
    return findings, notes


def _package_arg(target: Target) -> str:
    """Return the go test package argument for the target's directory inside its module."""
    parent = Path(target.rel).parent.as_posix()
    return "." if parent == "." else f"./{parent}"


def baseline_findings(targets: list[Target]) -> list[Finding]:
    """Fail every module whose tests are red before any mutation."""
    findings: list[Finding] = []
    for module in sorted({target.module for target in targets}):
        members = [target for target in targets if target.module == module]
        failure = baseline_red(module, sorted({_package_arg(target) for target in members}))
        if failure is not None:
            findings.append(Finding(members[0].path, 1, "baseline-red", f"go test fails before mutation: {failure}"))
    return findings


def mutate_targets(targets: list[Target], binary: str, max_mutants: int) -> tuple[list[Finding], list[str]]:
    """Run mutants per file, stopping once the cumulative count passes the cap."""
    findings: list[Finding] = []
    notes: list[str] = []
    total = 0
    deadline = time.monotonic() + MUTATION_BUDGET_SECONDS
    for target in targets:
        remaining = int(deadline - time.monotonic())
        try:
            run = run_file(binary, target, max(remaining, 1))
        except subprocess.TimeoutExpired:
            findings.append(Finding(target.path, 1, "budget-exceeded", f"mutation ran past {MUTATION_BUDGET_SECONDS}s; split the change"))
            break
        total += max(_count(run.report.get("stats"), "totalMutantsCount"), 0)
        found, noted = verdict(target, run)
        findings += found
        notes += noted
        if total > max_mutants:
            findings.append(Finding(target.path, 1, "cap-exceeded", f"{total} mutants so far, cap {max_mutants}; split the change"))
            break
    return findings, notes


def check(repo: Path, base_ref: str, max_mutants: int, paths: list[str] | None) -> tuple[list[Finding], list[str]]:
    """Check changed (or the given) Go files of repo against the merge base with base_ref."""
    base_sha = dcp.merge_base_sha(repo, base_ref)
    candidates = paths if paths is not None else dcp.pushed_paths(repo, base_sha, "HEAD")
    targets, findings = collect_targets(repo, base_sha, candidates)
    if not targets:
        return findings, ["mutation: no changed Go source"]
    for target in targets:
        findings += annotation_findings(target)
    binary = mutesting_binary(pinned_version())
    findings += baseline_findings(targets)
    if any(item.rule == "baseline-red" for item in findings):
        return findings, []
    mutated, notes = mutate_targets(targets, binary, max_mutants)
    return findings + mutated, notes


def parse_args(argv: list[str]) -> tuple[str, int, list[str] | None] | None:
    """Parse [--base REF] [--max-mutants N] [PATH ...]; None means a usage error."""
    base = os.environ.get("MUTATION_BASE") or "origin/main"
    cap = DEFAULT_MAX_MUTANTS
    rest = list(argv)
    for _ in range(2):
        if len(rest) >= 2 and rest[0] == "--base":
            base, rest = rest[1], rest[2:]
        elif len(rest) >= 2 and rest[0] == "--max-mutants" and rest[1].isdigit():
            cap, rest = int(rest[1]), rest[2:]
    if any(item.startswith("-") for item in rest):
        return None
    return base, cap, (rest or None)


def run(argv: list[str], repo: Path) -> int:
    """Print findings and notes for repo; exit 0 clean, 1 findings, 2 usage or tool errors."""
    parsed = parse_args(argv)
    if parsed is None:
        print("usage: mutation_changed.py [--base REF] [--max-mutants N] [PATH ...]", file=sys.stderr)
        return 2
    base, cap, paths = parsed
    try:
        findings, notes = check(repo, base, cap, paths)
    except (ToolError, OSError, ValueError, subprocess.SubprocessError) as err:
        print(f"mutation: {err}", file=sys.stderr)
        return 2
    for note in notes:
        print(note)
    for item in findings:
        print(f"{item.path}:{item.line}: {item.rule}: {item.message}")
    return 1 if findings else 0


def main(argv: list[str] | None = None) -> int:
    """Run the gate on this repository."""
    return run(sys.argv[1:] if argv is None else argv, POLICY_ROOT)


if __name__ == "__main__":
    sys.exit(main())
