# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Fail closed when a workflow job can pull from Docker Hub before the Docker Hub mirror step.

docs/principles.md states the order; this check keeps that line true for every workflow.
"""

from __future__ import annotations

import json
import re
import subprocess  # Raised by the shared workflow parser only. # nosec B404
import sys
from pathlib import Path
from typing import NamedTuple

import composite_expand
import workflow_actor_policy

MIRROR = "plurano/horistes/actions/docker-hub-mirror"
CHECKOUT = "actions/checkout"
# Actions that pull images from Docker Hub when they run (binfmt, BuildKit, build bases).
PULLING_ACTIONS = frozenset(
    {
        "docker/setup-qemu-action",
        "docker/setup-buildx-action",
        "docker/build-push-action",
    }
)
# Allow-list of steps that may run before the mirror: none of them starts a container.
USES_BEFORE_MIRROR = frozenset(
    {
        CHECKOUT,
        "./.github/actions/setup-go",
        "./.github/actions/stop-on-draft",
        "plurano/golusoris/.github/actions/stop-on-draft",
        "astral-sh/setup-uv",
    }
)
RUN_NAMES_BEFORE_MIRROR = frozenset(
    {
        "Compute image repository",
        "Decide the CI scope gate",
        "Install pinned Helm renderer",
        "Read release tool pins",
    }
)
# Docker CLI commands in a run step that pull from or build on Docker Hub images.
DOCKER_CLI = re.compile(r"\bdocker\s+(?:pull|build|run|create|buildx|compose)\b")
MAX_WORKFLOWS = 500
MAX_STEPS = 1000


class Step(NamedTuple):
    """One workflow step: its action without the ref, its name, and its run script ("" for none)."""

    uses: str
    name: str
    run: str


class Finding(NamedTuple):
    """One rule violation in one job of one workflow file."""

    rule: str
    where: str
    message: str


def repository_root() -> Path:
    """The repository holding this script."""
    return Path(__file__).resolve().parents[2]


def step_value(steps: dict[int, dict[str, str]], path: list[str], text: str) -> None:
    """Record one step scalar from a parser path jobs/<job>/steps/#<index>/<key>."""
    index = int(path[3][1:])
    if index >= MAX_STEPS:
        raise ValueError(f"more than {MAX_STEPS} steps in job {path[1]}")
    steps.setdefault(index, {})[path[4]] = text


def workflow_shape(scalars: list[dict]) -> tuple[set[str], dict[str, list[Step]]]:
    """The workflow's trigger names and each job's ordered steps, from the parser's scalars."""
    events: set[str] = set()
    raw: dict[str, dict[int, dict[str, str]]] = {}
    for scalar in scalars:
        path, text = scalar["path"], scalar["text"]
        if path[:1] == ["on"] and len(path) > 1 and not path[1].startswith("#"):
            events.add(path[1])
        elif path[:1] == ["on"] and len(path) <= 2 and not scalar["key"]:
            events.add(text)
        elif (
            len(path) == 5
            and path[0] == "jobs"
            and path[2] == "steps"
            and not scalar["key"]
        ):
            step_value(raw.setdefault(path[1], {}), path, text)
    jobs = {
        job: [
            Step(
                values.get("uses", "").split("@", 1)[0],
                values.get("name", ""),
                values.get("run", ""),
            )
            for _, values in sorted(steps.items())
        ]
        for job, steps in raw.items()
    }
    return events, jobs


def allowed_before_mirror(step: Step) -> bool:
    """Whether a step is on the allow-list of steps that may run before the mirror."""
    if step.uses:
        return step.uses in USES_BEFORE_MIRROR
    return bool(step.run) and step.name in RUN_NAMES_BEFORE_MIRROR


def pulls(step: Step) -> str:
    """What in the step pulls Docker Hub images: a pulling action, a docker CLI call, or ""."""
    if step.uses in PULLING_ACTIONS:
        return step.uses
    match = DOCKER_CLI.search(step.run)
    if match:
        return f"run step {step.name or 'without a name'} (`{match.group(0)}`)"
    return ""


