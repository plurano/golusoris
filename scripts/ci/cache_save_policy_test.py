#!/usr/bin/env python3

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Keep large CI caches saved by main only, with planted cases for every rule."""

from __future__ import annotations

import re
import unittest
from itertools import pairwise
from pathlib import Path

import workflow_aliases

ROOT = Path(__file__).resolve().parents[2]
ACTION = ROOT / ".github" / "actions" / "setup-go" / "action.yml"
CI = ROOT / ".github" / "workflows" / "ci.yml"
ON_MAIN = "github.ref == 'refs/heads/main'"
OFF_MAIN = "github.ref != 'refs/heads/main'"
SAVE_USES = re.compile(r"uses: actions/cache(?:/save)?@")
RESTORE_USES = re.compile(r"uses: actions/cache/restore@")
STEP_FIELD = re.compile(r"^\s*(?:- )?(uses|if|key|path|cache|name): ?(.*)$")


def split_steps(text: str, indent: int) -> list[list[str]]:
    """Cut the text into step blocks that start with a list dash at the given column."""
    starts = [m.start() for m in re.finditer(rf"(?m)^ {{{indent}}}- ", text)]
    cuts = [*starts, len(text)]
    return [text[a:b].splitlines() for a, b in pairwise(cuts)]


def read_step(block: list[str]) -> dict[str, str]:
    """Read the scalar fields of one step; a block-scalar path keeps its lines joined by newlines."""
    step: dict[str, str] = {}
    for index, line in enumerate(block):
        match = STEP_FIELD.match(line)
        if match is None or match.group(1) in step:
            continue
        value = match.group(2).strip()
        if match.group(1) == "path" and value == "|":
            depth = len(line) - len(line.lstrip())
            body = []
            for follow in block[index + 1 :]:
                if len(follow) - len(follow.lstrip()) <= depth:
                    break
                body.append(follow.strip())
            value = "\n".join(body)
        step[match.group(1)] = value
    return step


def cache_steps(text: str, indent: int, path_filter: str = "") -> list[dict[str, str]]:
    """Return the cache steps of a file, optionally only those whose path mentions the filter."""
    steps = []
    for block in split_steps(text, indent):
        joined = "\n".join(block)
        if not (SAVE_USES.search(joined) or RESTORE_USES.search(joined)):
            continue
        step = read_step(block)
        step["saves"] = "yes" if SAVE_USES.search(joined) else ""
        if path_filter in step.get("path", ""):
            steps.append(step)
    return steps


def check_wrapper(action: str) -> list[str]:
    """Report setup-go wrapper steps that cache upstream or save outside main."""
    found = []
    for block in split_steps(action, 4):
        step = read_step(block)
        if "actions/setup-go@" in step.get("uses", "") and step.get("cache") != "false":
            found.append("setup-go wrapper turns on upstream caching")
    found.extend(
        f"saving step lacks the main-only condition: {step.get('name')}"
        for step in cache_steps(action, 4)
        if step["saves"] and ON_MAIN not in step.get("if", "")
    )
    return found


def check_pairs(steps: list[dict[str, str]], label: str) -> list[str]:
    """Report a saving step without a restore twin of the same key and path, or a twin that runs on main."""
    found = []
    savers = [s for s in steps if s["saves"]]
    restorers = [s for s in steps if not s["saves"]]
    if not savers or not restorers:
        return [f"{label}: needs one saving and one restoring step"]
    for saver in savers:
        for restorer in restorers:
            if (saver.get("key"), saver.get("path")) != (restorer.get("key"), restorer.get("path")):
                found.append(f"{label}: save and restore steps differ in key or path")
            if OFF_MAIN not in restorer.get("if", ""):
                found.append(f"{label}: restore step does not run off main")
    return found


def check_paths(action: str) -> list[str]:
    """Report a build-cache path line that is not limited to Linux."""
    return [
        f"macOS and Windows path contains the build cache: {line}"
        for step in cache_steps(action, 4)
        for line in step.get("path", "").splitlines()
        if "GOCACHE" in line and "runner.os == 'Linux'" not in line
    ]


def check_testcontainers(ci_lines: str) -> list[str]:
    """Report testcontainers image cache steps that save outside main or lack the restore twin."""
    steps = cache_steps(ci_lines, 6, "testcontainers-images")
    found = check_pairs(steps, "testcontainers images")
    for step in steps:
        if step["saves"] and ON_MAIN not in step.get("if", ""):
            found.append("testcontainers step saves outside main")
    return found


def violations(action: str, ci_raw: str) -> list[str]:
    """Run every rule against the action text and the raw workflow text."""
    ci_text = "\n".join(workflow_aliases.expand(ci_raw.splitlines()))
    found = check_wrapper(action) + check_paths(action) + check_testcontainers(ci_text)
    found += check_pairs(cache_steps(action, 4), "setup-go wrapper")
    return found


def swap(text: str, old: str, new: str, count: int = -1) -> str:
    """Replace text and fail when the planted change finds nothing to change."""
    if old not in text:
        raise AssertionError(f"planted case target missing: {old!r}")
    return text.replace(old, new, count)


class CacheSavePolicyTest(unittest.TestCase):
    """Plant one defect per rule in an in-memory copy and require a report."""

    def setUp(self) -> None:
        """Read the real files once per test."""
        self.action = ACTION.read_text(encoding="utf-8")
        self.ci = CI.read_text(encoding="utf-8")

    def test_real_files_pass(self) -> None:
        """The checked-in wrapper and workflow satisfy every rule."""
        self.assertEqual(violations(self.action, self.ci), [])

    def test_planted_cases_are_reported(self) -> None:
        """Each rule reports its own planted defect."""
        cases = {
            "upstream caching": (
                swap(self.action, "        cache: false", "        cache: ${{ inputs.cache }}"),
                self.ci,
                "turns on upstream caching",
            ),
            "save without main": (
                swap(self.action, f"inputs.cache == 'true' && {ON_MAIN}", "inputs.cache == 'true'"),
                self.ci,
                "lacks the main-only condition",
            ),
            "key differs": (
                swap(self.action, "key: go-", "key: go2-", 1),
                self.ci,
                "differ in key or path",
            ),
            "path differs": (
                swap(self.action, "${{ steps.go.outputs.GOMODCACHE }}", "~/go/pkg/mod", 1),
                self.ci,
                "differ in key or path",
            ),
            "build cache off Linux": (
                swap(self.action, "runner.os == 'Linux' && steps.go.outputs.GOCACHE || ''", "steps.go.outputs.GOCACHE"),
                self.ci,
                "contains the build cache",
            ),
            "testcontainers save outside main": (
                self.action,
                swap(self.ci, "uses: actions/cache/restore@", "uses: actions/cache@", 1),
                "testcontainers step saves outside main",
            ),
        }
        for name, (action, ci, expected) in cases.items():
            with self.subTest(case=name):
                found = violations(action, ci)
                self.assertTrue(any(expected in item for item in found), f"{name}: {found}")


if __name__ == "__main__":
    unittest.main()
