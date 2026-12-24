#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Require the called workflow identity check in front of every helper checkout in ci-go.yml.

A helper checkout is a checkout step that names a `repository:`. Each job that has one checks the
identity directly after its own checkout, under the condition listed in CONDITIONS, and a helper
checkout may run only when that check runs. The spectral job resolves and checks the identity in
its own step. A job or step form this reader does not know is an error.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

from workflow_aliases import expand_text

PACKAGES = "inputs.system-packages != ''"
CONDITIONS: dict[str, str | None] = {
    "lint": None,
    "gosec": None,
    "vuln": None,
    "apidiff": None,
    "build": f"${{{{ {PACKAGES} }}}}",
    "test": f"${{{{ {PACKAGES} && runner.os == 'Linux' }}}}",
}
VERIFY_STEP = r"""      - name: Verify called workflow identity
        shell: bash
        env:
          WORKFLOW_REPOSITORY: ${{ fromJSON(toJSON(job)).workflow_repository }}
          WORKFLOW_SHA: ${{ fromJSON(toJSON(job)).workflow_sha }}
        run: |
          set -euo pipefail
          # Helper scripts must come from this workflow's revision, not the caller's tree.
          if [[ ! "$WORKFLOW_REPOSITORY" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ || \
            ! "$WORKFLOW_SHA" =~ ^[0-9a-f]{40}$ ]]; then
            echo "::error::called workflow revision identity is unavailable"
            exit 1
          fi""".splitlines()
SPECTRAL_CHECKS = (
    '          if [[ ! "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then',
    '          if [[ ! "$sha" =~ ^[0-9a-f]{40}$ ]]; then',
)
JOBS = re.compile(r"^jobs:\s*(#.*)?$")
JOB = re.compile(r"^  (['\"]?)([A-Za-z0-9_-]+)\1:\s*(#.*)?$")
JOB_KEY = re.compile(r"^    ([A-Za-z-]+):(\s|$)")
STEPS = re.compile(r"^    steps:\s*(#.*)?$")
STEP_KEY = re.compile(r"^      (?:- |  )([A-Za-z-]+):(?:\s+(.*))?$")
USES = re.compile(r"^(?:\./\S+|[\w.-]+/[\w./-]+@\S+)(?:\s+#.*)?$")
REPOSITORY = re.compile(r"\brepository['\"]?\s*:", re.IGNORECASE)
# One side of `&&` in a condition: no function, no negation, no `||`.
CONJUNCT = re.compile(r"[\w.-]+(?: (?:==|!=) '[^'&|]*')?")
IF_PREFIX = "        if: "
JOB_COLUMN = 2
STEP_COLUMN = 8

Step = list[str]


class Jobs:
    """The steps of each job of one expanded workflow, comments between steps dropped."""

    def __init__(self) -> None:
        """Start in front of the jobs section."""
        self.found: dict[str, list[Step]] = {}
        self.steps: list[Step] = []
        self.in_jobs = False
        self.in_steps = False

    def top(self, line: str) -> None:
        """Read one top-level line; only a plain `jobs:` line opens the jobs section."""
        self.in_jobs, self.in_steps = bool(JOBS.match(line)), False
        if not self.in_jobs and re.match(r"['\"]?jobs\b", line):
            raise ValueError(f"jobs form not read: {line}")

    def job(self, line: str) -> None:
        """Start the job that a line at the job column names."""
        match = JOB.match(line)
        if not match or match.group(2) in self.found:
            raise ValueError(f"job form not read: {line.strip()}")
        self.steps = self.found[match.group(2)] = []
        self.in_steps = False

    def job_key(self, line: str) -> None:
        """Read one key of a job."""
        match = JOB_KEY.match(line)
        self.in_steps = bool(STEPS.match(line))
        if not match or (match.group(1) == "steps" and not self.in_steps):
            raise ValueError(f"job key form not read: {line.strip()}")

    def step(self, line: str, indent: int) -> None:
        """Read one line below `steps:`."""
        starts = line.startswith("      - ")
        if indent <= STEP_COLUMN:
            check_step_key(line, starts or bool(self.steps and indent == STEP_COLUMN))
        if starts:
            self.steps.append([])
        self.steps[-1].append(line)

    def read(self, line: str) -> None:
        """Read one line."""
        indent = len(line) - len(line.lstrip(" "))
        if not line.strip():
            return
        if line.lstrip().startswith("#"):
            if self.in_steps and self.steps and indent >= STEP_COLUMN:
                self.steps[-1].append(line)
        elif indent == 0:
            self.top(line)
        elif self.in_jobs and indent < 2 * JOB_COLUMN:
            self.job(line)
        elif self.in_jobs and indent == 2 * JOB_COLUMN:
            self.job_key(line)
        elif self.in_steps:
            self.step(line, indent)