def job_findings(where: str, steps: list[Step], reusable_only: bool) -> list[Finding]:
    """Check one job: pulls after the mirror, checkout before it, only allowed steps before it."""
    mirrors = [index for index, step in enumerate(steps) if step.uses == MIRROR]
    first = mirrors[0] if mirrors else len(steps)
    findings = []
    where_mirror = "before the Docker Hub mirror" if mirrors else "in a job without it"
    for step in steps[:first]:
        pulled = pulls(step)
        if pulled and not reusable_only:
            findings.append(
                Finding("pull-before-mirror", where, f"{pulled} runs {where_mirror}")
            )
    if not mirrors:
        return findings
    before = steps[:first]
    if not any(step.uses == CHECKOUT for step in before):
        findings.append(
            Finding("mirror-before-checkout", where, "no checkout before the mirror")
        )
    for step in before:
        if not allowed_before_mirror(step) and not pulls(step):
            label = step.uses or step.name or "an unnamed run step"
            findings.append(
                Finding("step-before-mirror", where, f"{label} runs before the mirror")
            )
    return findings


def parse_workflow(path: Path) -> dict:
    """Decode one workflow with the shared pinned parser; a parser failure is a ValueError."""
    try:
        text = path.read_text(encoding="utf-8")
        if "./.github/actions/publish-tiny-image" in text:
            text = composite_expand.expand_workflow(path)
        document = workflow_actor_policy._parse_document(text)
    except (OSError, subprocess.SubprocessError, json.JSONDecodeError) as exc:
        raise ValueError(f"cannot parse: {exc}") from exc
    if document.get("error"):
        raise ValueError(f"cannot parse: {document['error']}")
    return document


def check_workflow(path: Path, name: str) -> list[Finding]:
    """All findings of one workflow file; a file the parser refuses is one finding."""
    try:
        document = parse_workflow(path)
    except ValueError as exc:
        return [Finding("parse-error", name, str(exc))]
    events, jobs = workflow_shape(document.get("scalars") or [])
    # A reusable-only workflow checks out its caller's repository, which lacks the mirror composite (docs/principles.md).
    reusable_only = events == {"workflow_call"}
    findings = []
    for job, steps in jobs.items():
        findings += job_findings(f"{name}:{job}", steps, reusable_only)
    return findings


def check_root(root: Path) -> tuple[int, list[Finding]]:
    """Check every workflow under root; (workflow count, findings)."""
    directory = root / ".github" / "workflows"
    if not directory.is_dir():
        return 0, [Finding("no-workflows", str(directory), "no workflow directory")]
    files = sorted([*directory.glob("*.yml"), *directory.glob("*.yaml")])
    if not files:
        return 0, [Finding("no-workflows", str(directory), "no .yml or .yaml workflow")]
    if len(files) > MAX_WORKFLOWS:
        return len(files), [
            Finding("too-many", str(directory), f"over {MAX_WORKFLOWS} files")
        ]
    findings = []
    for path in files:
        findings += check_workflow(path, path.name)
    return len(files), findings


def parse_args(argv: list[str]) -> Path | None:
    """The root to check: --root DIR, or this repository with no arguments; None on misuse."""
    if not argv:
        return repository_root()
    if len(argv) == 2 and argv[0] == "--root":
        return Path(argv[1])
    return None


def main(argv: list[str] | None = None) -> int:
    """Print each finding and exit 1, or print a summary and exit 0; 2 on usage errors."""
    root = parse_args(sys.argv[1:] if argv is None else argv)
    if root is None:
        print("usage: docker_mirror_order.py [--root DIR]", file=sys.stderr)
        return 2
    count, findings = check_root(root)
    for finding in findings:
        print(
            f"docker-mirror-order: {finding.rule}: {finding.where}: {finding.message}"
        )
    if findings:
        return 1
    print(
        f"docker-mirror-order: {count} workflows, no Docker Hub pull before the mirror"
    )
    return 0


if __name__ == "__main__":
    sys.exit(main())
