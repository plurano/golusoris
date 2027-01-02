#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Positive, negative, and boundary tests for the HISS-21 portability driver."""

from __future__ import annotations

import ast
import contextlib
import errno
import gzip
import hashlib
import http.client
import io
import os
import re
import shutil
import subprocess  # Runs only resolved make dry runs of fixed repository goals. # nosec B404
import sys
import tempfile
import time
import urllib.error
from collections.abc import Iterator
from pathlib import Path
from unittest import TestCase, main, mock, skipUnless

import pact_ffi
import portability
import workflow_aliases
from http_response_fakes import http_response

ROOT = Path(__file__).resolve().parents[2]
UNSAFE_TMPDIR = "/tmp"  # noqa: S108 - fallback selection input, never written. # nosec B108
PHASE_HEADS = frozenset(argv[:2] for _, argv in portability.PHASES)


# Two pipe joins, the tree kill, its grace and the direct-child reap, plus 3 s for two interpreter starts (Windows took 4.97 s).
TEARDOWN_BUDGET_SECONDS = (
    2 * portability.PROCESS_PIPE_JOIN_SECONDS
    + portability.PROCESS_TASKKILL_SECONDS
    + portability.PROCESS_TERMINATE_GRACE_SECONDS
    + portability.PROCESS_KILL_WAIT_SECONDS
    + 3
)

# 3600 s cap at 0.05 s polls; hold deletion ends the loop.
PIPE_HOLD_POLLS = 72000

# 10 s cap at 0.05 s polls for the grandchild acknowledgement; ends at the first acknowledgement.
RELEASE_ACK_POLLS = 200


def pipe_holding_parent(hold: Path, released: Path) -> str:
    """The grandchild holds the pipes from the system temp directory while hold exists, then renames its acknowledgement into released."""
    grandchild = (
        "import os,sys,time\n"
        f"for _ in range({PIPE_HOLD_POLLS}):\n"
        "    if not os.path.exists(sys.argv[1]):\n"
        "        break\n"
        "    time.sleep(0.05)\n"
        'open(sys.argv[2] + ".tmp", "w").close()\n'
        'os.replace(sys.argv[2] + ".tmp", sys.argv[2])'
    )
    return (
        "import subprocess,sys; "
        f"subprocess.Popen([sys.executable, '-c', {grandchild!r}, {str(hold)!r}, {str(released)!r}], "
        f"cwd={tempfile.gettempdir()!r})"
    )


def await_release(released: Path) -> bool:
    """Return True once released exists or after the acknowledgement poll cap."""
    for _ in range(RELEASE_ACK_POLLS):
        if released.exists():
            return True
        time.sleep(0.05)
    return released.exists()


@contextlib.contextmanager
def held_pipes(directory: Path) -> Iterator[str]:
    """Yield a direct-child script that keeps pipes open until hold is removed."""
    hold = directory / "hold"
    released = directory / "released"
    hold.touch()
    try:
        yield pipe_holding_parent(hold, released)
    except BaseException:
        hold.unlink(missing_ok=True)
        await_release(released)
        raise
    hold.unlink(missing_ok=True)


def _transient_retry_responses(compressed: bytes) -> list[object]:
    """Keep the scripted retry sequence identical across download checks."""
    return [
        TimeoutError("first timeout"),
        TimeoutError("second timeout"),
        http_response(compressed),
    ]


def _is_pure_number(node: ast.expr) -> bool:
    """Report whether an expression is built from numeric literals only."""
    leaves = [n for n in ast.walk(node) if isinstance(n, (ast.Name, ast.Attribute, ast.Call, ast.Constant))]
    return all(isinstance(n, ast.Constant) and isinstance(n.value, (int, float)) for n in leaves)


def literal_wall_clock_bounds(source: str) -> list[int]:
    """Return lines whose assert compares a time.monotonic() expression with a pure number."""
    lines = []
    for node in ast.walk(ast.parse(source)):
        if not (isinstance(node, ast.Call) and isinstance(node.func, ast.Attribute)):
            continue
        if not node.func.attr.startswith("assert"):
            continue
        timed = any("monotonic" in ast.unparse(arg) for arg in node.args)
        if timed and any(_is_pure_number(arg) for arg in node.args):
            lines.append(node.lineno)
    return lines


def pact_modifier_violations(makefile: str) -> list[str]:
    """Return non-Windows Pact assignments with combined modifiers or missing origin-guarded exports."""
    before_windows, windows = makefile.split("ifeq ($(OS),Windows_NT)\n", 1)
    lines = (before_windows + windows.split("\nelse\n", 1)[1]).splitlines()
    offending = []
    prefix = "$(PACT_FFI_TARGETS): "
    for index, line in enumerate(lines):
        if not line.startswith(prefix) or ":=" not in line:
            continue
        modifiers = line.removeprefix(prefix).split(":=", 1)[0].split()
        if sum(token in {"override", "export"} for token in modifiers) > 1:
            offending.append(line)
        elif "override" in modifiers:
            name = modifiers[-1]
            export = line.replace(": override ", ": export ", 1)
            expected = [f"ifeq ($(origin {name}),command line)", f"export {name}", "else", export, "endif"]
            if lines[index + 1 : index + 6] != expected:
                offending.append(line)
    return offending


def assert_blocking_arm64_leg(case: TestCase, workflow: str) -> None:
    """Require a blocking workflow and the pinned Windows arm64 job."""
    case.assertNotIn(
        "continue-on-error", workflow, "portability workflow must remain blocking"
    )
    lines = workflow.splitlines()
    job = "  portability-windows-arm64:"
    case.assertEqual(lines.count(job), 1, "missing or duplicate Windows arm64 job")
    block = []
    for line in lines[lines.index(job) + 1 :]:
        if line.strip() and not line.startswith("    "):
            break
        block.append(line)
    for field in (
        "    name: Platform Neutrality (Windows arm64)",
        "    runs-on: windows-11-arm",
        "    timeout-minutes: 90",
        "    steps: *portability-steps",
    ):
        case.assertEqual(block.count(field), 1, f"missing or duplicate arm64 job field: {field}")


class FakeRunner:
    """Return deterministic Git and Go output while recording phase execution."""

    def __init__(
        self,
        manifests: tuple[str, ...],
        *,
        deleted_manifests: tuple[str, ...] = (),
        packages: bytes = b"example.test/package\n",
        fail_phase: str = "",
        created_after_build: tuple[str, ...] = (),
        download_failures: int = 0,
        download_writes: str = "",
        download_failure_writes: str = "",
    ) -> None:
        self.manifests = manifests
        self.deleted_manifests = deleted_manifests
        self.packages = packages
        self.fail_phase = fail_phase
        self.created_after_build = created_after_build
        self.download_failures = download_failures
        self.download_writes = download_writes
        self.download_failure_writes = download_failure_writes
        self.download_calls = 0
        self.commands: list[tuple[Path, tuple[str, ...]]] = []

    def _download(self, cwd: Path) -> bytes:
        should_fail = self.download_calls < self.download_failures
        self.download_calls += 1
        if should_fail:
            if self.download_failure_writes:
                with (cwd / "go.sum").open("a", encoding="utf-8") as handle:
                    handle.write(self.download_failure_writes)
            raise portability.PortabilityError("injected download failure")
        if self.download_writes:
            with (cwd / "go.sum").open("a", encoding="utf-8") as handle:
                handle.write(self.download_writes)
        return b""

    def output(
        self,
        argv: tuple[str, ...],
        *,
        cwd: Path,
        environment: dict[str, str],
        timeout: int,
    ) -> bytes:
        del environment, timeout
        self.commands.append((cwd, argv))
        if argv[0] == "git":
            manifests = self.deleted_manifests if "--deleted" in argv else self.manifests
            if "go.mod" not in argv and any(
                command[:2] == ("go", "build") for _, command in self.commands
            ):
                manifests += self.created_after_build
            return b"\0".join(path.encode() for path in manifests) + b"\0"
        if argv == ("go", "mod", "download"):
            return self._download(cwd)
        if argv == ("go", "list", "./..."):
            return self.packages
        raise AssertionError(f"unexpected output command: {argv!r}")

    def run(
        self,
        argv: tuple[str, ...],
        *,
        cwd: Path,
        environment: dict[str, str],
        timeout: int,
    ) -> None:
        del environment, timeout
        self.commands.append((cwd, argv))
        if argv == ("go", "mod", "download"):
            raise AssertionError(f"download must use the tree-killing output path: {argv!r}")
        if self.fail_phase and argv[1] == self.fail_phase:
            raise portability.PortabilityError(f"injected {self.fail_phase} failure")


def create_repository(root: Path, manifests: tuple[str, ...]) -> None:
    """Create only the manifests the discovery fixture names."""
    for manifest in manifests:
        path = root.joinpath(*manifest.split("/"))
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text("module example.test/fixture\n\ngo 1.27\n", encoding="utf-8")


def verify_quiet(root: Path, runner: FakeRunner) -> portability.Summary:
    """Run a fixture without flooding policy output with bounded fake phases."""
    with contextlib.redirect_stdout(io.StringIO()):
        return portability.verify_repository(root, runner)


@contextlib.contextmanager
def scratch_module(*, go_sum: bool = False) -> Iterator[Path]:
    """Yield a one-module repository, optionally with an existing go.sum."""
    with tempfile.TemporaryDirectory() as directory:
        module = Path(directory)
        create_repository(module, ("go.mod",))
        if go_sum:
            (module / "go.sum").write_text("example.test/dep v1.0.0 h1:existing=\n", encoding="utf-8")
        yield module


def output_capped(runner: portability.ProcessRunner, script: str, cwd: Path) -> None:
    """Run a Python script through runner.output with a four byte output cap."""
    runner.output(
        (sys.executable, "-c", script),
        cwd=cwd, environment=dict(os.environ), timeout=30, max_output_bytes=4,
    )


