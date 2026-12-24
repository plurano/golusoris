#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Require the called workflow identity check in front of every helper checkout in ci-go.yml.

A helper checkout is a checkout step that names a `repository:`. Each job that has one checks the
identity directly after its own checkout, under the condition listed in CONDITIONS. The spectral
job resolves and checks the identity in its own step.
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
JOB = re.compile(r"^  ([\w-]+):\s*$")
IF_PREFIX = "        if: "

Step = list[str]


def jobs(text: str) -> dict[str, list[Step]]:
    """Split expanded workflow text into the steps of each job, comments between steps dropped."""
    found: dict[str, list[Step]] = {}
    name, in_jobs, in_steps = "", False, False
    for line in text.splitlines():
        match = JOB.match(line)
        if line == "jobs:":
            in_jobs = True
        elif in_jobs and match:
            name, in_steps = match.group(1), False
            found[name] = []
        elif name and line == "    steps:":
            in_steps = True
        elif in_steps and line.startswith("      - "):
            found[name].append([line])
        elif in_steps and found[name] and line.startswith("        "):
            found[name][-1].append(line)
    return found


def is_checkout(step: Step) -> bool:
    """Report whether a step runs actions/checkout."""
    return any("uses: actions/checkout@" in line for line in step)


def is_helper(step: Step) -> bool:
    """Report whether a step checks out a named repository."""
    return is_checkout(step) and any(line.startswith("          repository: ") for line in step)


def condition(step: Step) -> str | None:
    """Return the step's `if:` expression, None when it always runs."""
    found = [line.removeprefix(IF_PREFIX) for line in step if line.startswith(IF_PREFIX)]
    return found[0] if found else None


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
            finding = check_spectral(steps, first)
        elif name in CONDITIONS:
            finding = check_shared(name, steps, first)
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
        text = expand_text(Path(argv[0]))
    except (OSError, UnicodeDecodeError) as err:
        sys.stderr.write(f"workflow_identity_policy: read: {err}\n")
        return 3
    except ValueError as err:
        sys.stderr.write(f"{argv[0]}: {err}\n")
        return 1
    found = findings(text)
    for finding in found:
        sys.stderr.write(f"{finding}\n")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
