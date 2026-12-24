#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Unit tests for writing workflow YAML anchors and aliases out."""

from __future__ import annotations

import tempfile
import unittest
from pathlib import Path

import workflow_actor_policy
from workflow_aliases import aliased_steps, expand, scalars

STEPS = ["jobs:", "  a:", "    steps:"]
ROOT = Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / ".github" / "workflows"
READS_ALIASES = ("workflow_aliases", "workflow_actor_policy")

# Scripts that name the workflows directory and do not use the expander or the YAML parser.
# A reason says why an alias cannot hide anything from them; a list names the workflows they
# read line by line, and the test below holds each of those free of aliases.
RAW_READERS: dict[str, str | list[str]] = {
    "scripts/ci/actionlint.sh": "actionlint parses the YAML itself",
    "scripts/ci/ci_scope.py": "path patterns only",
    "scripts/ci/composite-actions-policy_test.sh": "forbidden text; an alias only repeats read text",
    "scripts/ci/docker_mirror_order_test.py": "fixtures for a policy that parses",
    "scripts/ci/pull_test_images_test.py": "directory name in a fixture",
    "scripts/ci/release-workflows-policy_test.sh": [
        "rebuild-on-base.yml",
        "release-build.yml",
        "release-go.yml",
        "release-please.yml",
        "release.yml",
        "sbom.yml",
    ],
    "scripts/ci/renovate-policy-test.py": "Renovate reads the raw text with the same patterns",
    "scripts/ci/require-green-ci.sh": "forge API path only",
    "scripts/ci/require-green-ci_test.sh": "forge API path only",
    "scripts/ci/sarif-upload-policy_test.sh": "fixtures for a policy that expands",
    "scripts/ci/security-gates_test.sh": "comment only",
    "scripts/ci/semgrep-registry-policy_test.sh": ["security-scan.yml"],
    "scripts/ci/shell_flake_policy_test.py": "fixtures for a policy that parses",
    "scripts/ci/shellcheck-hook_test.sh": "fixtures only",
    "scripts/ci/shellcheck-policy_test.sh": "fixtures only",
    "scripts/ci/shellcheck.sh": "suppression comments; each stands in the raw text",
    "scripts/ci/sqlite-stall-probe-policy_test.sh": ["sqlite-stall-probe.yml"],
    "scripts/ci/stop-on-draft-policy_test.sh": "drives a policy that expands",
    "scripts/ci/template-workflows-policy_test.sh": "fixtures only",
    "scripts/ci/template-workflows.sh": "reads the templates, and refuses any `uses:` it cannot match",
    "scripts/ci/tiny-litert-sidecar-publish-policy_test.sh": ["tiny-litert-sidecar-image.yml"],
    "scripts/ci/tiny-trainer-locks-policy_test.sh": ["tiny-trainer-images.yml"],
    "scripts/ci/tiny-trainer-publish-policy_test.sh": ["tiny-trainer-images.yml"],
    "scripts/ci/tiny-trainer-verify-image.sh": "signer identity string only",
    "scripts/ci/windows-panic-rescan.py": "forge API path only",
    "scripts/ci/windows-panic-rescan_test.py": "forge API path only",
    "scripts/ci/workflow-concurrency-policy-test.py": "refuses anchors and aliases in what it reads",
    "scripts/ci/workflow_actor_policy.py": "the parser module itself",
    "scripts/hiss/semgrep-fixtures.sh": "comment only",
    "scripts/hooks/shellcheck.sh": "suppression comments; each stands in the raw text",
}


def raw_readers(root: Path) -> set[str]:
    """Return the scripts under root that name a workflows directory but never expand or parse."""
    found = set()
    for path in sorted((root / "scripts").rglob("*")):
        if path.suffix not in {".py", ".sh", ".go"} or not path.is_file():
            continue
        text = path.read_text(encoding="utf-8")
        if "workflows" in text and not any(name in text for name in READS_ALIASES):
            found.add(path.relative_to(root).as_posix())
    return found


def parsed(lines: list[str]) -> list[tuple]:
    """Return what a YAML parser reads from the lines: every key and value with path and style."""
    document = workflow_actor_policy._parse_document("".join(f"{line}\n" for line in lines))
    if document["error"]:
        raise ValueError(document["error"])
    fields = ("path", "text", "key", "style")
    return [tuple(map(str, map(item.get, fields))) for item in document["scalars"]]


