# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Regression tests for the Docker Hub mirror order policy."""

from __future__ import annotations

import contextlib
import io
import tempfile
from pathlib import Path
from unittest import TestCase, main

import docker_mirror_order as policy

CHECKOUT = (
    "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7\n"
)
MIRROR = (
    "      - name: Configure Docker Hub mirror\n"
    "        uses: plurano/horistes/actions/docker-hub-mirror"
    "@0000000000000000000000000000000000000000\n"
)
LOCAL_MIRROR = "      - name: Configure Docker Hub mirror\n        uses: ./.github/actions/docker-hub-mirror\n"
QEMU = "      - uses: docker/setup-qemu-action@99012661954931238ded8c8b007157a8430204e1 # v4\n"
BUILDX = "      - uses: docker/setup-buildx-action@f87e5991a6d7451dcb8d9637bfbc97413f497069 # v4\n"
LOGIN = (
    "      - uses: docker/login-action@0000000000000000000000000000000000000000 # v4\n"
)
SCOPE_GATE = "      - name: Decide the CI scope gate\n        run: echo run\n"
PULL = "      - name: Pull images\n        run: docker pull alpine\n"
INFO = "      - name: Show daemon\n        run: docker info\n"
TOOL = "      - name: Install tool\n        run: echo install\n"


def workflow(*steps: str, on: str = "pull_request") -> str:
    """One workflow with the given trigger block and one job made of the given steps."""
    return (
        f"name: fixture\non:\n  {on}:\njobs:\n  build:\n    runs-on: ubuntu-26.04\n    steps:\n"
        + "".join(steps)
    )


