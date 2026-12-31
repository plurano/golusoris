#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Unit tests for writing workflow YAML anchors and aliases out."""

from __future__ import annotations

import contextlib
import io
import subprocess  # Only its error type is raised here. # nosec B404
import tempfile
import unittest.mock
from pathlib import Path

import workflow_actor_policy
from workflow_aliases import (
    MAX_DOCUMENT_BYTES,
    aliased_steps,
    content,
    expand,
    main,
    scalars,
)

STEPS = ["jobs:", "  a:", "    steps:"]
ROOT = Path(__file__).resolve().parents[2]
WORKFLOWS = ROOT / ".github" / "workflows"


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

    def test_comments_and_blank_lines_do_not_end_a_block(self) -> None:
        """Boundary: a comment in column 0 stays inside its block, one behind the block does not."""
        lines = ["s:", "  a: &n", "    x: 1", "", "# mid", "    y: 2", "# behind", "  b:", "    c: *n"]
        body = ["    c:", "      x: 1", "", "  # mid", "      y: 2"]
        self.assertEqual(expand(lines)[-5:], body)

    def test_text_the_parser_cannot_read_is_refused(self) -> None:
        """Negative: broken YAML with an anchor is an error; without one it is not this check."""
        with self.assertRaisesRegex(ValueError, "did not find expected"):
            expand(["a: &n x", "b: [one"])
        self.assertEqual(expand(["b: [one"]), ["b: [one"])

    def test_comparison_sees_place_and_quoting(self) -> None:
        """Negative: the same words at another place or in quotes are other content."""
        base = content(scalars(["a:", "  b: 1", "c: 2"]))
        self.assertNotEqual(content(scalars(["a:", "  b: 1", "  c: 2"])), base)
        self.assertNotEqual(content(scalars(["a:", "  b: 1", "c: '2'"])), base)

    def test_document_of_one_bare_value_is_refused(self) -> None:
        """Negative: a file that is a single value is named as such, not a crash."""
        with self.assertRaisesRegex(ValueError, "one bare value"):
            expand(["text &x"])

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
            ["a: &p x", "b: {k: &p y}"],
            ["a: &p x", "b: &q {k: &p y}"],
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

    def test_aliases_of_aliases_stop_at_the_bound(self) -> None:
        """Negative: text that doubles with every line is refused before it is written."""
        values = ["a0: &a0", "  k: x"]
        # 14 levels just pass the bound: without it the text stays near 1 MiB instead of filling memory.
        for level in range(1, 14):
            values += [f"a{level}: &a{level}", f"  l: *a{level - 1}", f"  r: *a{level - 1}"]
        steps = [*STEPS, "      - &one", "        run: |", "          " + "x" * 4096]
        for lines in (values, steps + ["      - *one"] * 300, ["a: &a " + "x" * 4096] + ["b: *a"] * 300):
            with self.subTest(lines[0]), self.assertRaisesRegex(ValueError, "write out more than"):
                expand(lines)

    def test_document_size_stops_at_the_parser_limit(self) -> None:
        """Boundary: one byte over the parser's limit is named as such; the limit itself passes."""
        room = MAX_DOCUMENT_BYTES - len("a: longer\nb: longer\nc: \n")
        lines = ["a: &a longer", "b: *a", "c: " + "y" * room]
        self.assertEqual(expand(lines), ["a: longer", "b: longer", lines[2]])
        with self.assertRaisesRegex(ValueError, "is over 1048576 bytes"):
            expand([*lines[:2], lines[2] + "y"])

    def test_alias_left_beside_its_anchor_is_refused(self) -> None:
        """Negative: text that parses the same is still refused when an alias stays in it."""
        both = scalars([*STEPS, "      - &one", "        run: y", "      - *one"])
        with self.assertRaisesRegex(ValueError, "not written out at jobs.a.steps"):
            aliased_steps(both)
        with self.assertRaisesRegex(ValueError, "not written out at b"):
            aliased_steps(scalars(["a: &x one", "b: *x"]))

    def test_step_list_alias_in_another_form_is_refused(self) -> None:
        """Negative: a whole step list behind an alias is kept only in the form readers know."""
        lines = [*STEPS[:-1], "    steps: &all", "      - run: x", "  b:", "    ? steps", "    : *all"]
        with self.assertRaisesRegex(ValueError, "not written out in a step list"):
            expand(lines)

    def test_step_list_alias_outside_a_job_is_refused(self) -> None:
        """Negative: only `jobs.<job>.steps` may stay an alias; no reader looks at another `steps` key."""
        shared = [*STEPS[:-1], "    steps: &all", "      - run: x", "  b:"]
        for lines, place in (
            (["    with:", "      steps: *all"], "jobs.b.with.steps"),
            (["steps: *all"], "steps"),
        ):
            with self.subTest(place), self.assertRaisesRegex(ValueError, f"not written out at {place}"):
                expand([*shared, *lines])

    def test_block_mark_on_its_own_line_starts_text(self) -> None:
        """Boundary: YAML reads an alias look-alike behind such a mark as text."""
        lines = ["a: x", "b:", "  |", "  k: *x"]
        self.assertEqual(expand(lines), lines)

    def test_anchor_behind_a_tag_is_refused(self) -> None:
        """Negative: a type tag in front of an anchor does not hide it from the reader."""
        with self.assertRaisesRegex(ValueError, "form not read"):
            expand(["a: !!str &x write", "b: y"])


