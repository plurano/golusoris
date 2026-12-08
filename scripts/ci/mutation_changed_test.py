# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Tests for the changed-line mutation gate: planted weak test, strong test, exceptions, refusals."""

from __future__ import annotations

import io
import os
import re
import shutil
import subprocess  # Builds fake completed processes only. # nosec B404
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))

import mutation_changed as mc
from docstring_coverage_policy_test import GitFixture

GO_VERSION = re.search(r"^go (\S+)$", (mc.POLICY_ROOT / "go.mod").read_text(encoding="utf-8"), re.MULTILINE)
GO_MOD = f"module golusoris.invalid/mutationfixture\n\ngo {GO_VERSION.group(1) if GO_VERSION else '1.24'}\n"
PORT_LINE = 11
PORTS_TEMPLATE = """package mutationfixture

// Endpoint is a network listener.
type Endpoint struct {{
\tPort     int
\tProtocol string
}}

// {doc}
func Database() Endpoint {{
{guard}\treturn Endpoint{{Port: {port}, Protocol: "tcp"}}
}}
"""
WEAK_TEST = """package mutationfixture

import "testing"

func TestDatabase(t *testing.T) {
\tif Database().Protocol != "tcp" {
\t\tt.Fatal("protocol")
\t}
}
"""
STRONG_TEST = """package mutationfixture

import "testing"

func TestDatabase(t *testing.T) {
\tif got := Database(); got != (Endpoint{Port: 5432, Protocol: "tcp"}) {
\t\tt.Fatalf("got %+v", got)
\t}
}
"""
RED_TEST = """package mutationfixture

import "testing"

func TestDatabase(t *testing.T) {
\tif Database().Port != 1 {
\t\tt.Fatal("port")
\t}
}
"""
REASON = "\t// mutation-exception: the fixture port is a documented constant\n"
ANNOTATION = "\t// mutator-disable-next-line numbers/incrementer,numbers/decrementer\n"
TRAILING = "\t// mutator-disable-next-line numbers/incrementer,numbers/decrementer fixture port\n"


def ports(port: int = 5432, doc: str = "Database returns the database listener.", guard: str = "") -> str:
    """Render the fixture source; guard lines go directly above the return line."""
    return PORTS_TEMPLATE.format(port=port, doc=doc, guard=guard)


def tool_unavailable() -> str | None:
    """Return why the real pinned tool cannot run here, or None when it can."""
    try:
        mc.mutesting_binary(mc.pinned_version())
    except mc.ToolError as err:
        return str(err)
    return None


SKIP_REASON = tool_unavailable()


def require_tool(case: unittest.TestCase) -> None:
    """Skip a real-tool case when Go or the pinned binary is missing, unless MUTATION_TEST_REQUIRED=1."""
    if SKIP_REASON is None:
        return
    if os.environ.get("MUTATION_TEST_REQUIRED") == "1":
        case.fail(f"MUTATION_TEST_REQUIRED=1 but {SKIP_REASON}")
    case.skipTest(f"real go-mutesting unavailable: {SKIP_REASON}")


class Outcome:
    """Exit code and captured streams of one gate run."""

    def __init__(self, code: int, out: str, err: str) -> None:
        """Store the run result."""
        self.code = code
        self.out = out
        self.err = err

    def rules(self) -> list[str]:
        """Return the rule of every finding line."""
        return re.findall(r"^\S+:\d+: ([a-z-]+): ", self.out, re.MULTILINE)