class DockerMirrorOrderTest(TestCase):
    """Positive, negative and boundary cases of rules R1 to R3 and the repository tree."""

    def check(self, *texts: str) -> tuple[int, list[str], str]:
        """Run the policy on fixture workflows; (exit code, finding rules, printed output)."""
        with tempfile.TemporaryDirectory() as root:
            directory = Path(root) / ".github" / "workflows"
            directory.mkdir(parents=True)
            for index, text in enumerate(texts):
                (directory / f"w{index}.yml").write_text(text, encoding="utf-8")
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = policy.main(["--root", root])
            _, findings = policy.check_root(Path(root))
        return code, [finding.rule for finding in findings], out.getvalue()

    def test_publish_without_mirror_fails(self) -> None:
        """A composite must not hide a Docker Hub pull from the job check."""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = root / ".github/workflows/fixture.yml"
            path.parent.mkdir(parents=True)
            path.write_text(
                workflow(CHECKOUT, "      - uses: ./.github/actions/publish-tiny-image\n"),
                encoding="utf-8",
            )
            action = root / ".github/actions/publish-tiny-image/action.yml"
            action.parent.mkdir(parents=True)
            action.write_text("runs:\n  using: composite\n  steps:\n" + QEMU[2:], encoding="utf-8")
            _, findings = policy.check_root(root)
            self.assertEqual([item.rule for item in findings], ["pull-before-mirror"])

    def test_r1_qemu_before_mirror_fails(self) -> None:
        """Planted case: QEMU pulls binfmt from Docker Hub before the mirror is configured."""
        code, rules, out = self.check(workflow(CHECKOUT, QEMU, MIRROR))
        self.assertEqual((code, rules), (1, ["pull-before-mirror"]))
        self.assertIn("docker/setup-qemu-action runs before the Docker Hub mirror", out)

    def test_r1_buildx_without_mirror_fails(self) -> None:
        """A job that sets up Buildx with no mirror at all is refused."""
        code, rules, out = self.check(workflow(CHECKOUT, BUILDX))
        self.assertEqual((code, rules), (1, ["pull-before-mirror"]))
        self.assertIn("in a job without it", out)

    def test_r1_mirror_then_qemu_passes(self) -> None:
        """The mirror right after checkout, then QEMU and Buildx, is the allowed order."""
        self.assertEqual(
            self.check(workflow(CHECKOUT, MIRROR, QEMU, BUILDX))[:2], (0, [])
        )

    def test_r1_workflow_call_only_is_skipped(self) -> None:
        """A reusable-only workflow runs on its caller's runner and is not held to R1."""
        self.assertEqual(
            self.check(workflow(CHECKOUT, BUILDX, on="workflow_call"))[:2], (0, [])
        )

    def test_r1_workflow_call_plus_push_is_checked(self) -> None:
        """A workflow that also runs on push is checked even though it can be called."""
        text = workflow(CHECKOUT, BUILDX, on="workflow_call").replace(
            "  workflow_call:\n", "  workflow_call:\n  push:\n"
        )
        self.assertEqual(self.check(text)[:2], (1, ["pull-before-mirror"]))

    def test_r2_mirror_before_checkout_fails(self) -> None:
        """The composite runs a repository script, so checkout must come first."""
        self.assertEqual(
            self.check(workflow(MIRROR, CHECKOUT))[:2], (1, ["mirror-before-checkout"])
        )

    def test_r3_scope_gate_before_mirror_passes(self) -> None:
        """An allow-listed run step between checkout and the mirror is accepted."""
        self.assertEqual(
            self.check(workflow(CHECKOUT, SCOPE_GATE, MIRROR))[:2], (0, [])
        )

    def test_r3_unlisted_run_step_before_mirror_fails(self) -> None:
        """A run step that is not on the allow-list is refused even when it pulls nothing."""
        code, rules, out = self.check(workflow(CHECKOUT, TOOL, MIRROR))
        self.assertEqual((code, rules), (1, ["step-before-mirror"]))
        self.assertIn("Install tool runs before the mirror", out)

    def test_r1_docker_pull_before_mirror_fails(self) -> None:
        """A docker pull before the mirror is a pull, not only an unlisted step."""
        code, rules, out = self.check(workflow(CHECKOUT, PULL, MIRROR))
        self.assertEqual((code, rules), (1, ["pull-before-mirror"]))
        self.assertIn(
            "run step Pull images (`docker pull`) runs before the Docker Hub mirror",
            out,
        )

    def test_r1_docker_pull_without_mirror_fails(self) -> None:
        """A docker pull in a job without the mirror is refused, as for the pulling actions."""
        code, rules, out = self.check(workflow(CHECKOUT, PULL))
        self.assertEqual((code, rules), (1, ["pull-before-mirror"]))
        self.assertIn("in a job without it", out)

    def test_r1_docker_info_without_mirror_passes(self) -> None:
        """A docker command that pulls nothing needs no mirror."""
        self.assertEqual(self.check(workflow(CHECKOUT, INFO))[:2], (0, []))

    def test_r1_local_mirror_path_is_not_the_mirror(self) -> None:
        """The removed local composite path no longer counts as the mirror step."""
        code, rules, out = self.check(workflow(CHECKOUT, LOCAL_MIRROR, QEMU))
        self.assertEqual((code, rules), (1, ["pull-before-mirror"]))
        self.assertIn("in a job without it", out)

    def test_r1_docker_pull_after_mirror_passes(self) -> None:
        """A docker pull after the mirror goes through it."""
        self.assertEqual(self.check(workflow(CHECKOUT, MIRROR, PULL))[:2], (0, []))

    def test_r3_login_before_mirror_fails(self) -> None:
        """An action not on the allow-list is refused even when it pulls nothing."""
        self.assertEqual(
            self.check(workflow(CHECKOUT, LOGIN, MIRROR))[:2],
            (1, ["step-before-mirror"]),
        )

    def test_r_parse_error_fails_closed(self) -> None:
        """A workflow the parser cannot decode is a finding, not a skip."""
        code, rules, _ = self.check("on: [\n")
        self.assertEqual((code, rules), (1, ["parse-error"]))

    def test_r_root_without_workflows_fails(self) -> None:
        """A root with an empty workflow folder is a finding, not a pass over nothing."""
        code, rules, out = self.check()
        self.assertEqual((code, rules), (1, ["no-workflows"]))
        self.assertNotIn("no Docker Hub pull", out)

    def test_r_missing_root_fails(self) -> None:
        """A root without a workflow folder, such as a mistyped --root, is a finding."""
        with tempfile.TemporaryDirectory() as root:
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = policy.main(["--root", str(Path(root) / "missing")])
        self.assertEqual(code, 1)
        self.assertIn("no-workflows", out.getvalue())

    def test_r_usage_error(self) -> None:
        """An unknown argument exits 2 before any workflow is read."""
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(policy.main(["--bogus"]), 2)

    def test_tree_passes(self) -> None:
        """Every workflow in this repository keeps the documented order."""
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = policy.main([])
        self.assertEqual(code, 0, out.getvalue())


if __name__ == "__main__":
    main()