def check_step_key(line: str, placed: bool) -> None:
    """Refuse a step key whose form or place this reader does not know."""
    match = STEP_KEY.match(line)
    if not match or not placed:
        raise ValueError(f"step form not read: {line.strip()}")
    if match.group(1) == "uses" and not USES.match(match.group(2) or ""):
        raise ValueError(f"uses form not read: {line.strip()}")


def jobs(text: str) -> dict[str, list[Step]]:
    """Split expanded workflow text into the steps of each job."""
    reader = Jobs()
    for line in text.splitlines():
        reader.read(line)
    return reader.found


def key_value(step: Step, key: str) -> str | None:
    """Return the text on the line of one step key, None when the step does not have it."""
    found = [match for match in map(STEP_KEY.match, step) if match and match.group(1) == key]
    return (found[0].group(2) or "") if found else None


def is_checkout(step: Step) -> bool:
    """Report whether a step runs actions/checkout."""
    return (key_value(step, "uses") or "").lower().startswith("actions/checkout@")


def is_helper(step: Step) -> bool:
    """Report whether a step checks out a named repository."""
    return is_checkout(step) and any(REPOSITORY.search(line) for line in step)


def condition(step: Step) -> str | None:
    """Return the step's `if:` expression, None when it always runs."""
    return key_value(step, "if")


def conjuncts(expression: str | None) -> set[str] | None:
    """Return the parts a condition joins with `&&`, None when it has any other form."""
    if expression is None:
        return set()
    inner = re.fullmatch(r"\$\{\{ (.*) \}\}", expression)
    parts = (inner.group(1) if inner else expression).split(" && ")
    return set(parts) if all(CONJUNCT.fullmatch(part) for part in parts) else None


def check_helpers(name: str, steps: list[Step], identity: str | None) -> str | None:
    """Return the finding for a helper checkout that can run when the identity check does not."""
    needed = conjuncts(identity)
    for step in filter(is_helper, steps):
        given = conjuncts(condition(step))
        if needed is None or given is None or not needed <= given:
            return f"{name}: helper checkout can run without the identity check: {condition(step)}"
    return None


def check_shared(name: str, steps: list[Step], first_helper: int) -> str | None:
    """Return the finding for a job that uses the shared verify step."""
    found = [i for i, step in enumerate(steps) if step[0] == VERIFY_STEP[0]]
    if len(found) != 1:
        return f"{name}: no identity check step" if not found else f"{name}: identity check twice"
    at = found[0]
    if at > first_helper:
        return f"{name}: identity check must stand before the first helper checkout"
    if at != 1 or not is_checkout(steps[0]):
        return f"{name}: identity check must directly follow the job's checkout"
    if condition(steps[at]) != CONDITIONS[name]:
        return f"{name}: identity check condition is {condition(steps[at])}, want {CONDITIONS[name]}"
    if [line for line in steps[at] if line and not line.startswith(IF_PREFIX)] != VERIFY_STEP:
        return f"{name}: identity check step differs from the pinned step"
    return None


def check_spectral(steps: list[Step], first_helper: int) -> str | None:
    """Return the finding for the job that resolves the identity in its own step."""
    for step in steps[:first_helper]:
        if (
            "        id: workflow-source" in step
            and condition(step) is None
            and key_value(step, "continue-on-error") is None
            and all(check in step for check in SPECTRAL_CHECKS)
            and sum(line == "            exit 1" for line in step) == len(SPECTRAL_CHECKS)
        ):
            return None
    return "spectral: no identity check step in front of the helper checkout"


def findings(text: str) -> list[str]:
    """Return every identity finding of one expanded workflow."""
    out: list[str] = []
    with_helper: set[str] = set()
    for name, steps in jobs(text).items():
        first = next((i for i, step in enumerate(steps) if is_helper(step)), None)
        if first is None:
            continue
        with_helper.add(name)
        if name == "spectral":
            finding = check_spectral(steps, first) or check_helpers(name, steps, None)
        elif name in CONDITIONS:
            finding = check_shared(name, steps, first)
            finding = finding or check_helpers(name, steps, CONDITIONS[name])
        else:
            finding = f"{name}: helper checkout in a job with no identity rule"
        if finding:
            out.append(finding)
    missing = sorted({*CONDITIONS, "spectral"} - with_helper)
    out.extend(f"{name}: expected a helper checkout" for name in missing)
    return out


def main(argv: list[str]) -> int:
    """Check one workflow; exit 1 on a finding, 3 on usage or read error."""
    if len(argv) != 1:
        sys.stderr.write("usage: workflow_identity_policy.py WORKFLOW\n")
        return 3
    try:
        found = findings(expand_text(Path(argv[0])))
    except (OSError, UnicodeDecodeError) as err:
        sys.stderr.write(f"workflow_identity_policy: read: {err}\n")
        return 3
    except ValueError as err:
        sys.stderr.write(f"{argv[0]}: {err}\n")
        return 1
    for finding in found:
        sys.stderr.write(f"{finding}\n")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