class MutationChangedTest(unittest.TestCase):
    """Planted, boundary and refusal cases m1 to m9."""

    def setUp(self) -> None:
        """Commit a fixture module with port 5433 and the weak test on main, then branch."""
        self.repo = GitFixture()
        self.addCleanup(self.repo.close)
        self.repo.write("fixture/go.mod", GO_MOD)
        self.repo.write("fixture/ports.go", ports(port=5433))
        self.repo.write("fixture/ports_test.go", WEAK_TEST)
        self.repo.write("README.md", "fixture\n")
        self.repo.commit("base")
        self.repo.branch()

    def gate(self, *args: str) -> Outcome:
        """Commit the working tree on the topic branch and run the gate against main."""
        self.repo.commit("change")
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = mc.run(["--base", "main", *args], self.repo.root)
        return Outcome(code, out.getvalue(), err.getvalue())

    def test_m1_planted_weak_test_fails_on_changed_port_line(self) -> None:
        """A port mutant survives the protocol-only test on the changed line."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports())
        result = self.gate()
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertIn(f"fixture/ports.go:{PORT_LINE}: escaped-on-changed-line: numbers/", result.out)

    def test_m2_strong_test_kills_every_mutant(self) -> None:
        """Asserting both fields kills the port mutants."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports())
        self.repo.write("fixture/ports_test.go", STRONG_TEST)
        result = self.gate()
        self.assertEqual(result.code, 0, result.out + result.err)
        self.assertEqual(result.rules(), [])

    def test_m3_escape_on_unchanged_line_is_a_note(self) -> None:
        """A survivor outside the diff is printed as a note and does not fail."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports(port=5433, doc="Database returns the primary database listener."))
        result = self.gate()
        self.assertEqual(result.code, 0, result.out + result.err)
        self.assertIn(f"fixture/ports.go:{PORT_LINE}: note: ", result.out)

    def test_m4_runs_from_module_root_and_refuses_setup_failure(self) -> None:
        """The tool runs inside the module; setup-failed output fails instead of counting as kills."""
        with tempfile.TemporaryDirectory(prefix="mutation-module-") as tmp:
            module = Path(tmp)
            target = mc.Target("fixture/ports.go", module, "ports.go", {PORT_LINE}, [])
            seen: list[Path] = []

            def fake_run(argv: list[str], cwd: Path, timeout: int) -> subprocess.CompletedProcess[str]:
                seen.append(cwd)
                (cwd / "report.json").write_text('{"stats": {"totalMutantsCount": 2, "errorCount": 0, "timeOutCount": 0}, "escaped": []}', encoding="utf-8")
                return subprocess.CompletedProcess(argv, 0, "[setup failed] main module does not contain package\n", "")

            with patch.object(mc, "_run", fake_run):
                run = mc.run_file("go-mutesting", target)
            self.assertEqual(seen, [module])
            self.assertFalse((module / "report.json").exists())
            findings, _ = mc.verdict(target, run)
            self.assertEqual([item.rule for item in findings], ["setup-failed"])

    def test_m4b_existing_report_is_refused(self) -> None:
        """A stale report.json in the module root stops the run."""
        with tempfile.TemporaryDirectory(prefix="mutation-module-") as tmp:
            module = Path(tmp)
            (module / "report.json").write_text("{}", encoding="utf-8")
            target = mc.Target("fixture/ports.go", module, "ports.go", set(), [])
            with self.assertRaises(mc.ToolError):
                mc.run_file("go-mutesting", target)

    def test_m5_red_baseline_fails_before_mutation(self) -> None:
        """A failing unmutated test run fails the gate and go-mutesting never runs."""
        if shutil.which("go") is None:
            require_tool(self)
        self.repo.write("fixture/ports.go", ports())
        self.repo.write("fixture/ports_test.go", RED_TEST)
        with (
            patch.object(mc, "mutesting_binary", return_value="go-mutesting"),
            patch.object(mc, "run_file", side_effect=AssertionError("go-mutesting ran")),
        ):
            result = self.gate()
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertEqual(result.rules(), ["baseline-red"])

    def test_m6_cap_stops_the_run(self) -> None:
        """Two mutants pass a cap of one."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports())
        result = self.gate("--max-mutants", "1")
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertIn("cap-exceeded", result.rules())

    def test_m6b_budget_stops_the_run(self) -> None:
        """A run past the wall-clock budget fails with the file named instead of being killed by the job."""
        target = mc.Target("fixture/ports.go", Path("fixture"), "ports.go", {PORT_LINE}, [])
        with patch.object(mc, "run_file", side_effect=subprocess.TimeoutExpired("go-mutesting", 1)):
            findings, _ = mc.mutate_targets([target, target], "go-mutesting", mc.DEFAULT_MAX_MUTANTS)
        self.assertEqual([item.rule for item in findings], ["budget-exceeded"])

    def test_m7_annotation_without_reason_fails(self) -> None:
        """An added annotation needs the reason line directly above it."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports(guard=ANNOTATION))
        result = self.gate()
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertEqual(result.rules(), ["annotation-without-reason"])

    def test_m7b_annotation_trailing_text_fails(self) -> None:
        """Words after the mutator names would be read as names, so they fail."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports(guard=REASON + TRAILING))
        result = self.gate()
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertIn("annotation-trailing-text", result.rules())
        self.assertNotIn("annotation-without-reason", result.rules())

    def test_m7c_reasoned_annotation_disables_the_mutant(self) -> None:
        """A reason line plus a bare annotation passes and the port mutants no longer escape."""
        require_tool(self)
        self.repo.write("fixture/ports.go", ports(guard=REASON + ANNOTATION))
        result = self.gate()
        self.assertEqual(result.code, 0, result.out + result.err)
        self.assertNotIn("note:", result.out)

    def test_m8_wrong_binary_is_refused(self) -> None:
        """A binary not built from the pinned module version exits 2."""
        self.repo.write("fixture/ports.go", ports())
        wrong = subprocess.CompletedProcess(["go"], 0, f"x\n\tmod\t{mc.MUTESTING_MODULE}\tv0.0.0-old\n", "")
        with (
            patch.dict(os.environ, {"GO_MUTESTING_BIN": "go-mutesting"}),
            patch.object(mc.shutil, "which", return_value="go"),
            patch.object(mc, "_run", return_value=wrong),
        ):
            result = self.gate()
        self.assertEqual(result.code, 2, result.out + result.err)
        self.assertIn("is not github.com/avito-tech/go-mutesting", result.err)

    def test_m9_docs_only_change_needs_no_tool(self) -> None:
        """No changed Go source exits 0 before any tool lookup."""
        self.repo.write("README.md", "fixture docs\n")
        with patch.object(mc, "mutesting_binary", side_effect=AssertionError("tool lookup")):
            result = self.gate()
        self.assertEqual(result.code, 0, result.out + result.err)
        self.assertIn("mutation: no changed Go source", result.out)

    def test_scope_skips_tests_testdata_and_generated(self) -> None:
        """Test files, testdata and generated files are out of scope; a stray file without go.mod fails."""
        self.assertFalse(mc.in_scope("a/b_test.go"))
        self.assertFalse(mc.in_scope("a/testdata/b.go"))
        self.assertTrue(mc.in_scope("a/b.go"))
        self.assertTrue(mc.is_generated(["// Code generated by x. DO NOT EDIT.", "", "package a"]))
        self.assertFalse(mc.is_generated(["package a", "// Code generated by x. DO NOT EDIT."]))
        self.repo.write("loose/x.go", "package loose\n")
        with patch.object(mc, "mutesting_binary", side_effect=AssertionError("tool lookup")):
            result = self.gate()
        self.assertEqual(result.code, 1, result.out + result.err)
        self.assertEqual(result.rules(), ["no-module"])

    def test_w1_gate_is_wired_as_required(self) -> None:
        """The workflow runs the gate and its real-tool tests, the ruleset requires it, make offers it locally."""
        root = mc.POLICY_ROOT
        workflow = (root / ".github/workflows/mutation.yml").read_text(encoding="utf-8")
        self.assertIn("    name: Mutation on changed lines (weak tests)\n", workflow)
        self.assertIn("  merge_group:\n", workflow)
        self.assertIn("run: python3 -B scripts/ci/mutation_changed.py\n", workflow)
        self.assertIn("MUTATION_TEST_REQUIRED: '1'", workflow)
        ruleset = (root / ".github/rulesets/main.json").read_text(encoding="utf-8")
        self.assertIn('"context": "Mutation on changed lines (weak tests)"', ruleset)
        makefile = (root / "Makefile").read_text(encoding="utf-8")
        self.assertIn("mutation-changed:", makefile)
        self.assertIn("@python3 -B scripts/ci/mutation_changed_test.py", makefile)

    def test_usage_errors_exit_two(self) -> None:
        """Unknown flags and a non-numeric cap are usage errors."""
        self.assertIsNone(mc.parse_args(["--bogus"]))
        self.assertIsNone(mc.parse_args(["--max-mutants", "many"]))
        self.assertEqual(mc.parse_args(["--base", "x", "--max-mutants", "5", "a.go"]), ("x", 5, ["a.go"]))
        with patch.dict(os.environ, {"MUTATION_BASE": ""}):
            self.assertEqual(mc.parse_args([]), ("origin/main", mc.DEFAULT_MAX_MUTANTS, None))
        with patch.dict(os.environ, {"MUTATION_BASE": "abc123"}):
            self.assertEqual(mc.parse_args([])[0], "abc123")


if __name__ == "__main__":
    unittest.main()