class CommandTest(unittest.TestCase):
    """Exercise the command line: output, exit codes and messages."""

    def run_main(self, *argv: str) -> tuple[int, str, str]:
        """Run the command and return its exit code, output and error text."""
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = main(list(argv))
        return code, out.getvalue(), err.getvalue()

    def run_on(self, content: bytes) -> tuple[int, str, str]:
        """Run the command on a file with this content."""
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "one.yml"
            path.write_bytes(content)
            return self.run_main(str(path))

    def test_result_is_printed(self) -> None:
        """Positive: the expanded text goes to standard output."""
        self.assertEqual(self.run_on(b"a: &n x\nb: *n\n"), (0, "a: x\nb: x\n", ""))

    def test_output_is_utf_8_in_any_locale(self) -> None:
        """Boundary: output redirected on a cp1252 system keeps every character and line end."""
        text = "# \u2500 rule\na: x\u2028y\n".encode()
        with tempfile.TemporaryDirectory() as folder, io.BytesIO() as written:
            path = Path(folder) / "one.yml"
            path.write_bytes(text)
            with io.TextIOWrapper(written, encoding="cp1252", newline="\r\n") as out:
                with contextlib.redirect_stdout(out):
                    code = main([str(path)])
                out.flush()
                self.assertEqual((code, written.getvalue()), (0, text))

    def test_refused_form_exits_1(self) -> None:
        """Negative: a form that is not read prints no text."""
        code, out, err = self.run_on(b"b: *n\n")
        self.assertEqual((code, out), (1, ""))
        self.assertIn("has no earlier value anchor", err)

    def test_usage_and_read_errors_exit_3(self) -> None:
        """Negative: a wrong call, a missing file, other text and a failed parser are not a pass."""
        for result in (self.run_main(), self.run_main("a", "b")):
            self.assertEqual(result[:2], (3, ""))
            self.assertIn("usage:", result[2])
        failed = subprocess.TimeoutExpired("parser", 1)
        with unittest.mock.patch.object(workflow_actor_policy, "_parse_document", side_effect=failed):
            stopped = self.run_on(b"a: &n x\n")
        for result in (self.run_main("/no/such/file.yml"), self.run_on(b"\xff"), stopped):
            self.assertEqual(result[:2], (3, ""))
            self.assertIn("workflow_aliases: read:", result[2])


if __name__ == "__main__":
    unittest.main()