class WorkflowAliasesTest(unittest.TestCase):
    """Exercise read forms, refused forms and block scalar text."""

    def assert_refused(self, reason: str, *lines: str) -> None:
        """Require expand to refuse the lines for the stated reason."""
        with self.assertRaisesRegex(ValueError, reason):
            expand([*STEPS, *lines])

    def test_step_and_value_aliases_are_written_out(self) -> None:
        """Positive: both alias kinds read as the text they stand for."""
        lines = [
            "      - &one",
            "        name: &title First",
            "        run: &script |",
            "          echo one",
            "      - *one # again",
            "      - name: *title",
            "        run: *script",
        ]
        step = ["      - name: First", "        run: |", "          echo one"]
        self.assertEqual(expand([*STEPS, *lines]), [*STEPS, *step, *step, *step])

    def test_value_alias_moves_to_the_column_of_its_key(self) -> None:
        """Boundary: nested lines and a continued scalar follow the key that uses them."""
        lines = [
            "env: &shared",
            "  A: one",
            "note: &note first",
            "  second",
            "jobs:",
            "  a:",
            "    env: *shared",
            "    name: *note",
        ]
        moved = ["    env:", "      A: one", "    name: first", "      second"]
        self.assertEqual(expand(lines)[-4:], moved)

    def test_every_workflow_parses_the_same_after_expansion(self) -> None:
        """Positive: a YAML parser reads the same content before and after, for each real file."""
        files = sorted(WORKFLOWS.glob("*.y*ml"))
        self.assertGreater(len(files), 1)
        for path in files:
            with self.subTest(path.name):
                lines = path.read_text(encoding="utf-8").splitlines()
                self.assertEqual(parsed(expand(lines)), parsed(lines))

    def test_parsed_comparison_sees_a_lost_value(self) -> None:
        """Negative: the comparison above fails when expansion drops an anchored value."""
        lines = ["a: &n", "  - x", "b: *n"]
        self.assertEqual(parsed(expand(lines)), parsed(lines))
        self.assertNotEqual(parsed(["a:", "  - x", "b:"]), parsed(lines))

    def test_list_at_the_column_of_its_anchored_key_is_refused(self) -> None:
        """Negative: YAML allows this form; reading it as an empty value would lose the list."""
        for lines in (["a: &n", "- x"], ["s:", "  - needs: &n # why", "    - x"]):
            with self.subTest(lines), self.assertRaisesRegex(ValueError, "column of its anchored"):
                expand(lines)
        self.assertEqual(expand(["s:", "  - a: &n x", "  - b: *n"]), ["s:", "  - a: x", "  - b: x"])

    def test_last_comment_of_block_text_is_kept(self) -> None:
        """Boundary: a `#` line inside anchored block text is text, one outside is a comment."""
        lines = ["a: &n |", "  echo", "  # last", "# outside", "b: *n"]
        self.assertEqual(expand(lines)[-3:], ["b: |", "  echo", "  # last"])
        self.assertEqual(parsed(expand(lines)), parsed(lines))

    def test_unknown_aliases_are_refused(self) -> None:
        """Negative: a step or value alias needs an earlier anchor of its own kind."""
        self.assert_refused("step alias .missing has no earlier", "      - *missing")
        self.assert_refused("value alias .missing has no earlier", "      - run: *missing")
        self.assert_refused(
            "value alias .one has no earlier", "      - &one", "        run: x", "      - run: *one"
        )

    def test_anchor_names_are_used_once(self) -> None:
        """Negative: a second anchor of one name is refused, whatever it marks."""
        self.assert_refused(
            "&x is defined twice", "      - &x", "        run: a", "      - &x", "        run: b"
        )
        self.assert_refused("&x is defined twice", "      - run: &x a", "      - run: &x b")
        self.assert_refused("&x is defined twice", "      - run: &x a", "    steps: &x")

    def test_other_forms_are_refused(self) -> None:
        """Negative: every anchor or alias form that is not read is an error."""
        for line in (
            "      - &s uses: a/b@v1",
            "        - *deep",
            '        "run": *quoted',
            "        <<: *merge",
            "        with: {a: *flow}",
            "        with: [one, &flow two]",
            "        &key run: x",
        ):
            with self.subTest(line=line):
                self.assert_refused("form not read", line)

    def test_step_anchor_needs_a_step(self) -> None:
        """Negative: an anchor with nothing below it is refused."""
        self.assert_refused("no step in front of", "      - &empty", "  b:")

    def test_block_scalar_text_is_copied(self) -> None:
        """Boundary: lines of a script that look like anchors or aliases are text."""
        for header in ("run: |", "run: >-", "run: | # why", "run: &script |"):
            with self.subTest(header=header):
                body = ["          - *name", "          key: *name", "", "          key: &name x"]
                expanded = expand([*STEPS, f"      - {header}", *body, "        id: x"])
                self.assertEqual(expanded[-5:], [*body, "        id: x"])

    def test_block_scalar_ends_at_its_key(self) -> None:
        """Negative: a key after a script is read again."""
        self.assert_refused(
            "value alias .missing", "      - run: |", "          echo x", "        env: *missing"
        )

    def test_patterns_and_expressions_are_not_aliases(self) -> None:
        """Boundary: quoted globs, shell operators and expressions stay as written."""
        lines = [
            "        paths: ['**/*.go', \"*.md\"]",
            "        run: a && b 2>&1",
            "        if: ${{ a && b }}",
        ]
        self.assertEqual(expand(lines), lines)

    def test_alias_of_a_whole_step_list_is_kept(self) -> None:
        """Boundary: `steps: *name` has its own reader; one that stands in for a step has none."""
        lines = [*STEPS[:2], "    steps: &shared", "      - run: x", "  b:", "    steps: *shared"]
        self.assertEqual(expand(lines), lines)

    def test_misread_forms_are_refused(self) -> None:
        """Negative: the parser finds what the line reader misread, so no wrong text comes out."""
        step = [*STEPS, "      - run:"]
        for lines in (
            ["a: &p x", "b: &q [*p]", "c: *q"],
            ["a: &p x", "b: [one,", "  *p]"],
            ["a: &p x", "c#d: *p"],
            ["a: &n x", "b: 'one", "  k: *n", "  two'"],
            ["a: &x old", "b: !!str &x new", "c: *x"],
            ["a: &x old", "b: !!str |", "  k: *x"],
            ["a: &x |+", "  text", "", "", "b: *x"],
            [*step, "         |", "         x", "      - &one", "        run: y", "      - *one"],
            ["x: &one {run: y}", *step, "         |", "         x", "      - *one"],
        ):
            with self.subTest(lines), self.assertRaises(ValueError):
                expand(lines)

    def test_alias_left_beside_its_anchor_is_refused(self) -> None:
        """Negative: text that parses the same is still refused when an alias stays in it."""
        both = scalars([*STEPS, "      - &one", "        run: y", "      - *one"])
        with self.assertRaisesRegex(ValueError, "not written out at jobs.a.steps"):
            aliased_steps(both)
        with self.assertRaisesRegex(ValueError, "not written out at b"):
            aliased_steps(scalars(["a: &x one", "b: *x"]))

    def test_block_mark_on_its_own_line_starts_text(self) -> None:
        """Boundary: YAML reads an alias look-alike behind such a mark as text."""
        lines = ["a: x", "b:", "  |", "  k: *x"]
        self.assertEqual(expand(lines), lines)

    def test_every_raw_reader_is_listed(self) -> None:
        """Positive: a script that reads workflows without the expander states why it may."""
        self.assertEqual(raw_readers(ROOT), set(RAW_READERS))

    def test_new_raw_reader_is_found(self) -> None:
        """Negative: a new script that greps a workflow is reported, one that expands it is not."""
        with tempfile.TemporaryDirectory() as directory:
            folder = Path(directory, "scripts", "new")
            folder.mkdir(parents=True)
            read = "grep -q cosign .github/workflows/ci.yml"
            (folder / "raw.sh").write_text(read, encoding="utf-8")
            (folder / "good.sh").write_text(f"python3 workflow_aliases.py | {read}", encoding="utf-8")
            self.assertEqual(raw_readers(Path(directory)), {"scripts/new/raw.sh"})

    def test_workflows_read_line_by_line_have_no_aliases(self) -> None:
        """Positive: adding an alias to one of these workflows needs its reader changed first."""
        for reader, names in RAW_READERS.items():
            for name in names if isinstance(names, list) else ():
                with self.subTest(reader=reader, workflow=name):
                    lines = (WORKFLOWS / name).read_text(encoding="utf-8").splitlines()
                    self.assertEqual(expand(lines), lines)


if __name__ == "__main__":
    unittest.main()