class PortabilityDriverTest(TestCase):
    def setUp(self) -> None:
        # Fixture roots are not git repositories; a pull request job's base sha must not scope them.
        patcher = mock.patch.dict(os.environ, {"CI_SCOPE_BASE": ""})
        patcher.start()
        self.addCleanup(patcher.stop)

    def test_process_output_bound_accepts_exact_and_rejects_overflow(self) -> None:
        runner = portability.ProcessRunner()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            exact = runner.output(
                (sys.executable, "-c", "import sys; sys.stdout.buffer.write(b'x' * 4)"),
                cwd=root,
                environment=dict(os.environ),
                timeout=10,
                max_output_bytes=4,
            )
            self.assertEqual(exact, b"xxxx")
            with self.assertRaisesRegex(
                portability.PortabilityError, "output exceeds 4 bytes"
            ):
                runner.output(
                    (
                        sys.executable,
                        "-c",
                        (
                            "import sys,time; sys.stdout.buffer.write(b'x' * 5); "
                            "sys.stdout.flush(); time.sleep(10)"
                        ),
                    ),
                    cwd=root,
                    environment=dict(os.environ),
                    timeout=10,
                    max_output_bytes=4,
                )

    def test_process_output_overflow_interrupts_delayed_child(self) -> None:
        runner = portability.ProcessRunner()
        started = time.monotonic()
        with tempfile.TemporaryDirectory() as directory:
            with self.assertRaisesRegex(
                portability.PortabilityError, "output exceeds 4 bytes"
            ):
                runner.output(
                    (
                        sys.executable,
                        "-c",
                        (
                            "import sys,time; sys.stdout.buffer.write(b'x' * 5); "
                            "sys.stdout.flush(); time.sleep(60)"
                        ),
                    ),
                    cwd=Path(directory),
                    environment=dict(os.environ),
                    timeout=30,
                    max_output_bytes=4,
                )
        self.assertLess(time.monotonic() - started, TEARDOWN_BUDGET_SECONDS)

    def test_wall_clock_bounds_derive_from_runner_constants(self) -> None:
        # A literal bound drifts below the runner's own teardown constants and flakes on slow hosts.
        source = Path(__file__).read_text(encoding="utf-8")
        self.assertEqual(literal_wall_clock_bounds(source), [])
        planted = (
            "self.assertLess(time.monotonic() - started, 3)",
            "self.assertLess((time.monotonic() - started), 3)",
            "self.assertLessEqual(time.monotonic() - started, 2 + 1.5)",
            "self.assertGreater(3, time.monotonic() - started)",
        )
        for line in planted:
            with self.subTest(line=line):
                self.assertEqual(literal_wall_clock_bounds(line), [1])
        derived = "self.assertLess(time.monotonic() - started, TEARDOWN_BUDGET_SECONDS)"
        self.assertEqual(literal_wall_clock_bounds(derived), [])

    def test_process_output_bounds_pipe_inheriting_descendant(self) -> None:
        runner = portability.ProcessRunner()
        started = time.monotonic()
        with tempfile.TemporaryDirectory() as directory:
            with held_pipes(Path(directory)) as script:
                with self.assertRaisesRegex(portability.PortabilityError, "output pipes remained open"):
                    output_capped(runner, script, Path(directory))
        self.assertLess(time.monotonic() - started, TEARDOWN_BUDGET_SECONDS)

    def test_process_output_pipe_detection_survives_runner_stall(self) -> None:
        # Exceeds PROCESS_PIPE_JOIN_SECONDS (1.0 s) so a 1 s timer-bounded hold would already exit.
        STALL = 1.5
        original = portability._join_threads
        first_call = [True]

        def stalled_join(threads: list[portability.threading.Thread], timeout: float) -> bool:
            if first_call[0]:
                first_call[0] = False
                time.sleep(STALL)
            return original(threads, timeout)

        runner = portability.ProcessRunner()
        started = time.monotonic()
        with tempfile.TemporaryDirectory() as directory:
            with held_pipes(Path(directory)) as script:
                with (
                    mock.patch.object(portability, "_join_threads", side_effect=stalled_join),
                    self.assertRaisesRegex(portability.PortabilityError, "output pipes remained open"),
                ):
                    output_capped(runner, script, Path(directory))
        self.assertLess(time.monotonic() - started, TEARDOWN_BUDGET_SECONDS + STALL)

    def test_pipe_holder_exits_when_directory_vanishes_before_release(self) -> None:
        with tempfile.TemporaryDirectory() as witness:
            held = tempfile.mkdtemp()
            self.addCleanup(shutil.rmtree, held, ignore_errors=True)
            hold = Path(held) / "hold"
            hold.touch()
            released = Path(witness) / "released"
            subprocess.run(  # noqa: S603 - fixed interpreter runs a test-built script. # nosec B603
                (sys.executable, "-c", pipe_holding_parent(hold, released)),
                stdin=subprocess.DEVNULL,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=30,
                check=True,
            )
            # Stand in for TemporaryDirectory cleanup winning the race before an explicit release.
            shutil.rmtree(held)
            self.assertTrue(await_release(released), "grandchild kept holding after its directory vanished")

    @skipUnless(os.name == "posix", "process groups are POSIX")
    def test_boundary_process_group_signal_refuses_unbounded_targets(self) -> None:
        refused = (0, 1, -5, True, os.getpgrp(), mock.MagicMock(), None)
        with (
            mock.patch.object(portability.os, "killpg") as killpg,
            mock.patch.object(portability.time, "sleep"),
        ):
            for pid in refused:
                with self.subTest(pid=pid):
                    failures = portability._terminate_posix_process_group(mock.Mock(pid=pid))
                    self.assertEqual(len(failures), 1)
            killpg.assert_not_called()
            # pid 2 is never signalled for real: os.killpg is the mock above.
            self.assertEqual(portability._terminate_posix_process_group(mock.Mock(pid=2)), [])
        self.assertEqual([call.args[0] for call in killpg.call_args_list], [2, 2])

    def test_positive_every_module_runs_all_three_phases(self) -> None:
        manifests = ("go.mod", "nested/tool/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            runner = FakeRunner(manifests)
            summary = verify_quiet(root, runner)
        self.assertEqual(summary, portability.Summary(modules=2, packages=2, phases=6))
        phase_commands = [argv for _, argv in runner.commands if argv[0] == "go"]
        self.assertEqual(
            phase_commands,
            [
                argv
                for _ in manifests
                for argv in (
                    ("go", "mod", "download"),
                    ("go", "list", "./..."),
                    *(phase_argv for _, phase_argv in portability.PHASES),
                )
            ],
        )

    def test_positive_untracked_snapshots_surround_module_phases(self) -> None:
        manifests = ("go.mod", "nested/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            # The driver runs git on the resolved root (8.3 names on Windows, /private on macOS).
            resolved = root.resolve(strict=True)
            runner = FakeRunner(manifests)
            summary = verify_quiet(root, runner)
        self.assertEqual(summary.modules, 2)
        snapshot = (resolved, ("git", "-C", str(resolved), "ls-files", "-z", "--others", "--exclude-standard"))
        trace = [
            entry
            for entry in runner.commands
            if entry == snapshot or entry[1][:2] in PHASE_HEADS | {("go", "mod"), ("go", "list")}
        ]
        modules = [resolved.joinpath(*manifest.split("/")[:-1]) for manifest in manifests]
        # Each snapshot follows its own module's phases, so a later module cannot hide earlier output.
        expected = [snapshot] + [
            step
            for module in modules
            for step in [
                (module, ("go", "mod", "download")),
                (module, ("go", "list", "./...")),
                *((module, argv) for _, argv in portability.PHASES),
                snapshot,
            ]
        ]
        self.assertEqual(trace, expected)

    def test_negative_build_creating_untracked_path_fails(self) -> None:
        manifests = ("go.mod",)
        created = "scripts/ci/cmd/sample/sample"
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            runner = FakeRunner(manifests, created_after_build=(created,))
            with self.assertRaisesRegex(portability.PortabilityError, re.escape(created)) as failure:
                verify_quiet(root, runner)
        self.assertIn(".: module phases left 1 new untracked", str(failure.exception))

    def test_boundary_existing_untracked_tolerated_and_new_paths_capped(self) -> None:
        manifests = ("go.mod",)
        created = tuple(f"output-{index}" for index in reversed(range(6)))
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            self.assertEqual(verify_quiet(root, FakeRunner(manifests)).modules, 1)
            runner = FakeRunner(manifests, created_after_build=created)
            with self.assertRaises(portability.PortabilityError) as failure:
                verify_quiet(root, runner)
        self.assertEqual(
            str(failure.exception),
            f".: module phases left 6 new untracked, non-ignored path(s): {sorted(created)[:5]!r}",
        )

    def test_negative_empty_discovery_fails_closed(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            runner = FakeRunner(())
            with self.assertRaisesRegex(portability.PortabilityError, "expected 1..64"):
                verify_quiet(Path(directory), runner)

    def test_positive_deleted_manifest_is_ignored(self) -> None:
        manifests = ("go.mod", "retired/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, ("go.mod",))
            runner = FakeRunner(manifests, deleted_manifests=("retired/go.mod",))
            summary = verify_quiet(root, runner)
        self.assertEqual(summary, portability.Summary(modules=1, packages=1, phases=3))

    def test_negative_unknown_deleted_manifest_fails_closed(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, ("go.mod",))
            runner = FakeRunner(("go.mod",), deleted_manifests=("unknown/go.mod",))
            with self.assertRaisesRegex(portability.PortabilityError, "unknown path"):
                verify_quiet(root, runner)

    def test_boundary_module_limit_accepts_64_and_rejects_65(self) -> None:
        accepted = ("go.mod", *(f"module-{index:02d}/go.mod" for index in range(63)))
        rejected = (*accepted, "module-63/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, rejected)
            summary = verify_quiet(root, FakeRunner(accepted))
            with self.assertRaisesRegex(portability.PortabilityError, "expected 1..64"):
                verify_quiet(root, FakeRunner(rejected))
        self.assertEqual(summary.modules, portability.MAX_MODULES)

    def test_negative_root_module_is_mandatory(self) -> None:
        manifests = ("nested/go.mod",)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            with self.assertRaisesRegex(portability.PortabilityError, "lacks root go.mod"):
                verify_quiet(root, FakeRunner(manifests))

    def test_negative_zero_packages_cannot_report_green(self) -> None:
        manifests = ("go.mod",)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            runner = FakeRunner(manifests, packages=b"")
            with self.assertRaisesRegex(portability.PortabilityError, "expected 1..512"):
                verify_quiet(root, runner)
        phase_commands = [argv for _, argv in runner.commands if argv[0] == "go"]
        self.assertEqual(phase_commands, [("go", "mod", "download"), ("go", "list", "./...")])

    def test_download_modules_succeeds_first_attempt(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            runner = FakeRunner(("go.mod",), download_failures=0)
            with mock.patch.object(portability.time, "sleep") as sleep:
                attempt = portability.download_modules(module, runner, {"GOFLAGS": "-mod=readonly"})
        self.assertEqual(attempt, 1)
        self.assertEqual(runner.commands, [(module, ("go", "mod", "download"))])
        sleep.assert_not_called()

    def test_download_modules_recovers_after_first_pause(self) -> None:
        """Recover on the second attempt after one pause and report that delay."""
        first_delay = portability.DOWNLOAD_RETRY_DELAYS_SECONDS[0]
        stdout = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            runner = FakeRunner(("go.mod",), download_failures=1)
            with (
                mock.patch.object(portability.time, "sleep") as sleep,
                contextlib.redirect_stdout(stdout),
            ):
                attempt = portability.download_modules(
                    module, runner, {"GOFLAGS": "-mod=readonly"}
                )
        self.assertEqual(attempt, 2)
        self.assertEqual(runner.commands, [(module, ("go", "mod", "download"))] * 2)
        self.assertEqual(sleep.call_args_list, [mock.call(first_delay)])
        self.assertEqual(
            stdout.getvalue().splitlines(),
            [
                f"    download attempt 1/{portability.DOWNLOAD_ATTEMPTS} failed; retrying in {first_delay}s"
            ],
        )

    def test_download_modules_recovers_on_last_attempt(self) -> None:
        """Recover on the final attempt after sleeping through every configured delay in order."""
        failures = portability.DOWNLOAD_ATTEMPTS - 1
        stdout = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            runner = FakeRunner(("go.mod",), download_failures=failures)
            try:
                with (
                    mock.patch.object(portability.time, "sleep") as sleep,
                    contextlib.redirect_stdout(stdout),
                ):
                    attempt = portability.download_modules(
                        module, runner, {"GOFLAGS": "-mod=readonly"}
                    )
            except portability.PortabilityError as error:
                self.fail(f"download_modules did not recover on final attempt: {error}")
        self.assertIsInstance(portability.DOWNLOAD_RETRY_DELAYS_SECONDS, tuple)
        self.assertEqual(
            portability.DOWNLOAD_ATTEMPTS,
            len(portability.DOWNLOAD_RETRY_DELAYS_SECONDS) + 1,
        )
        self.assertEqual(attempt, portability.DOWNLOAD_ATTEMPTS)
        self.assertEqual(
            runner.commands,
            [(module, ("go", "mod", "download"))] * portability.DOWNLOAD_ATTEMPTS,
        )
        self.assertEqual(
            sleep.call_args_list,
            [mock.call(delay) for delay in portability.DOWNLOAD_RETRY_DELAYS_SECONDS],
        )
        self.assertEqual(
            stdout.getvalue().splitlines(),
            [
                f"    download attempt {index}/{portability.DOWNLOAD_ATTEMPTS} failed; retrying in {delay}s"
                for index, delay in enumerate(
                    portability.DOWNLOAD_RETRY_DELAYS_SECONDS, start=1
                )
            ],
        )

    def test_download_modules_fails_after_all_attempts(self) -> None:
        """Fail after all attempts with every retry delay used once and no pause after the final failure."""
        attempts = portability.DOWNLOAD_ATTEMPTS
        stdout = io.StringIO()
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            runner = FakeRunner(("go.mod",), download_failures=attempts)
            with (
                mock.patch.object(portability.time, "sleep") as sleep,
                contextlib.redirect_stdout(stdout),
                self.assertRaisesRegex(
                    portability.PortabilityError,
                    f"failed after {attempts} attempts",
                ),
            ):
                portability.download_modules(module, runner, {"GOFLAGS": "-mod=readonly"})
        download_commands = [
            argv for _, argv in runner.commands if argv == ("go", "mod", "download")
        ]
        self.assertEqual(len(download_commands), attempts)
        self.assertEqual(
            sleep.call_args_list,
            [mock.call(delay) for delay in portability.DOWNLOAD_RETRY_DELAYS_SECONDS],
        )
        self.assertEqual(
            stdout.getvalue().splitlines(),
            [
                f"    download attempt {index}/{attempts} failed; retrying in {delay}s"
                for index, delay in enumerate(
                    portability.DOWNLOAD_RETRY_DELAYS_SECONDS, start=1
                )
            ],
        )

    def test_download_modules_retry_delays_grow_and_span_two_minutes(self) -> None:
        """Require retry pauses to grow strictly and total at least 120 seconds."""
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory)
            runner = FakeRunner(("go.mod",), download_failures=portability.DOWNLOAD_ATTEMPTS)
            with (
                mock.patch.object(portability.time, "sleep") as sleep,
                contextlib.redirect_stdout(io.StringIO()),
                self.assertRaises(portability.PortabilityError),
            ):
                portability.download_modules(module, runner, {"GOFLAGS": "-mod=readonly"})
        pauses = [call.args[0] for call in sleep.call_args_list]
        self.assertGreaterEqual(len(pauses), 2)
        self.assertGreater(pauses[0], 0)
        for index in range(len(pauses) - 1):
            self.assertLess(pauses[index], pauses[index + 1])
        self.assertGreaterEqual(sum(pauses), 120)

    def test_verify_repository_stops_before_build_when_download_fails(self) -> None:
        """Stop repository verification before build after exhausting module download retries."""
        manifests = ("go.mod", "nested/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            runner = FakeRunner(manifests, download_failures=portability.DOWNLOAD_ATTEMPTS)
            with (
                mock.patch.object(portability.time, "sleep") as sleep,
                self.assertRaisesRegex(
                    portability.PortabilityError,
                    f"failed after {portability.DOWNLOAD_ATTEMPTS} attempts",
                ),
            ):
                verify_quiet(root, runner)
        self.assertEqual(
            sleep.call_args_list,
            [mock.call(delay) for delay in portability.DOWNLOAD_RETRY_DELAYS_SECONDS],
        )
        build_commands = [argv for _, argv in runner.commands if argv == ("go", "build", "./...")]
        self.assertEqual(build_commands, [])

    def _assert_download_changes_metadata(self, module: Path, runner: FakeRunner) -> None:
        """Require download_modules to refuse changed metadata after one download command."""
        with self.assertRaisesRegex(portability.PortabilityError, "changed go.mod or go.sum"):
            portability.download_modules(module, runner, {"GOFLAGS": "-mod=readonly"})
        self.assertEqual(runner.commands, [(module, ("go", "mod", "download"))])

    def test_download_modules_rejects_repaired_go_sum(self) -> None:
        with scratch_module(go_sum=True) as module:
            runner = FakeRunner(("go.mod",), download_writes="example.test/dep v1.0.0/go.mod h1:x=\n")
            self._assert_download_changes_metadata(module, runner)

    def test_download_modules_rejects_created_go_sum(self) -> None:
        with scratch_module() as module:
            runner = FakeRunner(("go.mod",), download_writes="example.test/dep v1.0.0/go.mod h1:x=\n")
            self._assert_download_changes_metadata(module, runner)

    def test_download_modules_rejects_metadata_written_by_failed_attempt(self) -> None:
        with scratch_module(go_sum=True) as module:
            runner = FakeRunner(
                ("go.mod",),
                download_failures=portability.DOWNLOAD_ATTEMPTS,
                download_failure_writes="example.test/dep v1.0.0/go.mod h1:x=\n",
            )
            with (
                mock.patch.object(portability.time, "sleep") as sleep,
                self.assertRaisesRegex(
                    portability.PortabilityError, "changed go.mod or go.sum"
                ) as failure,
            ):
                portability.download_modules(module, runner, {"GOFLAGS": "-mod=readonly"})
        self.assertEqual(runner.download_calls, 1)
        sleep.assert_not_called()
        self.assertIsInstance(failure.exception.__cause__, portability.PortabilityError)
        self.assertIn("injected download failure", str(failure.exception.__cause__))

    def test_verify_repository_stops_before_build_when_download_repairs_metadata(self) -> None:
        manifests = ("go.mod", "nested/go.mod")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            runner = FakeRunner(
                manifests,
                download_writes="example.test/dep v1.0.0/go.mod h1:x=\n",
            )
            with self.assertRaisesRegex(
                portability.PortabilityError,
                "changed go.mod or go.sum",
            ):
                verify_quiet(root, runner)
        build_commands = [argv for _, argv in runner.commands if argv == ("go", "build", "./...")]
        self.assertEqual(build_commands, [])

    def test_negative_phase_failure_is_not_hidden(self) -> None:
        manifests = ("go.mod",)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, manifests)
            with self.assertRaisesRegex(portability.PortabilityError, "injected vet failure"):
                verify_quiet(root, FakeRunner(manifests, fail_phase="vet"))

    def test_negative_ambiguous_windows_paths_are_rejected(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            create_repository(root, ("go.mod",))
            for invalid_path in ("nested\\tool\\go.mod", "C:/tool/go.mod"):
                with self.subTest(path=invalid_path):
                    manifests = ("go.mod", invalid_path)
                    with self.assertRaisesRegex(
                        portability.PortabilityError, "unsupported Go module path"
                    ):
                        verify_quiet(root, FakeRunner(manifests))

    def _assert_windows_pact_link_contract(self, workflow: str) -> None:
        """Pin explicit ARM64 linking and the unchanged amd64 library search path."""
        install = workflow.split("name: Install verified Pact FFI on Windows\n", 1)[1]
        install = install.split("\n      - name:", 1)[0]
        expected = """          if ($env:RUNNER_ARCH -eq 'ARM64') {
            "CGO_LDFLAGS=-L$pactDir -lpact_ffi" | Out-File -FilePath $env:GITHUB_ENV -Encoding utf8 -Append
          } else {
            "CGO_LDFLAGS=-L$pactDir" | Out-File -FilePath $env:GITHUB_ENV -Encoding utf8 -Append
          }"""
        self.assertIn(expected, install)

    def test_workflow_uses_pinned_three_platform_matrix(self) -> None:
        """Pin the portability matrix, its actions and the cached Pact FFI install path."""
        workflow = (ROOT / ".github" / "workflows" / "portability.yml").read_text(
            encoding="utf-8"
        )
        required = (
            "fail-fast: false",
            "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1",
            "uses: ./.github/actions/setup-go",
            "actions/setup-python@6d4fd22b20465ccc0f7354476588e8df7c9ca0e0",
            'pact_dir="${RUNNER_TEMP}/pact-ffi"',
            'install -d -m 0700 "$pact_dir"',
            'python -B scripts/ci/pact_ffi.py --cache-dir .workingdir/cache/pact-ffi --lib-dir "$pact_dir"',
            'PACT_GO_LIB_DOWNLOAD_PATH=$pact_dir',
            'CGO_LDFLAGS=-L$pact_dir -Wl,-rpath,$pact_dir',
            "$pactDir = Join-Path $env:RUNNER_TEMP 'pact-ffi'",
            "python -B scripts/ci/pact_ffi.py --cache-dir .workingdir/cache/pact-ffi --lib-dir $pactDir",
            "CGO_LDFLAGS=-L$pactDir",
            '"CGO_LDFLAGS=-L$pactDir -lpact_ffi"',
            "python -B scripts/ci/portability_test.py",
            "run: bash scripts/ci/release-depth-evidence_test.sh",
            "run: bash scripts/ci/publish-core-release_test.sh",
            "uses: ./.github/actions/install-cgo-libs",
            "python -B scripts/ci/portability.py",
            "first hosted green",
        )
        for fragment in required:
            with self.subTest(fragment=fragment):
                self.assertIn(fragment, workflow)
        self._assert_windows_pact_link_contract(workflow)
        # Name-runner pairings: a renamed matrix entry stops emitting the required context.
        pairs = (
            ("Linux", "ubuntu-26.04"),
            ("Linux arm64", "ubuntu-26.04-arm"),
            ("macOS", "macos-26"),
            ("macOS Intel", "macos-15-intel"),
            ("Windows", "windows-2025"),
        )
        for name, runner in pairs:
            with self.subTest(name=name, runner=runner):
                self.assertRegex(
                    workflow,
                    rf"(?m)^ +- name: {re.escape(name)}\n +runner: {re.escape(runner)}$",
                )
        assert_blocking_arm64_leg(self, workflow)
        self.assertIn("&portability-steps", workflow)
        # main requires the matrix contexts; without this trigger the merge queue waits for them forever.
        self.assertRegex(workflow, r"(?m)^  merge_group:$")
        # A floating label moves to the next system image without a reviewed change.
        self.assertNotRegex(workflow, r"runner:\s*\S*-latest")
        self.assertNotIn("pact-go/v2 install", workflow)
        self.assertNotIn("--lib-dir /tmp", workflow)
        self.assertLess(
            workflow.index("Verify portability driver policy"),
            workflow.index("Install verified Pact FFI"),
        )

    def test_windows_arm64_pact_link_rejects_missing_library_flag(self) -> None:
        """Reject removal of the explicit Pact FFI link flag from the ARM64 branch."""
        workflow = (ROOT / ".github/workflows/portability.yml").read_text(
            encoding="utf-8"
        )
        mutant = workflow.replace(" -lpact_ffi", "", 1)
        self.assertNotEqual(mutant, workflow)
        with self.assertRaises(AssertionError):
            self._assert_windows_pact_link_contract(mutant)

    def test_workflow_install_steps_use_runner_temp(self) -> None:
        """Require every Unix install step to use RUNNER_TEMP and Windows to use env:RUNNER_TEMP."""
        workflows = (
            ROOT / ".github" / "workflows" / "ci.yml",
            ROOT / ".github" / "workflows" / "portability.yml",
        )
        install_steps = 0
        for path in workflows:
            text = workflow_aliases.expand_text(path)
            steps = re.split(r"(?m)^ {6}- ", text)
            for step in steps:
                if "scripts/ci/pact_ffi.py" not in step or "--lib-dir" not in step:
                    continue
                install_steps += 1
                if "shell: pwsh" in step:
                    self.assertIn("Join-Path $env:RUNNER_TEMP 'pact-ffi'", step)
                else:
                    self.assertIn('pact_dir="${RUNNER_TEMP}/pact-ffi"', step)
        self.assertEqual(install_steps, 4)


# Bounded download loop the Windows arm64 install step must keep verbatim.
LLVM_MINGW_RETRY = """foreach ($attempt in 1..3) {
              try {
                Invoke-WebRequest -Uri $url -OutFile $archive -ConnectionTimeoutSeconds 30 -OperationTimeoutSeconds 300
                break
              } catch {
                if (Test-Path -LiteralPath $archive) { Remove-Item -LiteralPath $archive -Force }
                if ($attempt -eq 3) { throw }
                Start-Sleep -Seconds (10 * $attempt)
              }
            }"""

class WindowsARM64ToolchainTests(TestCase):
    def setUp(self) -> None:
        self.workflow = workflow_aliases.expand_text(ROOT / ".github/workflows/portability.yml")

    def _toolchain_steps(self, workflow: str) -> tuple[str, str, str]:
        names = (
            "Resolve llvm-mingw archive pin on Windows arm64",
            "Cache llvm-mingw archive on Windows arm64",
            "Install pinned llvm-mingw on Windows arm64",
        )
        steps = re.split(r"(?m)^ {6}- ", workflow)
        selected = []
        for name in names:
            matches = [step for step in steps if step.startswith(f"name: {name}\n")]
            self.assertEqual(len(matches), 1, f"missing or duplicate toolchain step: {name}")
            step = matches[0]
            self.assertIn("if: runner.os == 'Windows' && runner.arch == 'ARM64' && env.CI_GATED != 'skip'", step)
            selected.append(step)
        return selected[0], selected[1], selected[2]

    def _assert_toolchain_contract(self, workflow: str) -> None:
        resolve, cache, install = self._toolchain_steps(workflow)
        self.assertIn("set -euo pipefail", resolve)
        self.assertIn(". tools/tool-versions.env", resolve)
        self.assertIn('"$LLVM_MINGW_VERSION" =~ ^[0-9]{8}$', resolve)
        self.assertIn('"$LLVM_MINGW_UCRT_AARCH64_SHA256" =~ ^[0-9a-f]{64}$', resolve)
        self.assertIn('"$LLVM_MINGW_UCRT_AARCH64_SHA256" >> "$GITHUB_OUTPUT"', resolve)
        self.assertIn("actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9 # v6.1.0", cache)
        self.assertIn("path: .workingdir/cache/llvm-mingw", cache)
        self.assertIn("key: llvm-mingw-${{ runner.os }}-${{ runner.arch }}-${{ steps.llvm-mingw-pin.outputs.sha256 }}", cache)
        self.assertIn("shell: pwsh", install)
        self.assertIn("timeout-minutes: 18", install)
        self.assertIn("$ErrorActionPreference = 'Stop'", install)
        self.assertIn("LLVM_MINGW_VERSION: ${{ steps.llvm-mingw-pin.outputs.version }}", install)
        self.assertIn("LLVM_MINGW_UCRT_AARCH64_SHA256: ${{ steps.llvm-mingw-pin.outputs.sha256 }}", install)
        self.assertIn('-ConnectionTimeoutSeconds 30 -OperationTimeoutSeconds 300', install)
        self.assertIn(LLVM_MINGW_RETRY, install)
        guard = "if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $env:LLVM_MINGW_UCRT_AARCH64_SHA256) {\n            throw 'llvm-mingw archive digest mismatch'\n          }"
        self.assertIn(guard, install)
        self.assertLess(install.index(LLVM_MINGW_RETRY), install.index(guard))
        extraction = "Expand-Archive -LiteralPath $archive -DestinationPath $destination"
        self.assertLess(install.index(guard), install.index(extraction))
        self.assertLess(install.index(extraction), install.index("$env:GITHUB_PATH"))
        self.assertIn("$env:CC = 'aarch64-w64-mingw32-clang'", install)
        self.assertIn("$env:CXX = 'aarch64-w64-mingw32-clang++'", install)
        self.assertIn('"CC=$env:CC", "CXX=$env:CXX" | Out-File -FilePath $env:GITHUB_ENV', install)
        self.assertIn('& (Join-Path $bin "$env:CC.exe") --version', install)
        self.assertIn("if ($LASTEXITCODE -ne 0) { throw 'llvm-mingw compiler version check failed' }", install)
        self.assertLess(workflow.index(resolve), workflow.index(cache))
        self.assertLess(workflow.index(cache), workflow.index(install))
        self.assertLess(workflow.index(install), workflow.index("name: Install verified Pact FFI on Windows"))
        self.assertIn("    steps: &portability-steps", workflow)
        assert_blocking_arm64_leg(self, workflow)

    def test_windows_arm64_toolchain_is_pinned_verified_and_scoped(self) -> None:
        self._assert_toolchain_contract(self.workflow)

    def test_windows_arm64_toolchain_rejects_nonblocking_arm64_job(self) -> None:
        """Reject continue-on-error on the Windows arm64 job."""
        marker = "    steps: *portability-steps"
        mutant = self.workflow.replace(
            marker, "    continue-on-error: true\n" + marker, 1
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_nonblocking_matrix_job(self) -> None:
        """Reject continue-on-error elsewhere in the portability workflow."""
        marker = "  portability:\n"
        mutant = self.workflow.replace(
            marker, marker + "    continue-on-error: true\n", 1
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_nonblocking_step_first_key(self) -> None:
        """Reject continue-on-error as the shared build step's first key."""
        marker = "      - name: Build, vet, and short-test every Go module\n"
        mutant = self.workflow.replace(
            marker,
            "      - continue-on-error: true\n        name: Build, vet, and short-test every Go module\n",
            1,
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_nonblocking_quoted_key(self) -> None:
        """Reject a quoted continue-on-error key on the Windows arm64 job."""
        marker = "    steps: *portability-steps"
        mutant = self.workflow.replace(
            marker, '    "continue-on-error": true\n' + marker, 1
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_job_accepts_reordered_fields(self) -> None:
        """Accept reordered job fields and an additional environment mapping."""
        mutant = self.workflow.replace(
            "    runs-on: windows-11-arm\n    timeout-minutes: 90\n",
            "    timeout-minutes: 90\n    runs-on: windows-11-arm\n",
            1,
        ).replace(
            "    steps: *portability-steps",
            "    env:\n      GOFLAGS: -mod=readonly\n    steps: *portability-steps",
            1,
        )
        self.assertNotEqual(mutant, self.workflow)
        self._assert_toolchain_contract(mutant)

    def test_windows_arm64_job_rejects_wrong_runner(self) -> None:
        """Reject a Windows arm64 job assigned to the wrong runner."""
        mutant = self.workflow.replace("    runs-on: windows-11-arm\n", "    runs-on: windows-latest\n", 1)
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_job_rejects_duplicate_job(self) -> None:
        """Reject repeated Windows arm64 job blocks."""
        job = self.workflow[self.workflow.index("  portability-windows-arm64:\n") :]
        mutant = self.workflow + "\n" + job + job
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_missing_digest_check(self) -> None:
        marker = "if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $env:LLVM_MINGW_UCRT_AARCH64_SHA256) {"
        mutant = self.workflow.replace(marker, "if ($false) {", 1)
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_single_download(self) -> None:
        marker = "            " + LLVM_MINGW_RETRY
        single = "            Invoke-WebRequest -Uri $url -OutFile $archive -ConnectionTimeoutSeconds 30 -OperationTimeoutSeconds 300"
        mutant = self.workflow.replace(marker, single, 1)
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_retry_contract_drift(self) -> None:
        mutations = (
            ("foreach ($attempt in 1..3)", "foreach ($attempt in 1..4)"),
            ("                break\n", ""),
            ("if (Test-Path -LiteralPath $archive) { Remove-Item -LiteralPath $archive -Force }", ""),
            ("if ($attempt -eq 3) { throw }", ""),
            ("Start-Sleep -Seconds (10 * $attempt)", "Start-Sleep -Seconds 10"),
            ("-ConnectionTimeoutSeconds 30 -OperationTimeoutSeconds 300", "-ConnectionTimeoutSeconds 60"),
            ("timeout-minutes: 18", "timeout-minutes: 10"),
        )
        for marker, replacement in mutations:
            with self.subTest(marker=marker):
                mutant = self.workflow.replace(marker, replacement, 1)
                self.assertNotEqual(mutant, self.workflow)
                with self.assertRaises(AssertionError):
                    self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_download_after_digest_guard(self) -> None:
        marker = """          if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() -ne $env:LLVM_MINGW_UCRT_AARCH64_SHA256) {
            throw 'llvm-mingw archive digest mismatch'
          }
"""
        mutant = self.workflow.replace(marker, "", 1).replace(
            "          if (-not (Test-Path -LiteralPath $archive)) {",
            marker + "          if (-not (Test-Path -LiteralPath $archive)) {", 1,
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_missing_arm64_gate(self) -> None:
        for name in ("Resolve llvm-mingw archive pin", "Cache llvm-mingw archive", "Install pinned llvm-mingw"):
            with self.subTest(step=name):
                marker = f"name: {name} on Windows arm64\n        if: runner.os == 'Windows' && runner.arch == 'ARM64' &&"
                mutant = self.workflow.replace(marker, marker.replace(" && runner.arch == 'ARM64'", ""), 1)
                self.assertNotEqual(mutant, self.workflow)
                with self.assertRaises(AssertionError):
                    self._assert_toolchain_contract(mutant)

    def test_windows_arm64_toolchain_rejects_extraction_before_verification(self) -> None:
        marker = "          Expand-Archive -LiteralPath $archive -DestinationPath $destination\n"
        mutant = self.workflow.replace(marker, "", 1).replace(
            "          if ((Get-FileHash", marker + "          if ((Get-FileHash", 1
        )
        self.assertNotEqual(mutant, self.workflow)
        with self.assertRaises(AssertionError):
            self._assert_toolchain_contract(mutant)


def retry_fixture() -> tuple[bytes, bytes, pact_ffi.Asset]:
    """Return a payload, its gzip archive and the asset that pins that archive."""
    payload = b"verified pact ffi"
    compressed = gzip.compress(payload)
    asset = pact_ffi.Asset(
        filename="fixture.so.gz",
        sha256=hashlib.sha256(compressed).hexdigest(),
        library="libpact_ffi.so",
    )
    return payload, compressed, asset


def verified_archive() -> tuple[bytes, pact_ffi.Asset]:
    """Return a gzip archive and the asset pinned to its digest."""
    compressed = gzip.compress(b"verified pact ffi")
    asset = pact_ffi.Asset(
        filename="fixture.so.gz",
        sha256=hashlib.sha256(compressed).hexdigest(),
        library="libpact_ffi.so",
    )
    return compressed, asset


def plant_cached_archive(root: Path, asset: pact_ffi.Asset) -> Path:
    """Put wrong bytes where the cache keeps asset and return the cache directory."""
    cache_dir = root / "cache"
    cache_dir.mkdir(parents=True, exist_ok=True)
    pact_ffi.cached_archive_path(asset, cache_dir).write_bytes(gzip.compress(b"planted bytes"))
    return cache_dir


class PactFFIInstallerTests(TestCase):
    def test_asset_lock_covers_every_hosted_runner_architecture(self) -> None:
        expected = {
            (system_name, architecture)
            for system_name in ("Linux", "Darwin", "Windows")
            for architecture in ("x86_64", "aarch64")
        }
        self.assertEqual(set(pact_ffi.ASSETS), expected)
        for asset in pact_ffi.ASSETS.values():
            self.assertRegex(asset.sha256, r"^[a-f0-9]{64}$")

    def test_positive_verified_archive_installs_expected_library(self) -> None:
        payload, compressed, asset = retry_fixture()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            archive = root / asset.filename
            archive.write_bytes(compressed)
            installed = pact_ffi.extract_archive(archive, root, asset)
            self.assertEqual(installed.read_bytes(), payload)

    def test_negative_digest_mismatch_leaves_no_library(self) -> None:
        compressed = gzip.compress(b"attacker-controlled bytes")
        asset = pact_ffi.Asset(
            filename="fixture.so.gz",
            sha256="0" * 64,
            library="libpact_ffi.so",
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            archive = root / asset.filename
            archive.write_bytes(compressed)
            with self.assertRaisesRegex(pact_ffi.InstallError, "digest mismatch"):
                pact_ffi.extract_archive(archive, root, asset)
            self.assertFalse((root / asset.library).exists())

    def _cache_install(
        self,
        root: Path,
        asset: pact_ffi.Asset,
        payload: bytes,
        *,
        cache_dir: Path | None = None,
        library_dir: Path | None = None,
    ) -> Path:
        """Run install(cache_root=root) with cache_dir and library_dir on a Linux fixture asset."""
        cdir = cache_dir if cache_dir is not None else root / "cache"
        ldir = library_dir if library_dir is not None else root / "lib"
        with (
            mock.patch.object(pact_ffi.platform, "system", return_value="Linux"),
            mock.patch.object(pact_ffi, "select_asset", return_value=asset),
            mock.patch.object(
                pact_ffi.urllib.request, "urlopen", return_value=http_response(payload)
            ) as urlopen,
        ):
            library = pact_ffi.install(
                ROOT / "testutil/pact/go.mod",
                ldir,
                cache_dir=cdir,
                cache_root=root,
            )
        self.download_calls = urlopen.call_count
        return library

    def test_positive_cache_downloads_once_then_reuses_verified_archive(self) -> None:
        """Reuse verified archive in cache_dir and extract library into library_dir."""
        compressed, asset = verified_archive()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            cache_dir = root / "cache"
            library_dir = root / "lib"
            installed = self._cache_install(
                root, asset, compressed, cache_dir=cache_dir, library_dir=library_dir
            )
            self.assertEqual(installed.read_bytes(), b"verified pact ffi")
            self.assertEqual(installed.parent, library_dir)
            self.assertEqual(self.download_calls, 1)
            self.assertTrue(pact_ffi.cached_archive_path(asset, cache_dir).is_file())
            self.assertFalse(pact_ffi.cached_archive_path(asset, library_dir).exists())
            self.assertFalse((library_dir / asset.filename).exists())
            self._cache_install(
                root, asset, b"", cache_dir=cache_dir, library_dir=library_dir
            )
            self.assertEqual(self.download_calls, 0)

    def test_negative_planted_cached_archive_digest_mismatch_is_refused(self) -> None:
        """Reject cached archive whose digest does not match the pinned asset sha256."""
        good = gzip.compress(b"verified pact ffi")
        asset = pact_ffi.Asset(
            filename="fixture.so.gz",
            sha256=hashlib.sha256(good).hexdigest(),
            library="libpact_ffi.so",
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            cache_dir = plant_cached_archive(root, asset)
            with self.assertRaisesRegex(pact_ffi.InstallError, "digest mismatch"):
                self._cache_install(root, asset, good, cache_dir=cache_dir)
            self.assertFalse((root / "lib" / asset.library).exists())

    def test_negative_cache_download_digest_mismatch_keeps_nothing(self) -> None:
        """Ensure no artifact is kept in cache_dir or library_dir on digest mismatch."""
        asset = pact_ffi.Asset(
            filename="fixture.so.gz",
            sha256="0" * 64,
            library="libpact_ffi.so",
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with self.assertRaisesRegex(pact_ffi.InstallError, "digest mismatch"):
                self._cache_install(root, asset, gzip.compress(b"attacker bytes"))
            self.assertEqual(list((root / "cache").iterdir()), [])
            self.assertFalse((root / "lib").exists())

    def test_negative_rejected_cache_exits_with_error_code_three(self) -> None:
        """Return EXIT_ERROR when cached archive verification fails in main."""
        good = gzip.compress(b"verified pact ffi")
        asset = pact_ffi.Asset("fixture.so.gz", hashlib.sha256(good).hexdigest(), "libpact_ffi.so")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            cache_dir = plant_cached_archive(root, asset)
            argv = ["pact_ffi.py", "--cache-dir", str(cache_dir), "--lib-dir", str(root / "lib")]
            argv += ["--module", str(ROOT / "testutil/pact/go.mod")]
            with (
                mock.patch.object(pact_ffi.sys, "argv", argv),
                mock.patch.object(pact_ffi.Path, "cwd", return_value=root),
                mock.patch.object(pact_ffi.platform, "system", return_value="Linux"),
                mock.patch.object(pact_ffi, "select_asset", return_value=asset),
                contextlib.redirect_stderr(io.StringIO()),
            ):
                self.assertEqual(pact_ffi.main(), 3)

    def _retry_download(
        self,
        responses: list[object],
        *,
        directory: Path | None = None,
        asset: pact_ffi.Asset | None = None,
    ) -> tuple[int, list[float], str, Path | Exception]:
        """Execute download_archive with patched urlopen, sleep capture, and stderr capture."""
        target_asset = asset if asset is not None else retry_fixture()[2]
        if directory is None:
            directory = Path(self.enterContext(tempfile.TemporaryDirectory()))
        sleeps: list[float] = []
        stderr_buffer = io.StringIO()
        with (
            mock.patch.object(
                pact_ffi.urllib.request, "urlopen", side_effect=list(responses)
            ) as urlopen,
            mock.patch.object(pact_ffi, "SLEEP", side_effect=sleeps.append),
            contextlib.redirect_stderr(stderr_buffer),
        ):
            try:
                outcome: Path | Exception = pact_ffi.download_archive(
                    target_asset, directory
                )
            except Exception as error:
                outcome = error
            return urlopen.call_count, sleeps, stderr_buffer.getvalue(), outcome

    def test_positive_download_retry_succeeds_after_transient_timeouts(self) -> None:
        payload, compressed, asset = retry_fixture()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            responses = _transient_retry_responses(compressed)
            calls, sleeps, _stderr, outcome = self._retry_download(
                responses, directory=root, asset=asset
            )
            self.assertIsInstance(outcome, Path)
            self.assertTrue(outcome.is_file())
            installed = pact_ffi.extract_archive(outcome, root, asset)
            self.assertEqual(installed.read_bytes(), payload)
            self.assertEqual(calls, 3)
            self.assertEqual(sleeps, [2.0, 4.0])

    def test_negative_download_retry_exhausted_raises_install_error(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [TimeoutError("timed out")] * 3, directory=root
            )
            self.assertIsInstance(outcome, pact_ffi.InstallError)
            self.assertRegex(
                str(outcome),
                r"Pact FFI download failed after 3 attempts: timed out",
            )
            self.assertEqual(calls, 3)
            self.assertEqual(sleeps, [2.0, 4.0])
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_download_digest_mismatch_fails_at_once_without_retry(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [http_response(b"wrong bytes")], directory=root
            )
            self.assertIsInstance(outcome, pact_ffi.InstallError)
            self.assertRegex(str(outcome), "digest mismatch")
            self.assertEqual(calls, 1)
            self.assertEqual(len(sleeps), 0)
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_download_http_404_fails_at_once_without_retry(self) -> None:
        http_error = urllib.error.HTTPError(
            url="https://example.com/asset",
            code=404,
            msg="Not Found",
            hdrs={},
            fp=None,
        )
        self.addCleanup(http_error.close)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [http_error], directory=root
            )
            self.assertIsInstance(outcome, pact_ffi.InstallError)
            self.assertRegex(
                str(outcome),
                r"Pact FFI download failed: HTTP Error 404: Not Found",
            )
            self.assertEqual(calls, 1)
            self.assertEqual(len(sleeps), 0)
            self.assertEqual(list(root.iterdir()), [])

    def _assert_http_status_retried(self, code: int, msg: str) -> None:
        """Require one retry after HTTP `code`, then the served bytes on disk."""
        _, compressed, asset = retry_fixture()
        http_error = urllib.error.HTTPError(
            url="https://example.com/asset",
            code=code,
            msg=msg,
            hdrs={},
            fp=None,
        )
        self.addCleanup(http_error.close)
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [http_error, http_response(compressed)], directory=root, asset=asset
            )
            self.assertIsInstance(outcome, Path)
            self.assertTrue(outcome.is_file())
            self.assertEqual(outcome.read_bytes(), compressed)
            self.assertEqual(calls, 2)
            self.assertEqual(sleeps, [2.0])

    def test_boundary_download_http_503_retries_and_succeeds(self) -> None:
        self._assert_http_status_retried(503, "Service Unavailable")

    def test_boundary_download_http_408_retries_and_succeeds(self) -> None:
        self._assert_http_status_retried(408, "Request Timeout")

    def test_positive_download_connection_reset_retries_and_succeeds(self) -> None:
        _, compressed, asset = retry_fixture()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [ConnectionResetError("connection reset"), http_response(compressed)],
                directory=root,
                asset=asset,
            )
            self.assertIsInstance(outcome, Path)
            self.assertTrue(outcome.is_file())
            self.assertEqual(calls, 2)
            self.assertEqual(sleeps, [2.0])

    def test_negative_download_local_enospc_fails_at_once_without_retry(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, _stderr, outcome = self._retry_download(
                [OSError(errno.ENOSPC, "No space left on device")], directory=root
            )
            self.assertIsInstance(outcome, pact_ffi.InstallError)
            self.assertIn("No space left on device", str(outcome))
            self.assertEqual(calls, 1)
            self.assertEqual(len(sleeps), 0)
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_download_named_temporary_file_permission_error_fails_at_once(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with mock.patch.object(
                pact_ffi.tempfile,
                "NamedTemporaryFile",
                side_effect=PermissionError("permission denied"),
            ) as mock_tempfile:
                calls, sleeps, _stderr, outcome = self._retry_download([], directory=root)
            self.assertIsInstance(outcome, (pact_ffi.InstallError, OSError))
            self.assertEqual(mock_tempfile.call_count, 1)
            self.assertEqual(len(sleeps), 0)
            self.assertEqual(calls, 0)
            self.assertEqual(list(root.iterdir()), [])

    def _assert_two_retry_warnings(self, stderr_text: str, calls: int, sleeps: list[float]) -> None:
        """Require three calls, two backoffs and one warning for each retried attempt."""
        lines = [line for line in stderr_text.splitlines() if line]
        self.assertEqual(len(lines), 2)
        self.assertTrue(lines[0].startswith("pact-ffi: download attempt 1/3 failed:"))
        self.assertTrue(lines[1].startswith("pact-ffi: download attempt 2/3 failed:"))
        self.assertEqual(calls, 3)
        self.assertEqual(sleeps, [2.0, 4.0])

    def test_positive_download_retry_stderr_reports_intermediate_attempts(self) -> None:
        _, compressed, asset = retry_fixture()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            responses = _transient_retry_responses(compressed)
            calls, sleeps, stderr_text, outcome = self._retry_download(
                responses, directory=root, asset=asset
            )
            self.assertIsInstance(outcome, Path)
            self._assert_two_retry_warnings(stderr_text, calls, sleeps)

    def test_negative_download_retry_exhausted_stderr_has_no_warning_after_last_attempt(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            calls, sleeps, stderr_text, outcome = self._retry_download(
                [TimeoutError("timed out")] * 3, directory=root
            )
            self.assertIsInstance(outcome, pact_ffi.InstallError)
            self._assert_two_retry_warnings(stderr_text, calls, sleeps)
            self.assertEqual(list(root.iterdir()), [])

    def test_unit_is_transient_download_error_table(self) -> None:
        """Classify each error class and HTTP status against the retry allow-list."""
        def make_http_error(code: int) -> urllib.error.HTTPError:
            err = urllib.error.HTTPError(
                url="https://example.com/asset",
                code=code,
                msg="error",
                hdrs={},
                fp=None,
            )
            self.addCleanup(err.close)
            return err

        cases: list[tuple[BaseException, bool]] = [
            (make_http_error(408), True),
            (make_http_error(429), True),
            (make_http_error(500), True),
            (make_http_error(503), True),
            (make_http_error(400), False),
            (make_http_error(403), False),
            (make_http_error(404), False),
            (urllib.error.URLError("connection refused"), True),
            (TimeoutError("timed out"), True),
            (ConnectionResetError("connection reset"), True),
            (http.client.IncompleteRead(b""), True),
            (OSError(errno.ENOSPC, "No space left on device"), False),
            (PermissionError("permission denied"), False),
            (FileNotFoundError("file not found"), False),
        ]
        for error, expected in cases:
            with self.subTest(error=error, expected=expected):
                self.assertIs(pact_ffi.is_transient_download_error(error), expected)

    def test_workflow_pact_ffi_install_steps_preceded_by_cache(self) -> None:
        """Require a matching pinned cache step before every Pact FFI install step."""
        workflows = (
            ROOT / ".github" / "workflows" / "ci.yml",
            ROOT / ".github" / "workflows" / "portability.yml",
        )
        total_pact_steps = 0
        cache_action = "actions/cache@55cc8345863c7cc4c66a329aec7e433d2d1c52a9"
        cache_path = ".workingdir/cache/pact-ffi"
        cache_key = "pact-ffi-${{ runner.os }}-${{ runner.arch }}-${{ steps.pact-ffi-asset.outputs.sha256 }}"
        for path in workflows:
            text = workflow_aliases.expand_text(path)
            self.assertNotIn("hashFiles('scripts/ci/pact_ffi.py')", text)
            steps = re.split(r"(?m)^ {6}- ", text)
            for index, step in enumerate(steps[1:], 1):
                if not ("scripts/ci/pact_ffi.py" in step and "--lib-dir" in step):
                    continue
                total_pact_steps += 1
                prev_step = steps[index - 1]
                with self.subTest(workflow=path.name, step_index=index):
                    self.assertIn(cache_action, prev_step)
                    self.assertIn(f"path: {cache_path}", prev_step)
                    self.assertIn(f"key: {cache_key}", prev_step)
                    self.assertNotIn("restore-keys", prev_step)
                    self.assertTrue(
                        any(
                            "id: pact-ffi-asset" in s and "--asset-digest" in s
                            for s in steps[:index]
                        )
                    )
                    install_if = re.search(r"(?m)^ +if: +(.*)$", step)
                    cache_if = re.search(r"(?m)^ +if: +(.*)$", prev_step)
                    if install_if is None or cache_if is None:
                        self.fail("expected if condition on install and cache steps")
                    self.assertEqual(cache_if.group(1).strip(), install_if.group(1).strip())
        self.assertEqual(total_pact_steps, 4)

    def _assert_pact_step_exports_tmpdir(self, step: str) -> None:
        """Require Unix Pact installs to create and export temp storage under RUNNER_TEMP."""
        self.assertIn('install -d -m 0700 "$RUNNER_TEMP/tmp"', step)
        self.assertRegex(
            step,
            r'(?m)^\s*echo "TMPDIR=\$RUNNER_TEMP/tmp" >> "\$GITHUB_ENV"$',
        )

    def test_workflow_pact_ffi_install_steps_export_safe_tmpdir(self) -> None:
        """Keep every Unix Pact install's Go temp storage outside the scanned /tmp tree."""
        install_steps = 0
        for name in ("ci.yml", "portability.yml"):
            text = workflow_aliases.expand_text(ROOT / ".github" / "workflows" / name)
            for job in re.split(r"(?m)^  (?=[\w-]+:\s*$)", text):
                for step in re.split(r"(?m)^ {6}- ", job)[1:]:
                    if "scripts/ci/pact_ffi.py" not in step or "--lib-dir" not in step:
                        continue
                    if "shell: pwsh" in step:
                        continue
                    install_steps += 1
                    with self.subTest(workflow=name, job=job.splitlines()[0], step=step.splitlines()[0]):
                        self._assert_pact_step_exports_tmpdir(step)
        self.assertEqual(install_steps, 3)

    def _aliased_pact_step(self, first: str, alias: str) -> str:
        """Return the second step of a workflow that anchors first and then uses alias."""
        lines = ["    steps:", "      - &pact", "        name: Install", f"        run: {first}"]
        expanded = "\n".join(workflow_aliases.expand([*lines, f"      - *{alias}"]))
        return re.split(r"(?m)^ {6}- ", expanded)[2]

    def test_workflow_pact_step_alias_is_read_as_its_step(self) -> None:
        """Positive, negative and unknown: an alias stands for exactly its anchored step."""
        good = (
            '|\n          install -d -m 0700 "$RUNNER_TEMP/tmp"\n'
            '          echo "TMPDIR=$RUNNER_TEMP/tmp" >> "$GITHUB_ENV"'
        )
        self._assert_pact_step_exports_tmpdir(self._aliased_pact_step(good, "pact"))
        with self.assertRaises(AssertionError):
            self._assert_pact_step_exports_tmpdir(self._aliased_pact_step("true", "pact"))
        with self.assertRaisesRegex(ValueError, "has no earlier step anchor"):
            self._aliased_pact_step(good, "missing")

    def test_positive_workflow_pact_tmpdir_export(self) -> None:
        """Accept a synthetic Unix step creating and exporting RUNNER_TEMP/tmp."""
        step = (
            'name: Install synthetic Pact FFI\nrun: |\n'
            '  install -d -m 0700 "$RUNNER_TEMP/tmp"\n'
            '  echo "TMPDIR=$RUNNER_TEMP/tmp" >> "$GITHUB_ENV"\n'
        )
        self._assert_pact_step_exports_tmpdir(step)

    def test_negative_workflow_pact_tmpdir_missing_or_under_tmp(self) -> None:
        """Reject synthetic steps missing TMPDIR or placing it in the scanned /tmp tree."""
        step = 'name: Install synthetic Pact FFI\nrun: |\n  install -d -m 0700 "$RUNNER_TEMP/tmp"\n'
        for value in (None, "/tmp", "/tmp/", "/tmp/go-build"):  # noqa: S108 - refused TMPDIR values, never opened. # nosec B108
            with self.subTest(value=value), self.assertRaisesRegex(AssertionError, "TMPDIR"):
                export = "" if value is None else f'  echo "TMPDIR={value}" >> "$GITHUB_ENV"\n'
                self._assert_pact_step_exports_tmpdir(step + export)

    def test_boundary_pin_change_downloads_new_archive_beside_stale_one(self) -> None:
        """Download new asset when pin changes while keeping stale archive alongside."""
        old = gzip.compress(b"old pinned ffi")
        new = gzip.compress(b"new pinned ffi")
        old_asset = pact_ffi.Asset("fixture.so.gz", hashlib.sha256(old).hexdigest(), "libpact_ffi.so")
        new_asset = pact_ffi.Asset("fixture.so.gz", hashlib.sha256(new).hexdigest(), "libpact_ffi.so")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            self._cache_install(root, old_asset, old)
            self.assertEqual(self._cache_install(root, new_asset, new).read_bytes(), b"new pinned ffi")
            self.assertEqual(self.download_calls, 1)

    def test_boundary_cache_dir_equals_library_dir_works(self) -> None:
        """Allow cache_dir and library_dir to match, as used by the Makefile target."""
        compressed, asset = verified_archive()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            combined = root / "pact-ffi"
            installed = self._cache_install(
                root, asset, compressed, cache_dir=combined, library_dir=combined
            )
            self.assertEqual(installed.read_bytes(), b"verified pact ffi")
            self.assertTrue(pact_ffi.cached_archive_path(asset, combined).is_file())
            self.assertTrue((combined / asset.library).is_file())

    def test_negative_symlinked_cache_directory_outside_root_is_refused(self) -> None:
        """Refuse a cache directory whose symlink resolves outside cache_root."""
        with tempfile.TemporaryDirectory() as directory, tempfile.TemporaryDirectory() as outside:
            root = Path(directory)
            try:
                (root / "cache").symlink_to(outside, target_is_directory=True)
            except OSError as error:
                # Windows without Developer Mode or SeCreateSymbolicLinkPrivilege refuses symlinks.
                self.skipTest(f"symlink creation unavailable on this host: {error}")
            with self.assertRaisesRegex(pact_ffi.InstallError, "resolves outside"):
                pact_ffi.install(
                    ROOT / "testutil/pact/go.mod", root / "lib", cache_dir=root / "cache", cache_root=root
                )
            self.assertEqual(list(Path(outside).iterdir()), [])

    def test_negative_cache_dir_without_cache_root_raises_install_error(self) -> None:
        """Refuse installation when cache_dir is specified without cache_root."""
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with self.assertRaisesRegex(pact_ffi.InstallError, "cache_root"):
                pact_ffi.install(
                    ROOT / "testutil/pact/go.mod",
                    root / "lib",
                    cache_dir=root / "cache",
                    cache_root=None,
                )

    def test_negative_interrupted_download_removes_temporary(self) -> None:
        asset = pact_ffi.Asset("fixture.so.gz", "0" * 64, "libpact_ffi.so")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with (
                mock.patch.object(
                    pact_ffi.urllib.request, "urlopen", side_effect=KeyboardInterrupt
                ),
                self.assertRaises(KeyboardInterrupt),
            ):
                pact_ffi.download_archive(asset, root)
            self.assertEqual(list(root.iterdir()), [])

    def test_negative_keep_and_cleanup_failures_raise_one_install_error(self) -> None:
        compressed = gzip.compress(b"verified pact ffi")
        asset = pact_ffi.Asset("fixture.so.gz", hashlib.sha256(compressed).hexdigest(), "libpact_ffi.so")
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with (
                mock.patch.object(
                    pact_ffi.urllib.request, "urlopen", return_value=http_response(compressed)
                ),
                mock.patch.object(pact_ffi.os, "replace", side_effect=OSError("replace denied")),
                mock.patch.object(Path, "unlink", side_effect=OSError("unlink denied")),
                self.assertRaisesRegex(pact_ffi.InstallError, "replace denied; unlink .*unlink denied"),
            ):
                pact_ffi.cached_archive(asset, root)

    def test_local_gates_install_pact_ffi_into_ignored_repository_directory(self) -> None:
        """Verify the Makefile targets install Pact FFI into .workingdir/cache/pact-ffi."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        targets = next(
            line.split(":=", 1)[1].split()
            for line in makefile.splitlines()
            if line.startswith("PACT_FFI_TARGETS :=")
        )
        for target in (
            "verify-all",
            "test-all",
            "ci-all",
            "portability-test",
            "build-all",
            "fault-recovery",
        ):
            self.assertIn(target, targets)
        self.assertIn("PACT_FFI_DIR := $(CURDIR)/.workingdir/cache/pact-ffi", makefile)
        self.assertIn(
            'scripts/ci/pact_ffi.py --cache-dir "$(PACT_FFI_DIR)" --lib-dir "$(PACT_FFI_DIR)"',
            makefile,
        )
        self.assertIn("$(PACT_FFI_TARGETS): pact-ffi", makefile)
        self.assertIn(
            "$(PACT_FFI_TARGETS): override PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)\n"
            "ifeq ($(origin PACT_GO_LIB_DOWNLOAD_PATH),command line)\n"
            "export PACT_GO_LIB_DOWNLOAD_PATH\n"
            "else\n"
            "$(PACT_FFI_TARGETS): export PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)\n"
            "endif",
            makefile,
        )
        self.assertIn("'-L$(PACT_FFI_DIR)' '-Wl,-rpath,$(PACT_FFI_DIR)'", makefile)
        self.assertIn("override export PATH := $(PACT_FFI_DIR)$(PACT_PATH_SEP)$(PATH)", makefile)
        ignored = (ROOT / ".gitignore").read_text(encoding="utf-8").splitlines()
        self.assertIn(".workingdir/", ignored)

    def test_positive_local_pact_modifier_pairs(self) -> None:
        """Require origin-guarded export blocks outside the Windows branch."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        self.assertEqual(pact_modifier_violations(makefile), [])

    def test_negative_local_pact_combined_modifiers(self) -> None:
        """Reject a TMPDIR assignment folded into one override export line."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        override = "$(PACT_FFI_TARGETS): override TMPDIR := $(PACT_FFI_TMPDIR)\n"
        export = "$(PACT_FFI_TARGETS): export TMPDIR := $(PACT_FFI_TMPDIR)\n"
        guard = "ifeq ($(origin TMPDIR),command line)\nexport TMPDIR\nelse\n"
        combined = override.replace(": override ", ": override export ")
        mutant = makefile.replace(override + guard + export + "endif\n", combined)
        self.assertIn(combined.rstrip(), pact_modifier_violations(mutant))

    def test_negative_local_pact_reversed_modifier_pair(self) -> None:
        """Reject a Pact download path export placed before its override line."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        override = "$(PACT_FFI_TARGETS): override PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)\n"
        export = "$(PACT_FFI_TARGETS): export PACT_GO_LIB_DOWNLOAD_PATH := $(PACT_FFI_DIR)\n"
        guard = "ifeq ($(origin PACT_GO_LIB_DOWNLOAD_PATH),command line)\nexport PACT_GO_LIB_DOWNLOAD_PATH\nelse\n"
        mutant = makefile.replace(override + guard + export + "endif\n", export + override)
        self.assertIn(override.rstrip(), pact_modifier_violations(mutant))

    def test_negative_local_pact_adjacent_modifier_pair(self) -> None:
        """Reject adjacent CGO_LDFLAGS modifiers that lose caller overrides on make 3.81."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        value = "$(strip $(CGO_LDFLAGS) '-L$(PACT_FFI_DIR)' '-Wl,-rpath,$(PACT_FFI_DIR)')\n"
        override = "$(PACT_FFI_TARGETS): override CGO_LDFLAGS := " + value
        export = "$(PACT_FFI_TARGETS): export CGO_LDFLAGS := " + value
        guard = "ifeq ($(origin CGO_LDFLAGS),command line)\nexport CGO_LDFLAGS\nelse\n"
        mutant = makefile.replace(override + guard + export + "endif\n", override + export)
        self.assertIn(override.rstrip(), pact_modifier_violations(mutant))

    def _assert_makefile_pact_tmpdir(self, makefile: str) -> None:
        """Require Unix Pact targets to export safe temp storage created before installation."""
        self.assertIn(
            "PACT_FFI_TMPDIR := $(or $(XDG_CACHE_HOME),$(HOME)/.cache)/golusoris/tmp",
            makefile,
        )
        unix = makefile.split("ifeq ($(OS),Windows_NT)\n", 1)[1].split("\nelse\n", 1)[1]
        self.assertIn("ifeq ($(filter-out /tmp /tmp/,$(strip $(TMPDIR))),)", unix)
        self.assertIn(
            "$(PACT_FFI_TARGETS): override TMPDIR := $(PACT_FFI_TMPDIR)\n"
            "ifeq ($(origin TMPDIR),command line)\n"
            "export TMPDIR\n"
            "else\n"
            "$(PACT_FFI_TARGETS): export TMPDIR := $(PACT_FFI_TMPDIR)\n"
            "endif",
            unix,
        )
        goal_guard = "ifneq ($(filter $(PACT_FFI_TARGETS),$(MAKECMDGOALS)),)"
        self.assertIn(goal_guard, unix)
        creation = unix.split(goal_guard + "\n", 1)[1]
        self.assertIn('$(shell mkdir -p -m 0700 "$(PACT_FFI_TMPDIR)")', creation)
        self.assertRegex(
            creation,
            r'(?m)^ifneq \(\$\(shell test -d "\$\(PACT_FFI_TMPDIR\)" && echo ok\),ok\)\n'
            r"\$\(error [^\n]*\$\(PACT_FFI_TMPDIR\)[^\n]*\)$",
        )
        recipe = makefile.split("\npact-ffi:", 1)[1].split("\n\n", 1)[0]
        self.assertNotIn("mkdir", recipe)

    def test_local_pact_targets_export_safe_tmpdir(self) -> None:
        """Require local Unix Pact targets to preserve custom TMPDIR and create the fallback."""
        self._assert_makefile_pact_tmpdir((ROOT / "Makefile").read_text(encoding="utf-8"))

    def test_negative_local_pact_tmpdir_export_missing(self) -> None:
        """Reject Makefile text with the target-specific TMPDIR export removed."""
        makefile = (ROOT / "Makefile").read_text(encoding="utf-8")
        mutant = makefile.replace("$(PACT_FFI_TARGETS): export TMPDIR := $(PACT_FFI_TMPDIR)\n", "")
        with self.assertRaisesRegex(AssertionError, "export TMPDIR"):
            self._assert_makefile_pact_tmpdir(mutant)

    def _make_tmpdir_dry_run(self, goal: str, directory: str, *, tmpdir: str | None = None) -> Path:
        """Dry-run a named goal with isolated home and cache directories."""
        self._make_dry_run(goal, directory, tmpdir=tmpdir)
        return Path(directory) / "golusoris" / "tmp"

    def _make_dry_run(
        self, goal: str, directory: str, *, tmpdir: str | None = None, assignments: tuple[str, ...] = ()
    ) -> subprocess.CompletedProcess[str]:
        """Dry-run a fixed goal and print inherited Pact variables from an isolated prerequisite."""
        environment = os.environ.copy()
        environment.pop("TMPDIR", None)
        environment.pop("CGO_LDFLAGS", None)
        environment.pop("MAKEFLAGS", None)
        environment.pop("MAKEOVERRIDES", None)
        environment.update(HOME=directory, XDG_CACHE_HOME=directory)
        if tmpdir is not None:
            environment["TMPDIR"] = tmpdir
        make = shutil.which("make")
        self.assertIsNotNone(make)
        probe = Path(directory) / "pact-environment.mk"
        probe.write_text(
            ".PHONY: pact-environment\n"
            "portability-test: pact-environment\n"
            "pact-environment:\n"
            "\t+@printf '%s\\n' \"PACT_ENV_CGO_LDFLAGS=$$CGO_LDFLAGS\" "
            '"PACT_ENV_PACT_GO_LIB_DOWNLOAD_PATH=$$PACT_GO_LIB_DOWNLOAD_PATH" '
            '"PACT_ENV_TMPDIR=$$TMPDIR"\n',
            encoding="utf-8",
        )
        result = subprocess.run(  # noqa: S603 - resolved make, dry run of a fixed repository goal. # nosec B603
            [str(make), "-n", "-j2", "-f", "Makefile", "-f", str(probe), goal, *assignments],
            cwd=ROOT,
            env=environment,
            capture_output=True,
            text=True,
            timeout=30,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        return result

    def _pact_dry_run_environment(self, directory: str, assignments: tuple[str, ...]) -> dict[str, str]:
        """Read marked prerequisite environment lines from the shared make dry run."""
        result = self._make_dry_run("portability-test", directory, assignments=assignments)
        return dict(
            line.removeprefix("PACT_ENV_").split("=", 1)
            for line in result.stdout.splitlines()
            if line.startswith("PACT_ENV_")
        )

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_positive_local_pact_command_line_exports(self) -> None:
        """Export Pact flags and safe paths to prerequisites despite command-line assignments."""
        with tempfile.TemporaryDirectory() as directory:
            environment = self._pact_dry_run_environment(
                directory,
                ("CGO_LDFLAGS=-Lcaller", f"PACT_GO_LIB_DOWNLOAD_PATH={directory}/caller", f"TMPDIR={UNSAFE_TMPDIR}"),
            )
            self.assertTrue(environment["CGO_LDFLAGS"].startswith("-Lcaller "), environment)
            self.assertIn(f"-L{ROOT / '.workingdir/cache/pact-ffi'}", environment["CGO_LDFLAGS"])
            self.assertEqual(environment["PACT_GO_LIB_DOWNLOAD_PATH"], str(ROOT / ".workingdir/cache/pact-ffi"))
            self.assertEqual(environment["TMPDIR"], str(Path(directory) / "golusoris/tmp"))

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_boundary_local_pact_empty_command_line_flags(self) -> None:
        """Export quoted Pact linker flags without leading whitespace for an empty caller value."""
        with tempfile.TemporaryDirectory() as directory:
            environment = self._pact_dry_run_environment(directory, ("CGO_LDFLAGS=",))
            self.assertTrue(environment["CGO_LDFLAGS"].startswith("'-L"), environment)

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_negative_local_pact_unset_caller_flags(self) -> None:
        """Print inherited Pact flags without caller flags when the environment value is unset."""
        with tempfile.TemporaryDirectory() as directory:
            environment = self._pact_dry_run_environment(directory, ())
            self.assertIn("CGO_LDFLAGS", environment)
            self.assertNotIn("-Lcaller", environment["CGO_LDFLAGS"])

    def _assert_private_tmpdir_created(self, prefix: str | None = None) -> None:
        """Require a dry run under a home named with `prefix` to create a 0700 TMPDIR."""
        with tempfile.TemporaryDirectory(prefix=prefix) as directory:
            path = self._make_tmpdir_dry_run("portability-test", directory)
            self.assertTrue(path.is_dir(), str(path))
            self.assertEqual(path.stat().st_mode & 0o777, 0o700)

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_positive_local_pact_tmpdir_created_before_recipes(self) -> None:
        """Create private fallback storage while parsing a Pact target dry run."""
        self._assert_private_tmpdir_created()

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_positive_local_pact_tmpdir_cache_path_with_space(self) -> None:
        """Create private fallback storage when home and cache paths contain a space."""
        self._assert_private_tmpdir_created(prefix="golusoris-home with-space-")

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_negative_local_pact_tmpdir_unrelated_goal(self) -> None:
        """Leave fallback storage absent when parsing an unrelated goal."""
        with tempfile.TemporaryDirectory() as directory:
            path = self._make_tmpdir_dry_run("modules-list", directory)
            self.assertFalse(path.exists(), str(path))

    @skipUnless(os.name == "posix" and shutil.which("make"), "POSIX make is required")
    def test_negative_local_pact_tmpdir_custom_directory(self) -> None:
        """Preserve an existing caller TMPDIR without creating fallback storage."""
        with tempfile.TemporaryDirectory() as directory, tempfile.TemporaryDirectory() as custom:
            path = self._make_tmpdir_dry_run("portability-test", directory, tmpdir=custom)
            self.assertFalse(path.exists(), str(path))

    def test_truncated_download_is_wrapped_and_removed(self) -> None:
        """Capture sleep backoff and stderr during transient truncated download failures."""
        class TruncatedResponse:
            def __enter__(self) -> TruncatedResponse:
                return self

            def __exit__(self, *_args: object) -> None:
                return None

            def read(self, _size: int) -> bytes:
                raise http.client.IncompleteRead(b"partial", 99)

        asset = pact_ffi.Asset(
            filename="fixture.so.gz",
            sha256="0" * 64,
            library="libpact_ffi.so",
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            sleeps: list[float] = []
            with (
                mock.patch.object(
                    pact_ffi.urllib.request,
                    "urlopen",
                    return_value=TruncatedResponse(),
                ),
                mock.patch.object(pact_ffi, "SLEEP", side_effect=sleeps.append),
                contextlib.redirect_stderr(io.StringIO()),
                self.assertRaisesRegex(pact_ffi.InstallError, "download failed"),
            ):
                pact_ffi.download_archive(asset, root)
            self.assertEqual(sleeps, [2.0, 4.0])
            self.assertEqual(list(root.glob(".pact-ffi-*")), [])

    def test_close_failure_still_removes_temporary_archive(self) -> None:
        real_factory = tempfile.NamedTemporaryFile

        class CloseFailingTemporary:
            def __init__(self, *args: object, **kwargs: object) -> None:
                self.file = real_factory(*args, **kwargs)
                self.name = self.file.name

            def __enter__(self) -> CloseFailingTemporary:
                return self

            def __exit__(self, *_args: object) -> None:
                self.close()

            def write(self, data: bytes) -> int:
                return self.file.write(data)

            def close(self) -> None:
                self.file.close()
                raise OSError("injected close failure")

        asset = pact_ffi.Asset(
            filename="fixture.so.gz",
            sha256=hashlib.sha256(b"payload").hexdigest(),
            library="libpact_ffi.so",
        )
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with (
                mock.patch.object(
                    pact_ffi.tempfile,
                    "NamedTemporaryFile",
                    side_effect=CloseFailingTemporary,
                ),
                mock.patch.object(
                    pact_ffi.urllib.request,
                    "urlopen",
                    return_value=http_response(b"payload"),
                ),
                self.assertRaisesRegex(pact_ffi.InstallError, "injected close failure"),
            ):
                pact_ffi.download_archive(asset, root)
            self.assertEqual(list(root.glob(".pact-ffi-*")), [])

    def test_boundary_decompressed_size_is_bounded(self) -> None:
        for payload, should_pass in ((b"1234", True), (b"12345", False)):
            with self.subTest(size=len(payload)):
                compressed = gzip.compress(payload)
                asset = pact_ffi.Asset(
                    filename="fixture.so.gz",
                    sha256=hashlib.sha256(compressed).hexdigest(),
                    library="libpact_ffi.so",
                )
                with tempfile.TemporaryDirectory() as directory:
                    root = Path(directory)
                    archive = root / asset.filename
                    archive.write_bytes(compressed)
                    if should_pass:
                        pact_ffi.extract_archive(
                            archive, root, asset, max_library_bytes=4
                        )
                    else:
                        with self.assertRaisesRegex(
                            pact_ffi.InstallError, "decompressed size"
                        ):
                            pact_ffi.extract_archive(
                                archive, root, asset, max_library_bytes=4
                            )

    def test_pact_go_version_pin_must_match_installer_contract(self) -> None:
        with tempfile.TemporaryDirectory() as directory:
            module = Path(directory) / "go.mod"
            module.write_text(
                "module fixture\n\n"
                "require github.com/pact-foundation/pact-go/v2 v9.9.9\n",
                encoding="utf-8",
            )
            with self.assertRaisesRegex(
                pact_ffi.InstallError, re.escape(f"expected v{pact_ffi.PACT_GO_VERSION} ")
            ):
                pact_ffi.verify_pact_go_pin(module)

    def test_positive_pact_go_version_pin_matches_installer_contract(self) -> None:
        pact_ffi.verify_pact_go_pin(ROOT / "testutil" / "pact" / "go.mod")

    def test_asset_digest_prints_pinned_sha256_for_supported_platforms(self) -> None:
        """Print the 64-hex SHA-256 lock digest for supported platforms and exit 0."""
        cases = (
            ("Darwin", "arm64", pact_ffi.ASSETS[("Darwin", "aarch64")].sha256),
            ("Linux", "x86_64", pact_ffi.ASSETS[("Linux", "x86_64")].sha256),
        )
        for system_name, machine, expected_digest in cases:
            with self.subTest(system=system_name, machine=machine):
                stdout = io.StringIO()
                with (
                    mock.patch.object(pact_ffi.sys, "argv", ["pact_ffi.py", "--asset-digest"]),
                    mock.patch.object(pact_ffi.platform, "system", return_value=system_name),
                    mock.patch.object(pact_ffi.platform, "machine", return_value=machine),
                    contextlib.redirect_stdout(stdout),
                ):
                    exit_code = pact_ffi.main()
                self.assertEqual(exit_code, 0)
                self.assertEqual(stdout.getvalue().strip(), expected_digest)
                self.assertRegex(stdout.getvalue().strip(), r"^[0-9a-f]{64}$")

    def test_asset_digest_unsupported_platform_reports_error_and_exits_code_three(self) -> None:
        """Report failure on stderr and return EXIT_ERROR when the platform is unsupported."""
        stderr = io.StringIO()
        with (
            mock.patch.object(pact_ffi.sys, "argv", ["pact_ffi.py", "--asset-digest"]),
            mock.patch.object(pact_ffi.platform, "system", return_value="FreeBSD"),
            mock.patch.object(pact_ffi.platform, "machine", return_value="x86_64"),
            contextlib.redirect_stderr(stderr),
        ):
            exit_code = pact_ffi.main()
        self.assertEqual(exit_code, pact_ffi.EXIT_ERROR)
        self.assertIn("Pact FFI install failed: unsupported Pact FFI host", stderr.getvalue())

    def test_main_without_lib_dir_and_without_asset_digest_exits_code_two(self) -> None:
        """Exit with code 2 via argparse error when neither --lib-dir nor --asset-digest is given."""
        with (
            mock.patch.object(pact_ffi.sys, "argv", ["pact_ffi.py"]),
            contextlib.redirect_stderr(io.StringIO()),
        ):
            with self.assertRaises(SystemExit) as error:
                pact_ffi.main()
            self.assertEqual(error.exception.code, 2)


if __name__ == "__main__":
    main(verbosity=2)
