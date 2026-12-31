#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Require the called workflow identity check in front of every helper checkout in ci-go.yml.

A helper checkout is a checkout step with a `repository` input. Each job that has one checks the
identity directly after its own checkout, under the condition listed in CONDITIONS. A helper
checkout may run only when that check runs, and takes the revision that check covers. The spectral
job resolves and checks the identity in its own step, also directly after its checkout, so no
step between them can swap a tool that step calls. The YAML parser of the actor policy reads the
file, so aliases, quotes and continued lines count as GitHub reads them.

Limits: only `actions/checkout` steps count as helper checkouts, so a helper fetched another way,
such as by `git clone`, is not seen. An action may declare a `pre` program, which GitHub runs
before the first step unless its `pre-if` condition is false (local actions cannot have one).
A later action could still swap the tool that way; the policy does not read action metadata. Nor
does it check when steps other than helper checkouts run: with `if: always()`, a `run:` or `uses:`
step still starts after the identity check failed, and no helper checkout has run then.
"""

from __future__ import annotations

import re
import subprocess  # Only the parser's error types; the actor policy runs it. # nosec B404
import sys
from pathlib import Path

import workflow_actor_policy

PACKAGES = "inputs.system-packages != ''"
CONDITIONS: dict[str, str | None] = {
    "lint": None,
    "gosec": None,
    "vuln": None,
    "apidiff": None,
    "build": f"${{{{ {PACKAGES} }}}}",
    "test": f"${{{{ {PACKAGES} && runner.os == 'Linux' }}}}",
}
# Stands for a key whose value is a mapping or a sequence.
NESTED = "\0nested"
CALLED = "${{ fromJSON(toJSON(job)).workflow_%s }}"
VERIFY_NAME = "Verify called workflow identity"
VERIFY_STEP: dict[tuple[str, ...], str] = {
    ("name",): VERIFY_NAME,
    ("shell",): "bash",
    ("env",): NESTED,
    ("env", "WORKFLOW_REPOSITORY"): CALLED % "repository",
    ("env", "WORKFLOW_SHA"): CALLED % "sha",
    ("run",): r"""set -euo pipefail
# Helper scripts must come from this workflow's revision, not the caller's tree.
if [[ ! "$WORKFLOW_REPOSITORY" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ || \
  ! "$WORKFLOW_SHA" =~ ^[0-9a-f]{40}$ ]]; then
  echo "::error::called workflow revision identity is unavailable"
  exit 1
fi
""",
}
SPECTRAL_STEP: dict[tuple[str, ...], str] = {
    ("name",): "Resolve called workflow source",
    ("id",): "workflow-source",
    ("env",): NESTED,
    ("env", "JOB_CONTEXT"): "${{ toJSON(job) }}",
    ("run",): r"""set -euo pipefail
