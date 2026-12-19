# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Unit tests for Bash 3.2 compatibility scanner across hook-reachable scripts."""

from __future__ import annotations

import contextlib
import io
import tempfile
import time
import unittest
from pathlib import Path
from unittest.mock import MagicMock, patch

import bash32_compat

REPO_ROOT = Path(__file__).resolve().parents[2]


class Bash32CompatTest(unittest.TestCase):
    """Exercise positive, negative, and boundary cases for bash32_compat."""

    def setUp(self) -> None:
        """Create an isolated temporary directory for planted script fixtures."""
        self._temp_dir = tempfile.TemporaryDirectory(prefix="golusoris-bash32-test-")
        self.temp_root = Path(self._temp_dir.name)
        self.addCleanup(self._temp_dir.cleanup)

    def write_fixture(self, rel_path: str, content: str) -> Path:
        """Write UTF-8 text into a relative fixture path under temp_root."""
        target = self.temp_root / rel_path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(content, encoding="utf-8")
        return target

    def run_cli(self, argv: list[str]) -> tuple[int, str, str]:
        """Invoke bash32_compat.main with argv and capture (rc, stdout, stderr)."""
        out = io.StringIO()
        err = io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            rc = bash32_compat.main(argv)
        return rc, out.getvalue(), err.getvalue()

    def test_planted_constructs_exit_1_with_exact_line(self) -> None:
        """Verify one planted temp file per Bash 4+ construct exits 1 with the right line."""
        cases = [
            ("mapfile", "#!/usr/bin/env bash\nx=1\nmapfile -t arr <<<\"$x\"\n", 3, "mapfile"),
            ("readarray", "#!/usr/bin/env bash\n\n\nreadarray -t arr <<<\"$x\"\n", 4, "readarray"),
            ("coproc", "#!/usr/bin/env bash\ncoproc worker { cat; }\n", 2, "coproc"),
            ("declare_assoc", "#!/usr/bin/env bash\ndeclare -A seen=()\n", 2, "declare -A"),
            ("declare_global_assoc", "#!/usr/bin/env bash\nx=1\ndeclare -gA seen=()\n", 3, "declare -gA"),
            ("declare_nameref", "#!/usr/bin/env bash\ndeclare -n ref=target\n", 2, "declare -n"),
            ("local_assoc", "#!/usr/bin/env bash\nf() {\n  local -A seen=()\n}\n", 3, "local -A"),
            ("local_nameref", "#!/usr/bin/env bash\nf() { local -n ref=$1; }\n", 2, "local -n"),
            ("typeset_assoc", "#!/usr/bin/env bash\ntypeset -A seen=()\n", 2, "typeset -A"),
            ("typeset_nameref", "#!/usr/bin/env bash\n\n\ntypeset -n ref=target\n", 4, "typeset -n"),
            ("lower_first", "#!/usr/bin/env bash\nprintf '%s\\n' \"${name,}\"\n", 2, "${name,}"),
            ("lower_all", "#!/usr/bin/env bash\nx=A\nprintf '%s\\n' \"${name,,}\"\n", 3, "${name,,}"),
            ("upper_first", "#!/usr/bin/env bash\nprintf '%s\\n' \"${name^}\"\n", 2, "${name^}"),
            ("upper_all", "#!/usr/bin/env bash\n\n\nprintf '%s\\n' \"${name^^}\"\n", 4, "${name^^}"),
            ("transform_quote", "#!/usr/bin/env bash\nprintf '%s\\n' \"${name@Q}\"\n", 2, "${name@Q}"),
            ("transform_attrs", "#!/usr/bin/env bash\nx=1\nprintf '%s\\n' \"${name@a}\"\n", 3, "${name@a}"),
            ("pipe_stderr", "#!/usr/bin/env bash\necho hi |& cat\n", 2, "|&"),
            ("append_both", "#!/usr/bin/env bash\nx=1\necho hi &>>\"$log\"\n", 3, "&>>"),
            ("case_test_next", "#!/usr/bin/env bash\ncase $x in\n  a)\n    echo 1 ;;&\nesac\n", 4, ";;&"),
            ("case_fallthrough", "#!/usr/bin/env bash\ncase $x in\n  a)\n    echo 1 ;&\n  *) ;;\nesac\n", 4, ";&"),
        ]
        for slug, content, expected_line, expected_construct in cases:
            with self.subTest(construct=slug):
                planted = self.write_fixture(f"planted/{slug}.sh", content)
                rc, stdout, stderr = self.run_cli([str(planted)])
                self.assertEqual(rc, 1, f"{slug} stderr={stderr!r}")
                self.assertEqual(stderr, "")
                self.assertEqual(stdout, f"{planted}:{expected_line}: {expected_construct}\n")

    def test_continued_declaration_reports_first_physical_line(self) -> None:
        """Verify physical lines ending in an unquoted backslash join at the first line number."""
        continued = self.write_fixture("continued_decl.sh", "declare \\\n  -A seen=()\n")
        rc, stdout, stderr = self.run_cli([str(continued)])
        self.assertEqual(rc, 1, f"stderr={stderr!r}")
        self.assertEqual(stderr, "")
        self.assertEqual(stdout, f"{continued}:1: declare   -A\n")

        multi = self.write_fixture("multi_cont.sh", "x=1\ndeclare \\\n  -g \\\n  -A seen=()\n")
        rc, stdout, stderr = self.run_cli([str(multi)])
        self.assertEqual(rc, 1)
        self.assertEqual(stderr, "")
        self.assertEqual(stdout, f"{multi}:2: declare   -g   -A\n")

        escaped_bs = self.write_fixture(
            "escaped_bs.sh",
            "printf '%s\\n' declare \\\\\nprintf '%s\\n' '-A seen=()'\n",
        )
        rc, stdout, _err = self.run_cli([str(escaped_bs)])
        self.assertEqual(rc, 0, f"stdout={stdout!r}")

        comment_bs = self.write_fixture(
            "comment_bs.sh",
            "# trailing backslash in comment \\\nmapfile -t x <<<\"$y\"\n",
        )
        rc, stdout, _err = self.run_cli([str(comment_bs)])
        self.assertEqual(rc, 1)
        self.assertEqual(stdout, f"{comment_bs}:2: mapfile\n")

    def test_inline_comments_dropped_when_hash_starts_word(self) -> None:
        """Verify word-starting # comments are ignored while mid-word # leaves code scanned."""
        inline = self.write_fixture("inline_comment.sh", "echo ok # mapfile is unavailable\n")
        rc, stdout, stderr = self.run_cli([str(inline)])
        self.assertEqual(rc, 0, f"stdout={stdout!r} stderr={stderr!r}")
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "")

        delims = self.write_fixture(
            "delim_comments.sh",
            "echo ok;# mapfile -t x <<<\"$y\"\n(# declare -A a=()\n)\necho ok &# coproc p { cat; }\n",
        )
        rc, stdout, _err = self.run_cli([str(delims)])
        self.assertEqual(rc, 0, f"stdout={stdout!r}")

        non_comment = self.write_fixture(
            "midword_hash.sh",
            "echo foo#bar \"${#arr[@]}\" $# ; mapfile -t x <<<\"$y\"\n",
        )
        rc, stdout, _err = self.run_cli([str(non_comment)])
        self.assertEqual(rc, 1)
        self.assertEqual(stdout, f"{non_comment}:1: mapfile\n")

    def test_literal_quotes_dropped_while_double_quotes_and_code_scanned(self) -> None:
        """Verify single and $'...' literals are dropped while double-quoted expansions match."""
        single_lit = self.write_fixture("single_lit.sh", "printf '%s\\n' 'mapfile'\n")
        rc, stdout, stderr = self.run_cli([str(single_lit)])
        self.assertEqual(rc, 0, f"stdout={stdout!r} stderr={stderr!r}")
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "")

        ansi_script = (
            "printf '%s\\n' $'mapfile\\n\\'declare -A x=()\\'' '${x,,}' '|&' '&>>' ';&' ';;&'\n"
            ";'sep'&\n"
        )
        ansi_lit = self.write_fixture("ansi_lit.sh", ansi_script)
        rc, stdout, _err = self.run_cli([str(ansi_lit)])
        self.assertEqual(rc, 0, f"stdout={stdout!r}")

        dq_exp = self.write_fixture("dq_exp.sh", 'echo "${x,,}"\n')
        rc, stdout, _err = self.run_cli([str(dq_exp)])
        self.assertEqual(rc, 1)
        self.assertEqual(stdout, f"{dq_exp}:1: ${{x,,}}\n")

        after_sq = self.write_fixture("after_sq.sh", 'echo \'a\' ; mapfile -t x <<<"$y"\n')
        rc, stdout, _err = self.run_cli([str(after_sq)])
        self.assertEqual(rc, 1)
        self.assertEqual(stdout, f"{after_sq}:1: mapfile\n")

        dq_tricky = self.write_fixture(
            "dq_tricky.sh",
            'echo "it\'s # cost$" ; mapfile -t x <<<"$y"\n',
        )
        rc, stdout, _err = self.run_cli([str(dq_tricky)])
        self.assertEqual(rc, 1)
        self.assertEqual(stdout, f"{dq_tricky}:1: mapfile\n")

    def test_quote_state_spans_physical_lines(self) -> None:
        """Verify an open quote continues on the next line and findings keep their physical line."""
        cases = [
            ("sq_span.sh", "printf '%s\\n' 'first\nlast'; mapfile -t rows </dev/null\n", 1, "2: mapfile"),
            ("dq_span.sh", 'echo "a\n${b,,}"\n', 1, "2: ${b,,}"),
            ("sq_literal.sh", "echo 'a\nmapfile'\n", 0, ""),
        ]
        for name, content, want_rc, want in cases:
            with self.subTest(name=name):
                planted = self.write_fixture(name, content)
                rc, stdout, _err = self.run_cli([str(planted)])
                self.assertEqual(rc, want_rc, f"stdout={stdout!r}")
                self.assertEqual(stdout, f"{planted}:{want}\n" if want else "")

    def test_unclosed_quote_falls_back_to_per_line_scan(self) -> None:
        """Verify a nested quote the lexer misreads cannot hide constructs after it."""
        script = 'x="${y//"\'"/}"\nmapfile -t a < f\n'
        planted = self.write_fixture("nested_quote.sh", script)
        rc, stdout, _err = self.run_cli([str(planted)])
        self.assertEqual(rc, 1, f"stdout={stdout!r}")
        self.assertEqual(stdout, f"{planted}:2: mapfile\n")

    def test_heredoc_bodies_scanned_line_by_line(self) -> None:
        """Verify an apostrophe in a heredoc body does not hide constructs after the heredoc."""
        script = "cat <<EOF\ndon't stop\nEOF\nmapfile -t x <<<\"$y\"\n"
        planted = self.write_fixture("heredoc.sh", script)
        rc, stdout, _err = self.run_cli([str(planted)])
        self.assertEqual(rc, 1, f"stdout={stdout!r}")
        self.assertEqual(stdout, f"{planted}:4: mapfile\n")

    def test_reference_scan_linear_on_long_token(self) -> None:
        """Verify a long token without a script reference is scanned in linear time."""
        text = "# " + "a" * 200_000 + "\n"
        started = time.monotonic()
        refs = bash32_compat._extract_existing_refs(self.temp_root, text, "long.sh")
        self.assertLess(time.monotonic() - started, 1.0)
        self.assertEqual(refs, set())

    def test_line_lexer_bounds_exit_3(self) -> None:
        """Verify exceeding MAX_QUOTE_DEPTH or MAX_LINE_CHARS fails closed with exit 3."""
        max_depth = getattr(bash32_compat, "MAX_QUOTE_DEPTH", 1024)
        deep = self.write_fixture("deep_parens.sh", "(" * (max_depth + 1) + "\n")
        rc, out, err = self.run_cli([str(deep)])
        self.assertEqual(rc, 3)
        self.assertEqual(out, "")
        self.assertIn("quote nesting", err)

        with patch.object(bash32_compat, "MAX_LINE_CHARS", 16):
            long_line = self.write_fixture("long_line.sh", "echo 12345678901234567\n")
            rc, out, err = self.run_cli([str(long_line)])
        self.assertEqual(rc, 3)
        self.assertEqual(out, "")
        self.assertIn("line length exceeds", err)

    def test_hooks_closure_follows_relative_script_refs(self) -> None:
        """Verify --hooks resolves script tokens relative to the referencing file and ignores escapes."""
        self.write_fixture("outside.sh", "#!/usr/bin/env bash\ncoproc p { cat; }\n")
        repo = self.temp_root / "rel_repo"
        self.write_fixture(
            "rel_repo/lefthook.yml",
            "pre-commit:\n  commands:\n    a:\n      run: bash scripts/hooks/a.sh\n",
        )
        hook_a = (
            '#!/usr/bin/env bash\n. "$(dirname "$0")/helper.sh"\n'
            'bash "$(dirname "$0")/../../../outside.sh"\n'
            'bash "$(dirname "$0")/../ci/b.sh"\n'
        )
        self.write_fixture("rel_repo/scripts/hooks/a.sh", hook_a)
        self.write_fixture("rel_repo/scripts/hooks/helper.sh", "#!/usr/bin/env bash\necho ok\n")
        self.write_fixture(
            "rel_repo/scripts/ci/b.sh",
            '#!/usr/bin/env bash\nmapfile -t x <<<"$y"\n',
        )
        rc, stdout, stderr = self.run_cli(["--hooks", "--root", str(repo)])
        self.assertEqual(rc, 1, f"stderr={stderr!r}")
        self.assertEqual(stderr, "")
        self.assertEqual(stdout, "scripts/ci/b.sh:2: mapfile\n")

    def test_comment_line_with_mapfile_exits_0(self) -> None:
        """Verify comment lines holding mapfile and other Bash 4+ tokens give exit 0."""
        script = (
            "#!/usr/bin/env bash\n"
            "# mapfile -t items <<<\"$raw\"\n"
            "  # local -A seen=() && echo \"${stem,,}\" |& cat\n"
            "\t# readarray -t rows; coproc p { cat; }\n"
            "printf 'ok\\n'\n"
        )
        planted = self.write_fixture("comment_only.sh", script)
        rc, stdout, stderr = self.run_cli([str(planted)])
        self.assertEqual(rc, 0)
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "")

    def test_clean_bash32_file_exits_0(self) -> None:
        """Verify valid Bash 3.2 constructs and look-alike identifiers give exit 0."""
        script = (
            "#!/usr/bin/env bash\n"
            "set -euo pipefail\n"
            "sample() {\n"
            "  local -a items=()\n"
            "  declare -r mapfile_list='ok'\n"
            "  local row name='Hello'\n"
            "  while IFS= read -r row; do\n"
            "    items+=(\"$row\")\n"
            "  done <<<\"$mapfile_list\"\n"
            "  case \"${name:-,}\" in\n"
            "    *) printf '%s\\n' \"${items[@]}\" \"${name/,/x}\" ;;\n"
            "  esac\n"
            "  printf 'done\\n' >/dev/null 2>&1 || true\n"
            "}\n"
        )
        clean = self.write_fixture("clean_bash32.sh", script)
        rc, stdout, stderr = self.run_cli([str(clean)])
        self.assertEqual(rc, 0)
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "")

    def test_missing_file_exits_3(self) -> None:
        """Verify a missing file path fails closed with exit code 3."""
        missing = self.temp_root / "does_not_exist.sh"
        rc, stdout, stderr = self.run_cli([str(missing)])
        self.assertEqual(rc, 3)
        self.assertEqual(stdout, "")
        self.assertIn("missing", stderr)

    def test_unreadable_files_and_bad_arguments_exit_3(self) -> None:
        """Verify invalid UTF-8, OS read errors, missing lefthook.yml, and bad CLI flags exit 3."""
        bad_utf8 = self.temp_root / "bad_utf8.sh"
        bad_utf8.write_bytes(b"#!/usr/bin/env bash\n\xff\xfe\n")
        rc, _out, _err = self.run_cli([str(bad_utf8)])
        self.assertEqual(rc, 3)

        # Passing a directory instead of a regular file fails closed.
        rc, _out, _err = self.run_cli([str(self.temp_root)])
        self.assertEqual(rc, 3)

        # Missing lefthook.yml in --hooks mode fails closed with exit 3.
        empty_root = self.temp_root / "empty_repo"
        empty_root.mkdir()
        rc, _out, err = self.run_cli(["--hooks", "--root", str(empty_root)])
        self.assertEqual(rc, 3)
        self.assertIn("lefthook.yml", err)

        bad_argvs = [
            [],
            ["--unknown"],
            ["--root", str(self.temp_root)],
            ["--hooks", "extra.sh"],
            ["--hooks", "--root"],
            ["--hooks", "--root="],
            ["--hooks", "--root", str(self.temp_root), "--root", str(self.temp_root)],
            ["--"],
        ]
        for argv in bad_argvs:
            with self.subTest(argv=argv):
                rc, out, _err = self.run_cli(argv)
                self.assertEqual(rc, 3)
                self.assertEqual(out, "")

    @patch.object(Path, "read_text", side_effect=OSError("mock permission denied"))
    def test_read_oserror_exits_3(self, _mock_read: MagicMock) -> None:
        """Verify OSError during file read returns exit code 3."""
        target = self.write_fixture("unreadable.sh", "echo ok\n")
        rc, stdout, stderr = self.run_cli([str(target)])
        self.assertEqual(rc, 3)
        self.assertEqual(stdout, "")
        self.assertIn("cannot read file", stderr)

    def test_file_cap_exceeded_exits_3(self) -> None:
        """Verify exceeding the 4096-file cap returns exit code 3 in path and hooks modes."""
        many_args = [f"file_{idx}.sh" for idx in range(bash32_compat.MAX_FILES + 1)]
        rc, _out, err = self.run_cli(many_args)
        self.assertEqual(rc, 3)
        self.assertIn("4096", err)

        self.write_fixture("cap_repo/lefthook.yml", "pre-push:\n  commands: {}\n")
        for idx in range(3):
            self.write_fixture(f"cap_repo/scripts/hooks/h{idx}.sh", "#!/usr/bin/env bash\n")
        with patch.object(bash32_compat, "MAX_FILES", 2):
            rc, _out, err = self.run_cli(["--hooks", "--root", str(self.temp_root / "cap_repo")])
        self.assertEqual(rc, 3)
        self.assertIn("exceeds limit 2", err)

    def test_hooks_closure_reports_second_script(self) -> None:
        """Verify --hooks follows script references transitively and reports Bash 4+ constructs."""
        repo = self.temp_root / "closure_repo"
        self.write_fixture(
            "closure_repo/lefthook.yml",
            "pre-push:\n  commands:\n    first:\n      run: bash scripts/ci/first.sh\n",
        )
        self.write_fixture(
            "closure_repo/scripts/ci/first.sh",
            "#!/usr/bin/env bash\n# non-existent scripts/ci/absent.sh ignored\nbash scripts/ci/second.sh\n",
        )
        self.write_fixture(
            "closure_repo/scripts/ci/second.sh",
            "#!/usr/bin/env bash\nraw='a'\nmapfile -t items <<<\"$raw\"\n",
        )
        rc, stdout, stderr = self.run_cli(["--hooks", "--root", str(repo)])
        self.assertEqual(rc, 1, f"stderr={stderr!r}")
        self.assertEqual(stderr, "")
        self.assertEqual(stdout, "scripts/ci/second.sh:3: mapfile\n")

    def test_hooks_closure_bounds_to_ten_rounds(self) -> None:
        """Verify transitive closure runs at most 10 expansion rounds."""
        repo = self.temp_root / "chain_repo"
        self.write_fixture(
            "chain_repo/lefthook.yml",
            "pre-push:\n  commands:\n    s0:\n      run: bash scripts/ci/s0.sh\n",
        )
        for idx in range(11):
            self.write_fixture(
                f"chain_repo/scripts/ci/s{idx}.sh",
                f"#!/usr/bin/env bash\nbash scripts/ci/s{idx + 1}.sh\n",
            )
        # s11 is 11 hops after lefthook.yml (beyond 10 closure rounds); s10 is at hop 10.
        self.write_fixture("chain_repo/scripts/ci/s11.sh", "#!/usr/bin/env bash\ncoproc p { cat; }\n")
        ordered, _contents = bash32_compat.collect_hook_reachable(repo)
        self.assertIn("scripts/ci/s10.sh", ordered)
        self.assertNotIn("scripts/ci/s11.sh", ordered)

    def test_real_repository_hooks_clean_and_lefthook_wired(self) -> None:
        """Verify --hooks passes on the real repository root and lefthook pre-push wires bash32-compat."""
        ordered, _contents = bash32_compat.collect_hook_reachable(REPO_ROOT)
        self.assertGreaterEqual(len(ordered), 27)
        self.assertIn("scripts/ci/check-gofumpt.sh", ordered)
        self.assertIn("scripts/ci/check-attribution.sh", ordered)
        self.assertIn("scripts/hooks/lib.sh", ordered)
        rc, stdout, stderr = self.run_cli(["--hooks"])
        self.assertEqual(rc, 0, f"stdout={stdout!r} stderr={stderr!r}")
        self.assertEqual(stdout, "")
        self.assertEqual(stderr, "")

        lines = (REPO_ROOT / "lefthook.yml").read_text(encoding="utf-8").splitlines()
        start = next(i for i, line in enumerate(lines) if line.startswith("pre-push:"))
        block: list[str] = []
        for line in lines[start + 1 :]:
            if line and not line[0].isspace():
                break
            block.append(line)
        flake_idx = block.index("    shell-flake-policy:")
        compat_idx = block.index("    bash32-compat:")
        self.assertGreater(compat_idx, flake_idx)
        self.assertIn(
            "      run: sh .config/lefthook/python.sh -B scripts/ci/bash32_compat.py --hooks",
            block[compat_idx + 1 : compat_idx + 3],
        )


if __name__ == "__main__":
    unittest.main()
