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
            ("array_all_quoted", "#!/usr/bin/env bash\nset -u\nfor x in \"${items[@]}\"; do :; done\n", 3, "${items[@]}"),
            ("array_star_bare", "#!/usr/bin/env bash\necho ${items[*]}\n", 2, "${items[*]}"),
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

    def test_reference_scan_linear_on_long_token(self) -> None:
        """Verify a long token without a script reference is scanned in linear time."""
        text = "# " + "a" * 200_000 + "\n"
        started = time.monotonic()
        refs = bash32_compat._extract_existing_refs(self.temp_root, text, "long.sh")
        self.assertLess(time.monotonic() - started, 1.0)
        self.assertEqual(refs, set())

    def test_line_length_bound_exits_3(self) -> None:
        """Verify a physical line longer than MAX_LINE_CHARS fails closed with exit 3."""
        with patch.object(bash32_compat, "MAX_LINE_CHARS", 16):
            long_line = self.write_fixture("long_line.sh", "echo 12345678901234567\n")
            rc, out, err = self.run_cli([str(long_line)])
        self.assertEqual(rc, 3)
        self.assertEqual(out, "")
        self.assertIn("line length exceeds", err)

    def test_raw_scan_cannot_be_hidden_by_quoting(self) -> None:
        """Verify quotes, heredocs and substitutions never hide a construct from the raw scan."""
        cases = {
            "sq_span.sh": ("printf '%s\\n' 'first\nlast'; mapfile -t rows </dev/null\n", 2),
            "nested.sh": ('x="${y//"\'"/}"\nmapfile -t rows </dev/null\nx="${y//"\'"/}"\n', 2),
            "heredoc_lit.sh": ("printf '%s\\n' '<<EOF'\ndeclare \\\n  -A seen=()\n", 2),
            "heredoc_body.sh": ("cat <<EOF\n'${x,,}'\nEOF\n", 2),
            "heredoc_hash.sh": ("cat <<EOF\n# ${x,,}\nEOF\n", 2),
            "heredoc_cmd.sh": ("a=$(cat <<EOF\ndon't\nEOF\n)\nmapfile -t rows </dev/null\n", 5),
        }
        for name, (content, want_line) in cases.items():
            with self.subTest(name=name):
                planted = self.write_fixture(name, content)
                rc, stdout, _err = self.run_cli([str(planted)])
                self.assertEqual(rc, 1, f"stdout={stdout!r}")
                self.assertTrue(stdout.startswith(f"{planted}:{want_line}: "), stdout)

    def test_comment_continuation_keeps_physical_line_match(self) -> None:
        """Verify a comment ending in a backslash cannot glue the next line's construct out of view."""
        planted = self.write_fixture("comment_cont.sh", "# note\\\nmapfile -t rows </dev/null\n")
        rc, stdout, _err = self.run_cli([str(planted)])
        self.assertEqual(rc, 1, f"stdout={stdout!r}")
        self.assertEqual(stdout, f"{planted}:2: mapfile\n")

    def test_array_guard_requires_matching_open_parameter(self) -> None:
        """Verify only a balanced guard on the expanded array protects its word."""
        cases = (
            '"+${items[@]}"',
            '+"${items[@]}"',
            '${present[@]+"${items[@]}"}',
            '${items2[*]:+prefix"${items[@]}"}',
            '${items[@]:+"${items[@]}"}',
            '${items[@]-"${items[@]}"}',
            '${items[@]+"${items[@]}"} +${items[@]}',
            r'\${items[@]+"${items[@]}"}',
            r'${items[@]+\${other} +${items[@]}}',
            '${items[@]+"${items[@]}"',
            '${items[@]+${other:-ok} +${items[@]}',
        )
        for text in cases:
            with self.subTest(text=text):
                self.assertEqual(
                    bash32_compat.scan_text("bad.sh", text),
                    [bash32_compat.Finding("bad.sh", 1, "${items[@]}")],
                )

    def test_colon_plus_does_not_preserve_empty_elements(self) -> None:
        """Report each expansion relying on a colon-plus guard, including nested guards."""
        cases = (
            ('${items[*]:+prefix"${items[@]}" ${items[*]}}', ["${items[@]}", "${items[*]}"]),
            ('${other[@]+${items[@]:+"${items[*]}"}}', ["${items[*]}"]),
        )
        for text, expected in cases:
            with self.subTest(text=text):
                self.assertEqual(
                    bash32_compat.scan_text("bad.sh", text),
                    [bash32_compat.Finding("bad.sh", 1, value) for value in expected],
                )

    def test_literal_array_openers_do_not_guard_later_expansions(self) -> None:
        """Reject literal openers in quotes, after a PID dollar or behind backquote escapes."""
        cases = (
            """x='${a[@]+'; for i in "${a[@]}"; do :; done; y='}'""",
            """echo '${a[@]+' "${a[@]}" '}'""",
            """echo $'${a[@]+' "${a[@]}" '}'""",
            r"""echo '${a[@]+\' "${a[@]}" '}'""",
            """${a[@]+${b[*]+'x'}"${a[@]}"}""",
            """${a[@]+'x'${a[@]+ok}"${a[@]}"}""",
            'echo $${a[@]+ "${a[@]}" }',
            r'echo `echo \\${a[@]+ "${a[@]}" }`',
        )
        for text in cases:
            with self.subTest(text=text):
                self.assertEqual(
                    bash32_compat.scan_text("bad.sh", text),
                    [bash32_compat.Finding("bad.sh", 1, "${a[@]}")],
                )

    def test_comment_openers_cannot_guard_a_continued_line(self) -> None:
        """Check each physical comment boundary, including those next to shell operators."""
        for separator in " \t;&|()<>`":
            with self.subTest(separator=separator):
                text = "echo hi" + separator + '# ${a[@]+\\\necho "${a[@]}"; y=}'
                self.assertEqual(
                    bash32_compat.scan_text("bad.sh", text),
                    [bash32_compat.Finding("bad.sh", 2, "${a[@]}")],
                )

    def test_array_guard_accepts_prefixes_and_nesting(self) -> None:
        """Verify guard lookup includes outer scopes and preserves repeated names."""
        cases = (
            '${items[@]+prefix"${items[@]}"}',
            '${items[*]+prefix"${items[@]}" ${items[*]}}',
            '${other[@]+${items[@]+"${items[*]}"}}',
            'echo "${x#y}" ${#a[@]} ${a[@]+"${a[@]}"}',
            """echo 'ok' ${a[@]+"${a[@]}"} # note""",
            """${a[@]+'x'${a[@]+"${a[@]}"}}""",
            'echo $$${a[@]+"${a[@]}"}',
            'echo `echo ${a[@]+"${a[@]}"}`',
            '${items[@]+${other[@]+prefix"${items[@]}"}}',
            '${items[@]+${items[*]+ok}${other:-ok}"${items[@]}"}',
            r'\\${items[@]+prefix"${items[@]}"}',
        )
        for text in cases:
            with self.subTest(text=text):
                self.assertEqual(bash32_compat.scan_text("ok.sh", text), [])

    def test_quoted_brace_does_not_close_a_guard(self) -> None:
        """Only an unquoted brace closes its own parameter; a plain newline still ends the guard."""
        finding = [(1, "${items[@]}")]
        cases = (
            ('${items[@]+"}" "${items[@]}"}', []),
            ('"${items[@]+"}" "${items[@]}"}"', []),
            ('${items[@]+"${other}" "${items[@]}"}', []),
            ('${items[@]+"${other:-"}"}" "${items[@]}"}', []),
            ('${items[@]+"x"} "${items[@]}"', finding),
            ('${items[@]+"}"} "${items[@]}"', finding),
            ('${items[@]+\\"} "${items[@]}"', finding),
            ("${items[@]+'\"'} ${items[@]}", finding),
            ('${items[@]+"} "${items[@]}"', finding),
            ('${items[@]+"x\n${items[@]}"}', [(2, "${items[@]}")]),
        )
        for text, expected in cases:
            with self.subTest(text=text):
                found = bash32_compat.scan_text("guard.sh", text)
                self.assertEqual([(f.line, f.construct) for f in found], expected)

    def test_array_inside_another_construct_keeps_finding_order(self) -> None:
        """Verify a case conversion cannot consume an unguarded array unnoticed."""
        text = "mapfile ${name,,${items[*]}} ${other[@]+${name^^${other[*]}}} |& cat"
        expected = ["mapfile", "${name,,${items[*]}", "${items[*]}", "${name^^${other[*]}", "|&"]
        self.assertEqual(
            bash32_compat.scan_text("nested.sh", text),
            [bash32_compat.Finding("nested.sh", 1, value) for value in expected],
        )

    def test_array_guard_continuation_uses_exact_position(self) -> None:
        """Verify joined guards protect only their own occurrences and stop at comments."""
        guarded = '${items[@]+\\\n"${items[@]}"}'
        cases = (
            (guarded, []),
            ('${items[*]+pre\\\nfix"${items[@]}"\\\n}', []),
            ('${items[*]:+pre\\\nfix"${items[@]}"\\\n}', [(2, "${items[@]}")]),
            ("echo hi;# " + guarded, [(2, "${items[@]}")]),
            ("echo hi;# note\\\n" + guarded, []),
            ('echo hi # ${items[@]+"${items[@]}"}', [(1, "${items[@]}")]),
            ('echo hi # ${items[\\\n@]+"${items[@]}"}', [(2, "${items[@]}")]),
            (guarded + " mapfile +${items[@]} |& cat", [(2, "mapfile"), (2, "${items[@]}"), (2, "|&")]),
            ('${other[@]+\\\n"${items[@]}"}', [(2, "${items[@]}")]),
            ("  \t# " + guarded, [(2, "${items[@]}")]),
            ('# ${items[@]+\\\nprefix\\\n"${items[@]}"}', [(3, "${items[@]}")]),
            ("# note\\\n" + guarded, []),
        )
        for text, expected in cases:
            with self.subTest(text=text):
                self.assertEqual(
                    bash32_compat.scan_text("continued.sh", text),
                    [bash32_compat.Finding("continued.sh", line, value) for line, value in expected],
                )

    def test_array_guard_scan_linear_on_deep_nesting(self) -> None:
        """Verify deep nesting and many guarded expansions stay within the scan budget."""
        depth = 20_000
        text = "${items[@]+" + "${other[*]+" * depth + "${items[@]}" * depth + "}" * (depth + 1)
        started = time.monotonic()
        findings = bash32_compat.scan_text("long.sh", text + " +${items[@]}")
        self.assertLess(time.monotonic() - started, 1.0)
        self.assertEqual(findings, [bash32_compat.Finding("long.sh", 1, "${items[@]}")])

    def test_array_guard_scan_linear_across_single_quotes(self) -> None:
        """Invalidate deep stacks repeatedly without walking every enclosing parameter per quote."""
        depth = 20_000
        text = "${items[@]+" * depth + "''" * depth + "${items[@]}" + "}" * depth
        started = time.monotonic()
        findings = bash32_compat.scan_text("long.sh", text)
        self.assertLess(time.monotonic() - started, 1.0)
        self.assertEqual(findings, [bash32_compat.Finding("long.sh", 1, "${items[@]}")])

    def test_array_match_cap_applies_before_deduplication(self) -> None:
        """Verify repeated unguarded occurrences still count toward the match limit."""
        text = "+${items[@]}" * (bash32_compat.MAX_MATCHES_PER_LINE + 1)
        with self.assertRaisesRegex(bash32_compat.CompatError, "match count exceeds"):
            bash32_compat.scan_text("many.sh", text)

    def test_construct_scan_linear_on_unclosed_spans(self) -> None:
        """Verify unclosed case-change bodies and subscripts scan in linear time."""
        inputs = {
            "case_change.sh": "${a,,\\\n" * 20_000 + "echo\n",
            "subscript.sh": "# " + "${a[" * 40_000 + "\n",
        }
        for name, content in inputs.items():
            with self.subTest(name=name):
                started = time.monotonic()
                findings = bash32_compat.scan_text(name, content)
                self.assertEqual(findings, [])
                self.assertLess(time.monotonic() - started, 1.0)

    def test_allow_marker_needs_a_reason(self) -> None:
        """Verify text naming a construct fails unless its line carries an allow marker with a reason."""
        cases = {
            "string.sh": ('echo "mapfile is unavailable"\n', 1),
            "comment.sh": ("echo ok # mapfile is unavailable\n", 1),
            "allowed.sh": ('echo "mapfile is unavailable"  # bash32-compat: allow message text\n', 0),
            "bare_marker.sh": ('echo "mapfile is unavailable"  # bash32-compat: allow\n', 1),
            "full_comment.sh": ("# mapfile needs Bash 4\necho ok\n", 1),
            "allowed_comment.sh": ("# mapfile needs Bash 4  # bash32-compat: allow comment text\necho ok\n", 0),
        }
        for name, (content, want_rc) in cases.items():
            with self.subTest(name=name):
                planted = self.write_fixture(name, content)
                rc, stdout, _err = self.run_cli([str(planted)])
                self.assertEqual(rc, want_rc, f"stdout={stdout!r}")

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

    def test_comment_lines_need_allow_marker(self) -> None:
        """Verify comment lines naming Bash 4+ tokens pass only with a reasoned allow marker."""
        marker = "  # bash32-compat: allow comment text"
        script = (
            "#!/usr/bin/env bash\n"
            f"# mapfile -t items <<<\"$raw\"{marker}\n"
            f"  # local -A seen=() && echo \"${{stem,,}}\" |& cat{marker}\n"
            f"\t# readarray -t rows; coproc p {{ cat; }}{marker}\n"
            "printf 'ok\\n'\n"
        )
        marked = self.write_fixture("comment_marked.sh", script)
        rc, stdout, stderr = self.run_cli([str(marked)])
        self.assertEqual((rc, stdout, stderr), (0, "", ""))
        unmarked = self.write_fixture("comment_unmarked.sh", script.replace(marker, ""))
        rc, stdout, _err = self.run_cli([str(unmarked)])
        self.assertEqual(rc, 1)
        reported = {line.split(": ")[0] for line in stdout.splitlines()}
        self.assertEqual(reported, {f"{unmarked}:{n}" for n in (2, 3, 4)})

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
            "    *) printf '%s\\n' ${items[@]+\"${items[@]}\"} \"${#items[@]}\" \"${name/,/x}\" ;;\n"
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

    def test_hooks_closure_fails_closed_past_ten_rounds(self) -> None:
        """Verify a 10-round chain is followed in full and a longer chain fails closed."""
        for length, complete in ((10, True), (12, False)):
            with self.subTest(length=length):
                repo = self.temp_root / f"chain_{length}"
                self.write_fixture(
                    f"chain_{length}/lefthook.yml",
                    "pre-push:\n  commands:\n    s0:\n      run: bash scripts/ci/s0.sh\n",
                )
                for idx in range(length - 1):
                    self.write_fixture(
                        f"chain_{length}/scripts/ci/s{idx}.sh",
                        f"#!/usr/bin/env bash\nbash scripts/ci/s{idx + 1}.sh\n",
                    )
                last = f"scripts/ci/s{length - 1}.sh"
                self.write_fixture(f"chain_{length}/{last}", "#!/usr/bin/env bash\ncoproc p { cat; }\n")
                if complete:
                    ordered, _contents = bash32_compat.collect_hook_reachable(repo)
                    self.assertIn(last, ordered)
                else:
                    with self.assertRaisesRegex(bash32_compat.CompatError, "exceeds 10 rounds"):
                        bash32_compat.collect_hook_reachable(repo)
                    rc, out, err = self.run_cli(["--hooks", "--root", str(repo)])
                    self.assertEqual(rc, 3)
                    self.assertEqual(out, "")
                    self.assertIn("exceeds 10 rounds", err)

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