repository="$(jq -r '.workflow_repository // ""' <<<"$JOB_CONTEXT")"
sha="$(jq -r '.workflow_sha // ""' <<<"$JOB_CONTEXT")"
if [[ ! "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
  echo "called workflow repository identity is unavailable" >&2
  exit 1
fi
if [[ ! "$sha" =~ ^[0-9a-f]{40}$ ]]; then
  echo "called workflow revision identity is unavailable" >&2
  exit 1
fi
printf 'repository=%s\nsha=%s\n' "$repository" "$sha" >> "$GITHUB_OUTPUT"
""",
}
SHARED_REVISION = (CALLED % "repository", CALLED % "sha")
SPECTRAL_REVISION = (
    "${{ steps.workflow-source.outputs.repository }}",
    "${{ steps.workflow-source.outputs.sha }}",
)
# One side of `&&` in a condition: no function, no negation, no `||`.
CONJUNCT = re.compile(r"[\w.-]+(?: (?:==|!=) '[^'&|]*')?")
STEP_PATH = 4
# Names a workflow or job may set for all steps. Others, as BASH_ENV or SHELLOPTS, can change what
# the pinned script does.
SHARED_NAMES = frozenset({("GO_TOOL",)})
# A job container may only be the image name the caller gives: a mapping can set `env` or `options`,
# which reach every step too.
CONTAINERS = frozenset(
    {
        "${{ inputs.container }}",
        "${{ matrix.os == inputs.runs-on && inputs.container || '' }}",
    }
)

Step = dict[tuple[str, ...], str]


def scalars(text: str) -> list[dict]:
    """Return every key and value the YAML parser reads from the workflow."""
    document = workflow_actor_policy._parse_document(text)
    if document["error"]:
        raise ValueError(document["error"])
    return document["scalars"]


def default_shells(items: list[dict]) -> list[str]:
    """Return a finding per default shell; one would change how a step without `shell:` runs."""
    return [
        f"{'.'.join(item['path'])}: a default shell is not allowed"
        for item in items
        if not item["key"] and item["path"][-3:] == ["defaults", "run", "shell"]
    ]


def shared_env(items: list[dict]) -> list[str]:
    """Return a finding per workflow or job variable that is not on the list."""
    found = []
    for item in items:
        path = item["path"]
        inner = path[2:] if path[0] == "jobs" else path
        if item["key"] or not inner or inner[0] != "env" or tuple(inner[1:]) in SHARED_NAMES:
            continue
        found.append(f"{'.'.join(path)}: variable for all steps is not on the list")
    return found


def job_containers(items: list[dict]) -> list[str]:
    """Return a finding per job container that is not exactly one of the listed expressions."""
    return [
        f"{'.'.join(item['path'])}: job container is not on the list"
        for item in items
        if not item["key"]
        and item["path"][0] == "jobs"
        and item["path"][2:3] == ["container"]
        and (len(item["path"]) > 3 or item["text"] not in CONTAINERS)
    ]


def jobs(items: list[dict]) -> dict[str, list[Step]]:
    """Return the steps of each job, each step as its key paths with their text."""
    found: dict[str, dict[str, Step]] = {}
    for item in items:
        path = item["path"]
        if len(path) <= STEP_PATH or path[0] != "jobs" or path[2] != "steps":
            continue
        step = found.setdefault(path[1], {}).setdefault(path[3], {})
        key = tuple(path[STEP_PATH:])
        if item["key"]:
            step.setdefault(key, NESTED)
        else:
            step[key] = item["text"]
    return {name: list(steps.values()) for name, steps in found.items()}


def is_checkout(step: Step) -> bool:
    """Report whether a step runs actions/checkout."""
    return step.get(("uses",), "").strip().lower().startswith("actions/checkout@")


def checkout_input(step: Step, name: str) -> str | None:
    """Return one action input; GitHub ignores the case of input names."""
    found = [text for path, text in step.items() if [p.lower() for p in path] == ["with", name]]
    return found[0] if len(found) == 1 else None


def is_helper(step: Step) -> bool:
    """Report whether a step checks out a named repository, or may: `with:` as one expression."""
    names = {path[1].lower() for path in step if len(path) > 1 and path[0] == "with"}
    hidden = step.get(("with",), NESTED) != NESTED
    return is_checkout(step) and (hidden or "repository" in names)


def condition(step: Step) -> str | None:
    """Return the step's `if:` expression, None when it always runs."""
    return step.get(("if",))


def conjuncts(expression: str | None) -> set[str] | None:
    """Return the parts a condition joins with `&&`, None when it has any other form."""
    if expression is None:
        return set()
    inner = re.fullmatch(r"\$\{\{ (.*) \}\}", expression)
    parts = (inner.group(1) if inner else expression).split(" && ")
    return set(parts) if all(CONJUNCT.fullmatch(part) for part in parts) else None


def check_helpers(
    name: str, steps: list[Step], identity: str | None, revision: tuple[str, str]
) -> str | None:
    """Return the finding for a helper checkout that the identity check does not cover."""
    needed = conjuncts(identity)
    for step in filter(is_helper, steps):
        given = conjuncts(condition(step))
        if needed is None or given is None or not needed <= given:
            return f"{name}: helper checkout can run without the identity check: {condition(step)}"
        if (checkout_input(step, "repository"), checkout_input(step, "ref")) != revision:
            return f"{name}: helper checkout does not take the checked revision"
    return None


def check_shared(name: str, steps: list[Step], first_helper: int) -> str | None:
    """Return the finding for a job that uses the shared verify step."""
    found = [i for i, step in enumerate(steps) if step.get(("name",)) == VERIFY_NAME]
    if len(found) != 1:
        return f"{name}: no identity check step" if not found else f"{name}: identity check twice"
    at = found[0]
    if at > first_helper:
        return f"{name}: identity check must stand before the first helper checkout"
    if at != 1 or not is_checkout(steps[0]):
        return f"{name}: identity check must directly follow the job's checkout"
    if condition(steps[at]) != CONDITIONS[name]:
        return f"{name}: identity check condition is {condition(steps[at])}, want {CONDITIONS[name]}"
    if {path: text for path, text in steps[at].items() if path != ("if",)} != VERIFY_STEP:
        return f"{name}: identity check step differs from the pinned step"
    return None


def check_spectral(steps: list[Step]) -> str | None:
    """Return the finding for the job that resolves the identity in its own step."""
    if SPECTRAL_STEP not in steps:
        return "spectral: no pinned identity check step"
    if steps[1] != SPECTRAL_STEP or not is_checkout(steps[0]) or is_helper(steps[0]):
        return "spectral: identity check must directly follow the job's checkout"
    return None


def check_job(name: str, steps: list[Step], first_helper: int) -> str | None:
    """Return the first finding of one job that has a helper checkout."""
    if name == "spectral":
        finding = check_spectral(steps)
        return finding or check_helpers(name, steps, None, SPECTRAL_REVISION)
    if name in CONDITIONS:
        finding = check_shared(name, steps, first_helper)
        return finding or check_helpers(name, steps, CONDITIONS[name], SHARED_REVISION)
    return f"{name}: helper checkout in a job with no identity rule"


def findings(text: str) -> list[str]:
    """Return every identity finding of one workflow."""
    items = scalars(text)
    helpers = {
        name: (steps, next(i for i, step in enumerate(steps) if is_helper(step)))
        for name, steps in jobs(items).items()
        if any(map(is_helper, steps))
    }
    checked = [check_job(name, steps, first) for name, (steps, first) in helpers.items()]
    missing = sorted({*CONDITIONS, "spectral"} - helpers.keys())
    return [
        *default_shells(items),
        *shared_env(items),
        *job_containers(items),
        *filter(None, checked),
        *(f"{name}: expected a helper checkout" for name in missing),
    ]


def main(argv: list[str]) -> int:
    """Check one workflow; exit 1 on a finding, 3 on usage, read or parser failure."""
    if len(argv) != 1:
        sys.stderr.write("usage: workflow_identity_policy.py WORKFLOW\n")
        return 3
    try:
        text = Path(argv[0]).read_text(encoding="utf-8")
        found = findings(text)
    except (OSError, TypeError, UnicodeDecodeError, subprocess.SubprocessError) as err:
        sys.stderr.write(f"workflow_identity_policy: read: {err}\n")
        return 3
    except ValueError as err:
        sys.stderr.write(f"{argv[0]}: {err}\n")
        return 3
    for finding in found:
        sys.stderr.write(f"{finding}\n")
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
