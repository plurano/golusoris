#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Unit tests for writing workflow YAML anchors and aliases out."""

from __future__ import annotations

import unittest

from workflow_aliases import expand

STEPS = ["jobs:", "  a:", "    steps:"]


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
            "        steps: *shared",
        ]
        self.assertEqual(expand(lines), lines)


if __name__ == "__main__":
    unittest.main()
