# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

"""Unit tests for shfmt-backed discarded interpreter stdout policy."""

from __future__ import annotations

import io
import itertools
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from collections import Counter
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))

import discarded_stdout_policy as policy
import docstring_coverage_policy

# Migrated CASES rows plus shfmt-AST cases; shfmt places cont-leading-backslash at token line 3.
GUARD_CASES: tuple[tuple[str, int, str, str], ...] = (
    ("report", 2, "cmd-bash", "#!/usr/bin/env bash\nbash check.sh >/dev/null"),
    ("report", 2, "cmd-sh", "#!/usr/bin/env bash\nsh check.sh >/dev/null"),
    ("report", 2, "cmd-python3", "#!/usr/bin/env bash\npython3 check.py >/dev/null"),
    ("report", 2, "spell-spaced", "#!/usr/bin/env bash\nbash check.sh > /dev/null"),
    ("report", 2, "spell-fd1", "#!/usr/bin/env bash\nbash check.sh 1>/dev/null"),
    ("report", 2, "spell-amp", "#!/usr/bin/env bash\nbash check.sh &>/dev/null"),
    ("report", 2, "spell-2to1", "#!/usr/bin/env bash\nbash check.sh >/dev/null 2>&1"),
    ("report", 2, "spell-before-cmd", "#!/usr/bin/env bash\n>/dev/null bash check.sh"),
    ("report", 2, "spell-before-2to1", "#!/usr/bin/env bash\n>/dev/null 2>&1 bash check.sh"),
    ("report", 2, "spell-middle", "#!/usr/bin/env bash\nbash >/dev/null check.sh --flag"),
    ("report", 2, "spell-trailing-comment", "#!/usr/bin/env bash\nbash check.sh >/dev/null # quiet"),
    ("report", 2, "prefix-blanks", "#!/usr/bin/env bash\n\t  bash check.sh >/dev/null"),
    ("report", 2, "prefix-subshell-cd", '#!/usr/bin/env bash\n(cd "$repo" && bash "$check" "$a") >/dev/null'),
    ("report", 2, "prefix-assign-plain", "#!/usr/bin/env bash\nFOO=1 BAR=two sh check.sh >/dev/null"),
    ("report", 2, "prefix-assign-dquote-blanks", '#!/usr/bin/env bash\nFOO="two words" bash check.sh >/dev/null'),
    ("report", 2, "prefix-assign-multiline-quote", '#!/usr/bin/env bash\nFOO="line one\nline two" bash check.sh >/dev/null'),
    ("report", 2, "prefix-assign-squote-blanks", "#!/usr/bin/env bash\nFOO='two words' bash check.sh >/dev/null"),
    ("report", 2, "prefix-assign-escaped-dquote", '#!/usr/bin/env bash\nFOO="a \\" b" bash check.sh >/dev/null'),
    ("report", 2, "prefix-assign-squote-backslash", "#!/usr/bin/env bash\nFOO='a\\' bash check.sh >/dev/null"),
    ("report", 2, "prefix-assign-ansi-c", "#!/usr/bin/env bash\nFOO=$'don\\'t skip' bash check.sh >/dev/null"),
    ("report", 2, "prefix-assign-escaped-blank", "#!/usr/bin/env bash\nFOO=two\\ words bash check.sh >/dev/null"),
    ("report", 2, "prefix-env-by-path", "#!/usr/bin/env bash\n/usr/bin/env bash check.sh >/dev/null"),
    ("report", 2, "prefix-env-flag", "#!/usr/bin/env bash\nenv -i bash check.sh >/dev/null"),
    ("report", 2, "prefix-env-unset", "#!/usr/bin/env bash\nenv -u TERRAFORM_BIN bash check.sh >/dev/null"),
    ("report", 2, "prefix-env-long-unset", "#!/usr/bin/env bash\nenv --unset=TERRAFORM_BIN python3 check.py >/dev/null"),
    ("report", 2, "prefix-env-assign-redir", '#!/usr/bin/env bash\nenv FOO="a b" >/dev/null 2>&1 bash check.sh'),
    ("report", 2, "prefix-combined", '#!/usr/bin/env bash\n(cd "$repo" && A="1 2" env -i -u B C=3 python3 check.py) >/dev/null'),
    ("report", 3, "cont-first-line", '#!/usr/bin/env bash\n\nFOO=1 bash check.sh \\\n\t--root "$root" \\\n\t>/dev/null'),
    ("report", 3, "cont-leading-backslash", "#!/usr/bin/env bash\n\\\nbash check.sh >/dev/null"),
    ("report", 3, "comment-trailing-backslash", "#!/usr/bin/env bash\n# comment ending in backslash \\\nbash check.sh >/dev/null"),
    ("report", 2, "hash-in-word", "#!/usr/bin/env bash\nbash check#1.sh >/dev/null"),
    ("report", 3, "herestring-not-heredoc", "#!/usr/bin/env bash\ncat <<<EOF\nbash check.sh >/dev/null"),
    ("report", 5, "heredoc-after-end", "#!/usr/bin/env bash\ncat <<'EOF'\nok\nEOF\nbash check.sh >/dev/null"),
    ("report", 5, "heredoc-spaced-after-end", '#!/usr/bin/env bash\ncat << "EOF"\nok\nEOF\nbash check.sh >/dev/null'),
    ("report", 5, "heredoc-dashed-after-end", "#!/usr/bin/env bash\ncat <<-'EOF'\n\tok\n\tEOF\nbash check.sh >/dev/null"),
    ("accept", 0, "not-if", "#!/usr/bin/env bash\nif bash check.sh >/dev/null; then :; fi"),
    ("accept", 0, "not-elif", "#!/usr/bin/env bash\nif false; then :;\nelif bash check.sh >/dev/null; then :; fi"),
    ("accept", 0, "not-while", "#!/usr/bin/env bash\nwhile bash check.sh >/dev/null; do break; done"),
    ("accept", 0, "not-until", "#!/usr/bin/env bash\nuntil bash check.sh >/dev/null; do break; done"),
    ("accept", 0, "not-bang", "#!/usr/bin/env bash\n! bash check.sh >/dev/null"),
    ("accept", 0, "not-saved-status", "#!/usr/bin/env bash\nbash check.sh >/dev/null || status=$?"),
    ("accept", 0, "not-saved-status-quoted", '#!/usr/bin/env bash\n(cd "$repo" && bash check.sh) >/dev/null 2>&1 || status="$?"'),
    ("accept", 0, "not-comment-col1", "#!/usr/bin/env bash\n# bash check.sh >/dev/null"),
    ("accept", 0, "not-comment-indented", "#!/usr/bin/env bash\n\t# bash check.sh >/dev/null"),
    ("accept", 0, "not-comment-redirect", "#!/usr/bin/env bash\nbash check.sh # >/dev/null"),
    ("accept", 0, "not-heredoc-quoted", "#!/usr/bin/env bash\ncat <<'EOF'\nbash check.sh >/dev/null\nEOF"),
    ("accept", 0, "not-heredoc-spaced", '#!/usr/bin/env bash\ncat << "EOF"\nsh check.sh >/dev/null\nEOF'),
    ("accept", 0, "not-heredoc-dashed", "#!/usr/bin/env bash\ncat <<-'EOF'\n\tpython3 check.py >/dev/null\n\tEOF"),
    ("accept", 0, "not-printf-single", "#!/usr/bin/env bash\nprintf '%s\\n' 'bash check.sh >/dev/null'"),
    ("accept", 0, "not-printf-multiline", "#!/usr/bin/env bash\nprintf '%s\\n' '\nbash check.sh >/dev/null\n'"),
    ("accept", 0, "not-stderr-only", "#!/usr/bin/env bash\nbash check.sh 2>/dev/null"),
    ("report", 2, "digit-ends-word", "#!/usr/bin/env bash\nbash x2>/dev/null"),
    ("report", 2, "fd1-leading-zeros", f"#!/usr/bin/env bash\nbash check.sh {'0' * 5000}1>/dev/null"),
    ("accept", 0, "not-expect-failure", "#!/usr/bin/env bash\nexpect_failure bash check.sh >/dev/null"),
    ("accept", 0, "not-expect-failure-matching", "#!/usr/bin/env bash\nexpect_failure_matching 'boom' bash check.sh >/dev/null"),
    ("accept", 0, "not-wrapper-function", "#!/usr/bin/env bash\nrun_policy >/dev/null\nrun_installer >/dev/null"),
    ("accept", 0, "not-sh-prefix-command", "#!/usr/bin/env bash\nshellcheck check.sh >/dev/null"),
    ("accept", 0, "not-devnull-prefix-path", "#!/usr/bin/env bash\nbash check.sh >/dev/null.log"),
    ("accept", 0, "not-stdin-devnull", "#!/usr/bin/env bash\npython3 check.py </dev/null"),
    ("report", 2, "semicolon-trailing-assign", "#!/usr/bin/env bash\nbash a >/dev/null; x=1"),
    ("report", 2, "inner-subshell-redir", "#!/usr/bin/env bash\n(cd x && bash a >/dev/null)"),
    ("report", 2, "env-short-chdir", "#!/usr/bin/env bash\nenv -C /x bash a >/dev/null"),
    ("report", 2, "env-short-argv0", "#!/usr/bin/env bash\nenv -a zero bash a >/dev/null"),
    ("report", 2, "env-short-unset-attached", "#!/usr/bin/env bash\nenv -uX bash a >/dev/null"),
    ("report", 2, "env-short-unset-dyn", '#!/usr/bin/env bash\nenv -u"$x" bash a >/dev/null'),
    ("report", 2, "env-long-unset-sep", "#!/usr/bin/env bash\nenv --unset X bash a >/dev/null"),
    ("report", 2, "env-long-chdir-sep", "#!/usr/bin/env bash\nenv --chdir /x bash a >/dev/null"),
    ("report", 2, "env-long-argv0-sep", "#!/usr/bin/env bash\nenv --argv0 zero bash a >/dev/null"),
    ("report", 2, "env-short-split", '#!/usr/bin/env bash\nenv -S "bash a" >/dev/null'),
    ("report", 2, "env-long-split-sep", '#!/usr/bin/env bash\nenv --split-string "bash a" >/dev/null'),
    ("report", 2, "env-long-split-eq", '#!/usr/bin/env bash\nenv --split-string="bash a" >/dev/null'),
    ("report", 2, "env-dynamic-assign", '#!/usr/bin/env bash\nenv FOO="$x" bash a >/dev/null'),
    ("report", 2, "path-bin-bash", "#!/usr/bin/env bash\n/bin/bash a >/dev/null"),
    ("report", 2, "compound-block", "#!/usr/bin/env bash\n{ bash a; } >/dev/null"),
    ("report", 2, "redir-append", "#!/usr/bin/env bash\nbash a >>/dev/null"),
    ("report", 2, "redir-clobber", "#!/usr/bin/env bash\nbash a >|/dev/null"),
    ("report", 2, "redir-dup-devnull", "#!/usr/bin/env bash\nbash a >&/dev/null"),
    ("report", 2, "redir-amp-append", "#!/usr/bin/env bash\nbash a &>>/dev/null"),
    ("report", 2, "redir-file-then-devnull", "#!/usr/bin/env bash\nbash a >file >/dev/null"),
    ("report", 2, "quote-sgl-devnull", "#!/usr/bin/env bash\nbash a >'/dev/null'"),
    ("report", 2, "quote-dbl-devnull", '#!/usr/bin/env bash\nbash a >"/dev/null"'),
    ("report", 2, "redir-tight-arg", "#!/usr/bin/env bash\nbash a>/dev/null"),
    ("report", 2, "leading-stderr-redir", "#!/usr/bin/env bash\n2>/dev/null bash a >/dev/null"),
    ("report", 2, "assign-cmdsubst-space", "#!/usr/bin/env bash\nA=$(foo bar) bash a >/dev/null"),
    ("report", 2, "one-line-function", "#!/usr/bin/env bash\nf() { bash a >/dev/null; }"),
    ("report", 2, "one-line-for-loop", "#!/usr/bin/env bash\nfor x in 1 2; do bash a >/dev/null; done"),
    ("report", 3, "arithm-shift-before-report", "#!/usr/bin/env bash\nx=$(( 1 << 2 ))\nbash a >/dev/null"),
    ("report", 2, "subshell-and-left", "#!/usr/bin/env bash\n(bash a && echo ok) >/dev/null"),
    ("report", 2, "subshell-or-left", "#!/usr/bin/env bash\n(bash a || echo fallback) >/dev/null"),
    ("report", 2, "subshell-pipe-into-bash", "#!/usr/bin/env bash\n(grep x | bash a) >/dev/null"),
    ("report", 3, "block-nested-devnull-once", "#!/usr/bin/env bash\n{\n\tbash a >/dev/null\n} >/dev/null"),
    ("report", 2, "compound-while-redir", "#!/usr/bin/env bash\nwhile cond; do bash a; break; done >/dev/null"),
    ("report", 2, "compound-for-redir", "#!/usr/bin/env bash\nfor x in 1; do bash a; done >/dev/null"),
    ("report", 2, "compound-case-redir", "#!/usr/bin/env bash\ncase $x in *) bash a ;; esac >/dev/null"),
    ("report", 2, "compound-if-then-redir", "#!/usr/bin/env bash\nif cond; then bash a; fi >/dev/null"),
    ("report", 2, "compound-if-else-redir", "#!/usr/bin/env bash\nif cond; then :; else bash a; fi >/dev/null"),
    ("report", 2, "and-status-not-exempt", "#!/usr/bin/env bash\nbash a >/dev/null && status=$?"),
    ("report", 2, "or-cmd-not-exempt", "#!/usr/bin/env bash\nbash a >/dev/null || echo fallback"),
    ("report", 2, "or-subshell-status", "#!/usr/bin/env bash\nbash a >/dev/null || (status=$?)"),
    ("report", 2, "or-assign-with-cmd", "#!/usr/bin/env bash\nbash a >/dev/null || status=$? echo hi"),
    ("report", 2, "or-two-assigns", "#!/usr/bin/env bash\nbash a >/dev/null || status=$? a=1"),
    ("report", 2, "or-quoted-status-suffix", '#!/usr/bin/env bash\nbash a >/dev/null || status="$?"x'),
    ("report", 2, "or-quoted-multi-parts", '#!/usr/bin/env bash\nbash a >/dev/null || status="$?x"'),
    ("report", 2, "or-literal-assign", "#!/usr/bin/env bash\nbash a >/dev/null || status=0"),
    ("report", 2, "or-braced-status", "#!/usr/bin/env bash\nbash a >/dev/null || status=${?}"),
    ("report", 2, "or-other-param", "#!/usr/bin/env bash\nbash a >/dev/null || status=$other"),
    ("accept", 0, "pipe-into-grep", "#!/usr/bin/env bash\nbash a | grep x >/dev/null"),
    ("accept", 0, "subshell-pipe-into-grep", "#!/usr/bin/env bash\n(bash a | grep x) >/dev/null"),
    ("accept", 0, "file-redir-then-grep", '#!/usr/bin/env bash\nbash a >"$o"; grep x "$o" >/dev/null'),
    ("accept", 0, "saved-status-then-echo", "#!/usr/bin/env bash\nbash a >/dev/null || status=$?; echo x"),
    ("report", 2, "redir-overridden-to-file", "#!/usr/bin/env bash\nbash a >/dev/null >file"),
    ("accept", 0, "dynamic-devnull-suffix", '#!/usr/bin/env bash\nbash a >/dev/null"$ext"'),
    ("report", 2, "env-no-command", "#!/usr/bin/env bash\nenv -u X >/dev/null"),
    ("report", 2, "env-post-assign-dash", "#!/usr/bin/env bash\nenv FOO=1 -S >/dev/null"),
    ("report", 2, "env-double-dash", "#!/usr/bin/env bash\nenv -- -S >/dev/null"),
    ("report", 2, "env-dynamic-cmd", '#!/usr/bin/env bash\nenv "$cmd" a >/dev/null'),
    ("accept", 0, "bare-assign-redir", "#!/usr/bin/env bash\nFOO=1 >/dev/null"),
    ("accept", 0, "dynamic-cmd", '#!/usr/bin/env bash\n"$cmd" a >/dev/null'),
    ("accept", 0, "block-saved-status", "#!/usr/bin/env bash\n{ bash a || status=$?; } >/dev/null"),
    ("accept", 0, "block-inner-bang", "#!/usr/bin/env bash\n{ ! bash a; } >/dev/null"),
    ("accept", 0, "subshell-inner-file-redir", "#!/usr/bin/env bash\n(cd x && bash a >file) >/dev/null"),
    ("accept", 0, "if-compound-cond", "#!/usr/bin/env bash\nif a && bash b >/dev/null; then :; fi"),
    ("accept", 0, "heredoc-unquoted-text", "#!/usr/bin/env bash\ncat <<EOF\nbash a >/dev/null\nEOF"),
    ("report", 3, "heredoc-unquoted-cmdsubst", "#!/usr/bin/env bash\ncat <<EOF\n$(bash a >/dev/null)\nEOF"),
    ("accept", 0, "heredoc-quoted-cmdsubst", "#!/usr/bin/env bash\ncat <<'EOF'\n$(bash a >/dev/null)\nEOF"),
    ("accept", 0, "heredoc-cmdsubst-kept", "#!/usr/bin/env bash\ncat <<EOF\n$(bash a)\nEOF"),
    ("report", 3, "heredoc-after-fd2-null", "#!/usr/bin/env bash\ncat 2>/dev/null <<EOF\n$(bash a >&2)\nEOF"),
    ("accept", 0, "heredoc-before-fd2-null", "#!/usr/bin/env bash\ncat <<EOF 2>/dev/null\n$(bash a >&2)\nEOF"),
    ("report", 2, "herestring-after-fd2-null", '#!/usr/bin/env bash\ncat 2>/dev/null <<<"$(bash a >&2)"'),
    ("accept", 0, "herestring-before-fd2-null", '#!/usr/bin/env bash\ncat <<<"$(bash a >&2)" 2>/dev/null'),
    ("report", 2, "block-herestring-after-fd2-null", '#!/usr/bin/env bash\n{ cat; } 2>/dev/null <<<"$(bash a >&2)"'),
    ("accept", 0, "block-herestring-before-fd2-null", '#!/usr/bin/env bash\n{ cat; } <<<"$(bash a >&2)" 2>/dev/null'),
    ("report", 2, "herestring-before-implied-copy", '#!/usr/bin/env bash\n{ cat <<<"$(bash a >&2)" |& cat; } 2>/dev/null'),
    ("accept", 0, "pipe-left-under-stdout-null", "#!/usr/bin/env bash\n{ bash a | cat >file; } >/dev/null"),
    ("report", 2, "dup-1to1-after-null", "#!/usr/bin/env bash\nbash a >/dev/null 1>&1"),
    ("report", 2, "dup-1to1-alone", "#!/usr/bin/env bash\nbash a 1>&1"),
    ("report", 2, "block-inner-1to1-inherits-null", "#!/usr/bin/env bash\n{ bash a 1>&1; } >/dev/null"),
    ("report", 2, "dup-stdout-from-null-stderr", "#!/usr/bin/env bash\nbash a 2>/dev/null >&2"),
    ("accept", 0, "dup-1to2-alone", "#!/usr/bin/env bash\nbash a 1>&2"),
    ("report", 2, "dup-1to2-after-null", "#!/usr/bin/env bash\nbash a >/dev/null 1>&2"),
    ("accept", 0, "block-1to2-then-file", "#!/usr/bin/env bash\n{ bash a 1>&2 >saved.log; } >/dev/null"),
    ("accept", 0, "block-1to2-then-append", "#!/usr/bin/env bash\n{ bash a 1>&2 >>saved.log; } >/dev/null"),
    ("accept", 0, "block-1to2-then-clobber", "#!/usr/bin/env bash\n{ bash a 1>&2 >|saved.log; } >/dev/null"),
    ("accept", 0, "block-1to2-then-amp-file", "#!/usr/bin/env bash\n{ bash a 1>&2 &>saved.log; } >/dev/null"),
    ("accept", 0, "block-1to2-then-dup-file", "#!/usr/bin/env bash\n{ bash a 1>&2 >&saved.log; } >/dev/null"),
    ("accept", 0, "fd2-null-1to2-then-file", "#!/usr/bin/env bash\nbash a 2>/dev/null 1>&2 >saved.log"),
    ("report", 2, "block-file-then-1to2", "#!/usr/bin/env bash\n{ bash a >saved.log 1>&2; } >/dev/null 2>&1"),
    ("report", 2, "block-append-then-1to2", "#!/usr/bin/env bash\n{ bash a >>saved.log 1>&2; } >/dev/null 2>&1"),
    ("report", 2, "file-then-1to2-fd2-null", "#!/usr/bin/env bash\nbash a >saved.log 2>/dev/null 1>&2"),
    ("accept", 0, "1to2-then-fd2-null", "#!/usr/bin/env bash\nbash a 1>&2 2>/dev/null"),
    ("accept", 0, "block-inner-1to2-in-null", "#!/usr/bin/env bash\n{ bash a 1>&2; } >/dev/null"),
    ("report", 2, "block-inner-1to2-both-null", "#!/usr/bin/env bash\n{ bash a 1>&2; } >/dev/null 2>&1"),
    ("report", 2, "dup-roundtrip-3-alone", "#!/usr/bin/env bash\nbash a 3>&1 1>&3"),
    ("report", 2, "block-inner-roundtrip-3-inherits-null", "#!/usr/bin/env bash\n{ bash a 3>&1 1>&3; } >/dev/null"),
    ("report", 2, "dup-saved-stdout-restored", "#!/usr/bin/env bash\nbash a 3>&1 >/dev/null 1>&3"),
    ("report", 2, "dup-from-fd3-null", "#!/usr/bin/env bash\nbash a 3>/dev/null 1>&3"),
    ("report", 2, "amp-redir-sets-fd2-null", "#!/usr/bin/env bash\nbash a &>/dev/null 1>&2"),
    ("accept", 0, "amp-redir-sets-fd2-file", "#!/usr/bin/env bash\nbash a 2>/dev/null &>file 1>&2"),
    ("report", 2, "amp-append-sets-fd2-null", "#!/usr/bin/env bash\nbash a &>>/dev/null 1>&2"),
    ("accept", 0, "amp-append-sets-fd2-file", "#!/usr/bin/env bash\nbash a 2>/dev/null &>>file 1>&2"),
    ("report", 2, "dup-word-sets-fd2-null", "#!/usr/bin/env bash\nbash a >&/dev/null 1>&2"),
    ("accept", 0, "dup-word-sets-fd2-file", "#!/usr/bin/env bash\nbash a 2>/dev/null >&file 1>&2"),
    ("report", 2, "append-fd2-null-copied", "#!/usr/bin/env bash\nbash a 2>>/dev/null 1>&2"),
    ("report", 2, "append-overrides-null", "#!/usr/bin/env bash\nbash a >/dev/null >>file"),
    ("report", 2, "clobber-fd2-null-copied", "#!/usr/bin/env bash\nbash a 2>|/dev/null 1>&2"),
    ("report", 2, "clobber-overrides-null", "#!/usr/bin/env bash\nbash a >/dev/null >|file"),
    ("report", 2, "rw-explicit-fd1-null", "#!/usr/bin/env bash\nbash a 1<>/dev/null"),
    ("report", 2, "rw-default-fd0-null", "#!/usr/bin/env bash\nbash a <>/dev/null"),
    ("report", 2, "in-explicit-fd1-null", "#!/usr/bin/env bash\nbash a 1</dev/null"),
    ("report", 2, "in-explicit-fd1-file", "#!/usr/bin/env bash\nbash a >/dev/null 1<file"),
    ("report", 2, "indup-fd1-from-null-stdin", "#!/usr/bin/env bash\nbash a </dev/null 1<&0"),
    ("report", 2, "indup-fd1-from-inherited-stdin", "#!/usr/bin/env bash\nbash a >/dev/null 1<&0"),
    ("report", 2, "indup-default-fd0-keeps-null-stdout", "#!/usr/bin/env bash\nbash a >/dev/null <&0"),
    ("report", 2, "move-fd3-null-to-stdout", "#!/usr/bin/env bash\nbash a 3>/dev/null >&3-"),
    ("report", 2, "move-fd3-saved-stdout-restored", "#!/usr/bin/env bash\nbash a 3>&1 >/dev/null 1>&3-"),
    ("report", 2, "move-closes-source-fd3", "#!/usr/bin/env bash\nbash a 3>/dev/null 2>&3- 1>&3"),
    ("report", 2, "inmove-fd3-null-to-stdout", "#!/usr/bin/env bash\nbash a 3>/dev/null 1<&3-"),
    ("report", 2, "close-stdout-after-null", "#!/usr/bin/env bash\nbash a >/dev/null >&-"),
    ("report", 2, "close-stderr-keeps-null-stdout", "#!/usr/bin/env bash\nbash a >/dev/null 2>&-"),
    ("report", 2, "inclose-fd1-after-null", "#!/usr/bin/env bash\nbash a >/dev/null 1<&-"),
    ("report", 2, "inclose-stdin-keeps-null-stdout", "#!/usr/bin/env bash\nbash a >/dev/null <&-"),
    ("report", 2, "dup-dynamic-source-after-null", '#!/usr/bin/env bash\nbash a >/dev/null 1>&"$fd"'),
    ("report", 2, "dup-unknown-source-after-null", "#!/usr/bin/env bash\nbash a >/dev/null 1>&unknown"),
    ("report", 2, "dup-dynamic-stderr-then-null", '#!/usr/bin/env bash\nbash a 2>&"$fd" >/dev/null'),
    ("report", 2, "named-fd-to-null", "#!/usr/bin/env bash\nbash a {fd}>/dev/null"),
    ("report", 2, "named-fd-keeps-null-stdout", "#!/usr/bin/env bash\nbash a >/dev/null {fd}>file"),
    ("report", 2, "unquoted-escaped-cmd", "#!/usr/bin/env bash\n\\bash a >/dev/null"),
    ("report", 2, "unquoted-escaped-devnull", "#!/usr/bin/env bash\nbash a >/dev/nu\\ll"),
    ("accept", 0, "unquoted-escaped-non-interp", "#!/usr/bin/env bash\n\\true a >/dev/nu\\ll"),
    ("report", 2, "unquoted-line-cont-cmd-and-null", "#!/usr/bin/env bash\nba\\\nsh a >/dev/nu\\\nll"),
    ("accept", 0, "unquoted-line-cont-non-interp", "#!/usr/bin/env bash\ntr\\\nue a >/dev/null"),
    ("accept", 0, "unquoted-escaped-backslash-before-cont", "#!/usr/bin/env bash\nbash a >/dev/nu\\\\\\\nll"),
    ("report", 2, "unquoted-escaped-backslash-in-split", "#!/usr/bin/env bash\nenv -S \\\\\\\ntrue >/dev/null"),
    ("report", 2, "dquote-line-cont-cmd-and-null", '#!/usr/bin/env bash\n"ba\\\nsh" a >"/dev/nu\\\nll"'),
    ("accept", 0, "dquote-keeps-backslash-before-b", '#!/usr/bin/env bash\n"\\bash" a >/dev/null'),
    ("accept", 0, "dquote-keeps-backslash-in-target", '#!/usr/bin/env bash\nbash a >"/dev/nu\\ll"'),
    ("report", 2, "dquote-escaped-dollar-in-split", '#!/usr/bin/env bash\nenv -S "true \\$x" >/dev/null'),
    ("report", 2, "dquote-escaped-quote-in-split", '#!/usr/bin/env bash\nenv -S "true \\"a\\"" >/dev/null'),
    ("report", 2, "dquote-escaped-backslash-in-split", '#!/usr/bin/env bash\nenv -S "true \\\\a" >/dev/null'),
    ("report", 2, "dquote-escaped-backtick-in-split", '#!/usr/bin/env bash\nenv -S "true \\`a\\`" >/dev/null'),
    ("accept", 0, "squote-keeps-backslash-cmd", "#!/usr/bin/env bash\n'\\bash' a >/dev/null"),
    ("accept", 0, "squote-keeps-backslash-target", "#!/usr/bin/env bash\nbash a >'/dev/nu\\ll'"),
    ("report", 2, "ansi-c-no-backslash-static", "#!/usr/bin/env bash\n$'bash' a >$'/dev/null'"),
    ("accept", 0, "ansi-c-no-backslash-non-interp", "#!/usr/bin/env bash\n$'true' a >/dev/null"),
    ("accept", 0, "ansi-c-backslash-cmd-not-static", "#!/usr/bin/env bash\n$'ba\\x73h' a >/dev/null"),
    ("accept", 0, "ansi-c-backslash-nul-not-static", "#!/usr/bin/env bash\n$'true\\x00/bash' a >/dev/null"),
    ("accept", 0, "ansi-c-backslash-target-not-static", "#!/usr/bin/env bash\nbash a >$'/dev/nu\\x6cl'"),
    ("report", 2, "ansi-c-backslash-split-fails-closed", "#!/usr/bin/env bash\nenv -S $'true\\ta' >/dev/null"),
    ("report", 2, "env-split-short-sep-true", "#!/usr/bin/env bash\nenv -S 'true' >/dev/null"),
    ("report", 2, "env-split-assign-and-bash", "#!/usr/bin/env bash\nenv -S 'FOO=1 bash a' >/dev/null"),
    ("report", 2, "env-split-short-attached-true", "#!/usr/bin/env bash\nenv -S'true' >/dev/null"),
    ("report", 2, "env-split-short-attached-report", "#!/usr/bin/env bash\nenv -S'bash a' >/dev/null"),
    ("report", 2, "env-split-bundled-sep-true", "#!/usr/bin/env bash\nenv -iS 'true' >/dev/null"),
    ("report", 2, "env-split-bundled-sep-report", "#!/usr/bin/env bash\nenv -iS 'bash a' >/dev/null"),
    ("report", 2, "env-split-bundled-attached-true", "#!/usr/bin/env bash\nenv -iS'true' >/dev/null"),
    ("report", 2, "env-split-bundled-attached-report", "#!/usr/bin/env bash\nenv -iS'bash a' >/dev/null"),
    ("report", 2, "env-split-long-sep-true", "#!/usr/bin/env bash\nenv --split-string 'true' >/dev/null"),
    ("report", 2, "env-split-long-eq-true", "#!/usr/bin/env bash\nenv --split-string=true >/dev/null"),
    ("report", 2, "env-split-assign-then-outer-bash", "#!/usr/bin/env bash\nenv -S 'FOO=1' bash a >/dev/null"),
    ("report", 2, "env-split-assign-then-outer-true", "#!/usr/bin/env bash\nenv -S 'FOO=1' true a >/dev/null"),
    ("report", 2, "env-split-flag-and-bash-then-arg", "#!/usr/bin/env bash\nenv -S '-i bash' a >/dev/null"),
    ("report", 2, "env-split-flag-and-true-then-bash", "#!/usr/bin/env bash\nenv -S '-i true' bash >/dev/null"),
    ("report", 2, "env-split-true-with-bash-arg", "#!/usr/bin/env bash\nenv -S 'true bash' >/dev/null"),
    ("report", 2, "env-split-unset-consumes-outer-arg", "#!/usr/bin/env bash\nenv -S '-u' X bash a >/dev/null"),
    ("report", 2, "env-split-unset-consumes-bash-name", "#!/usr/bin/env bash\nenv -S '-u' bash true >/dev/null"),
    ("report", 2, "env-split-dynamic-sep", '#!/usr/bin/env bash\nenv -S "$cmd" >/dev/null'),
    ("report", 2, "env-split-dynamic-attached", '#!/usr/bin/env bash\nenv -S"$cmd" >/dev/null'),
    ("report", 2, "env-split-dynamic-long-eq", '#!/usr/bin/env bash\nenv --split-string="$cmd" >/dev/null'),
    ("report", 2, "env-split-unsafe-backslash", "#!/usr/bin/env bash\nenv -S 'true\\a' >/dev/null"),
    ("report", 2, "env-split-unsafe-squote", '#!/usr/bin/env bash\nenv -S "true \'a\'" >/dev/null'),
    ("report", 2, "env-split-unsafe-dquote", "#!/usr/bin/env bash\nenv -S 'true \"a\"' >/dev/null"),
    ("report", 2, "env-split-unsafe-dollar", "#!/usr/bin/env bash\nenv -S 'true $x' >/dev/null"),
    ("report", 2, "env-split-unsafe-hash", "#!/usr/bin/env bash\nenv -S 'true #c' >/dev/null"),
    ("report", 2, "env-split-nested-short-sep", "#!/usr/bin/env bash\nenv -S '-S true' >/dev/null"),
    ("report", 2, "env-split-nested-short-attached", "#!/usr/bin/env bash\nenv -S '-Strue' >/dev/null"),
    ("report", 2, "env-split-nested-bundled", "#!/usr/bin/env bash\nenv -S '-iS true' >/dev/null"),
    ("report", 2, "env-split-nested-long-sep", "#!/usr/bin/env bash\nenv -S '--split-string true' >/dev/null"),
    ("report", 2, "env-split-nested-long-eq", "#!/usr/bin/env bash\nenv -S '--split-string=true' >/dev/null"),
    ("report", 2, "env-split-post-cmd-dash-s", "#!/usr/bin/env bash\nenv -S 'true -S bash' >/dev/null"),
    ("report", 2, "refuse-1-dup-devnull", "#!/usr/bin/env bash\nbash a 1>&/dev/null"),
    ("report", 2, "refuse-1-dup-quoted-devnull", '#!/usr/bin/env bash\nbash a 1>&"/dev/null"'),
    ("report", 2, "refuse-2-dup-devnull", "#!/usr/bin/env bash\nbash a 2>&/dev/null"),
    ("report", 2, "refuse-file-then-1-dup-devnull", "#!/usr/bin/env bash\nbash a >f 1>&/dev/null"),
    ("report", 2, "refuse-block-dup1-outer-1-dup-devnull", "#!/usr/bin/env bash\n{ bash a >&1; } 1>&/dev/null"),
    ("report", 2, "refuse-fd3-out-file", "#!/usr/bin/env bash\nbash a 3>f"),
    ("report", 2, "refuse-fd3-dup-2", "#!/usr/bin/env bash\nbash a 3>&2"),
    ("report", 2, "refuse-fd1-dup-file", "#!/usr/bin/env bash\nbash a 1>&f"),
    ("report", 2, "refuse-dyn-dup-unnumbered", '#!/usr/bin/env bash\nbash a >&"$fd"'),
    ("report", 2, "refuse-dyn-dup-fd1", '#!/usr/bin/env bash\nbash a 1>&"$fd"'),
    ("report", 2, "refuse-move-unnumbered", "#!/usr/bin/env bash\nbash a >&3-"),
    ("accept", 0, "non-interp-unsupported-redir", "#!/usr/bin/env bash\ntrue 1>&/dev/null"),
    ("accept", 0, "allow-in-implicit", "#!/usr/bin/env bash\nbash a <f"),
    ("accept", 0, "allow-in-fd0", "#!/usr/bin/env bash\nbash a 0</dev/null"),
    ("accept", 0, "allow-hdoc-implicit", "#!/usr/bin/env bash\nbash a <<'EOF'\nx\nEOF"),
    ("accept", 0, "allow-hdoc-fd0", "#!/usr/bin/env bash\nbash a 0<<'EOF'\nx\nEOF"),
    ("accept", 0, "allow-hdoc-dash-implicit", "#!/usr/bin/env bash\nbash a <<-'EOF'\n\tx\n\tEOF"),
    ("accept", 0, "allow-hdoc-dash-fd0", "#!/usr/bin/env bash\nbash a 0<<-'EOF'\n\tx\n\tEOF"),
    ("accept", 0, "allow-hstr-implicit", "#!/usr/bin/env bash\nbash a <<<word"),
    ("accept", 0, "allow-hstr-fd0", "#!/usr/bin/env bash\nbash a 0<<<word"),
    ("accept", 0, "allow-fd2-out", "#!/usr/bin/env bash\nbash a 2>f"),
    ("accept", 0, "allow-fd2-append", "#!/usr/bin/env bash\nbash a 2>>/dev/null"),
    ("accept", 0, "allow-fd2-clobber", "#!/usr/bin/env bash\nbash a 2>|/dev/null"),
    ("accept", 0, "allow-2to1", "#!/usr/bin/env bash\nbash a 2>&1"),
    ("accept", 0, "allow-2close", "#!/usr/bin/env bash\nbash a 2>&-"),
    ("report", 2, "untouched-inherits-outer-null", "#!/usr/bin/env bash\n{ bash a 0<f 2>/dev/null 2>&1 2>&-; } >/dev/null"),
    ("accept", 0, "allow-out-implicit", "#!/usr/bin/env bash\n{ bash a >f; } >/dev/null"),
    ("accept", 0, "allow-out-dynamic", '#!/usr/bin/env bash\n{ bash a >"$out"; } >/dev/null'),
    ("accept", 0, "allow-out-fd1", "#!/usr/bin/env bash\n{ bash a 1>f; } >/dev/null"),
    ("accept", 0, "allow-append-implicit", "#!/usr/bin/env bash\n{ bash a >>f; } >/dev/null"),
    ("accept", 0, "allow-append-fd1", "#!/usr/bin/env bash\n{ bash a 1>>f; } >/dev/null"),
    ("accept", 0, "allow-clobber-implicit", "#!/usr/bin/env bash\n{ bash a >|f; } >/dev/null"),
    ("accept", 0, "allow-clobber-fd1", "#!/usr/bin/env bash\n{ bash a 1>|f; } >/dev/null"),
    ("accept", 0, "allow-amp-out", "#!/usr/bin/env bash\n{ bash a &>f; } >/dev/null"),
    ("accept", 0, "allow-amp-append", "#!/usr/bin/env bash\n{ bash a &>>f; } >/dev/null"),
    ("accept", 0, "allow-dup-word-leading-digit", "#!/usr/bin/env bash\n{ bash a >&1out; } >/dev/null"),
    ("accept", 0, "allow-dup-word-trailing-digit", "#!/usr/bin/env bash\n{ bash a >&out1; } >/dev/null"),
    ("accept", 0, "allow-dup-2", "#!/usr/bin/env bash\nbash a 2>f >&2"),
    ("report", 2, "refuse-close-implicit", "#!/usr/bin/env bash\nbash a >&-"),
    ("report", 2, "refuse-close-fd1", "#!/usr/bin/env bash\nbash a 1>&-"),
    ("report", 2, "refuse-block-close", "#!/usr/bin/env bash\n{ bash a; } >&-"),
    ("report", 2, "env-unknown-split-abbrev", "#!/usr/bin/env bash\nenv --split 'true' >/dev/null"),
    ("report", 2, "env-unknown-chd-abbrev", "#!/usr/bin/env bash\nenv --chd /x true >/dev/null"),
    ("report", 2, "env-unknown-something", "#!/usr/bin/env bash\nenv --something true >/dev/null"),
    ("report", 2, "env-unknown-something-eq", "#!/usr/bin/env bash\nenv --something=1 true >/dev/null"),
    ("report", 2, "env-unknown-flag-with-eq", "#!/usr/bin/env bash\nenv --ignore-environment=1 true >/dev/null"),
    ("report", 2, "env-dynamic-long-opt", '#!/usr/bin/env bash\nenv --"$opt" true >/dev/null'),
    ("report", 2, "env-known-unset-sep-consumes-bash", "#!/usr/bin/env bash\nenv --unset bash true >/dev/null"),
    ("report", 2, "env-known-unset-eq", "#!/usr/bin/env bash\nenv --unset=bash true >/dev/null"),
    ("report", 2, "env-known-chdir-sep-consumes-bash", "#!/usr/bin/env bash\nenv --chdir bash true >/dev/null"),
    ("report", 2, "env-known-chdir-eq", "#!/usr/bin/env bash\nenv --chdir=/x true >/dev/null"),
    ("report", 2, "env-known-argv0-sep-consumes-bash", "#!/usr/bin/env bash\nenv --argv0 bash true >/dev/null"),
    ("report", 2, "env-known-argv0-eq", "#!/usr/bin/env bash\nenv --argv0=bash true >/dev/null"),
    ("report", 2, "env-known-env0-sep-consumes-bash", "#!/usr/bin/env bash\nenv --env0-from bash true >/dev/null"),
    ("report", 2, "env-known-env0-eq", "#!/usr/bin/env bash\nenv --env0-from=/dev/null true >/dev/null"),
    ("report", 2, "env-known-env0-sep-reports-interp", "#!/usr/bin/env bash\nenv --env0-from /dev/null bash a >/dev/null"),
    ("report", 2, "env-known-block-signal", "#!/usr/bin/env bash\nenv --block-signal true >/dev/null"),
    ("report", 2, "env-known-block-signal-eq", "#!/usr/bin/env bash\nenv --block-signal=PIPE true >/dev/null"),
    ("report", 2, "env-known-default-signal", "#!/usr/bin/env bash\nenv --default-signal true >/dev/null"),
    ("report", 2, "env-known-default-signal-eq", "#!/usr/bin/env bash\nenv --default-signal=PIPE true >/dev/null"),
    ("report", 2, "env-known-ignore-signal", "#!/usr/bin/env bash\nenv --ignore-signal true >/dev/null"),
    ("report", 2, "env-known-ignore-signal-eq", "#!/usr/bin/env bash\nenv --ignore-signal=PIPE true >/dev/null"),
    ("report", 2, "env-known-ignore-env", "#!/usr/bin/env bash\nenv --ignore-environment true >/dev/null"),
    ("report", 2, "env-known-null", "#!/usr/bin/env bash\nenv --null true >/dev/null"),
    ("report", 2, "env-known-list-signals", "#!/usr/bin/env bash\nenv --list-signal-handling true >/dev/null"),
    ("report", 2, "env-known-debug", "#!/usr/bin/env bash\nenv --debug true >/dev/null"),
    ("report", 2, "env-known-help", "#!/usr/bin/env bash\nenv --help true >/dev/null"),
    ("report", 2, "env-known-version", "#!/usr/bin/env bash\nenv --version true >/dev/null"),
    ("report", 2, "env-dynamic-key-assign", '#!/usr/bin/env bash\nenv "$k=1" bash a >/dev/null'),
    ("report", 2, "env-dynamic-word-before-bash", '#!/usr/bin/env bash\nenv "$v" bash a >/dev/null'),
    ("report", 2, "env-dynamic-array-before-bash", '#!/usr/bin/env bash\nenv "${E2[@]}" bash a >/dev/null'),
    ("report", 2, "env-flag-then-dynamic-before-bash", '#!/usr/bin/env bash\nenv -i "$v" bash a >/dev/null'),
    ("report", 2, "env-split-assign-then-dynamic-before-bash", '#!/usr/bin/env bash\nenv -S "X=1" "$v" bash a >/dev/null'),
    ("report", 2, "env-dynamic-opts-then-flag-bash", '#!/usr/bin/env bash\nenv "$opts" -i bash a >/dev/null'),
    ("report", 2, "env-dynamic-cmd-version", '#!/usr/bin/env bash\nenv "$cmd" --version >/dev/null'),
    ("report", 2, "env-dynamic-cmd-unknown-flag", '#!/usr/bin/env bash\nenv "$cmd" --some-flag a >/dev/null'),
    ("report", 2, "env-dynamic-then-value-opt", '#!/usr/bin/env bash\nenv "$v" -u K bash a >/dev/null'),
    ("report", 2, "env-dynamic-then-split", '#!/usr/bin/env bash\nenv "$v" -S "X=1 /bin/bash a" >/dev/null'),
    ("report", 2, "env-dynamic-then-joined-split", '#!/usr/bin/env bash\nenv "$v" "-iSbash a" >/dev/null'),
    ("report", 2, "env-dynamic-then-long-split", '#!/usr/bin/env bash\nenv "$v" "--split-string=sh a" >/dev/null'),
    ("report", 2, "env-two-dynamic-words", '#!/usr/bin/env bash\nenv "$v" "$w" python3 a >/dev/null'),
    ("report", 2, "env-dynamic-then-other-names", '#!/usr/bin/env bash\nenv "$v" X=/bin/bash ./x.sh bashful mybash >/dev/null'),
    ("report", 2, "env-dynamic-cmd-arg-then-bash", '#!/usr/bin/env bash\nenv "$cmd" a bash >/dev/null'),
    ("report", 2, "env-dynamic-assign-stops-opts", '#!/usr/bin/env bash\nenv FOO="$x" -i bash a >/dev/null'),
    ("report", 2, "env-lone-dash-stops-opts", "#!/usr/bin/env bash\nenv - -i bash a >/dev/null"),
    ("report", 2, "env-dyn-before-split-bash", '#!/usr/bin/env bash\nenv "$i" -S "bash $f" >/dev/null'),
    ("report", 2, "env-dyn-short-opt-arg-bash", '#!/usr/bin/env bash\nenv -"$u" X bash a >/dev/null'),
    ("report", 2, "env-bundled-dyn-short-opt-bash", '#!/usr/bin/env bash\nenv -i"$u" X bash a >/dev/null'),
    ("report", 2, "env-dyn-before-long-split-abbrev", '#!/usr/bin/env bash\nenv "$i" --split="bash a" >/dev/null'),
    ("report", 2, "env-dyn-before-split-escaped-underscore", '#!/usr/bin/env bash\nenv "$i" -S \'X=1\\_bash a\' >/dev/null'),
    ("report", 2, "env-empty-array-before-split-bash", '#!/usr/bin/env bash\nenv "${none[@]}" -S "bash $f" >/dev/null'),
    ("report", 2, "env-nested-env-bash", "#!/usr/bin/env bash\nenv env bash a >/dev/null"),
    ("report", 2, "env-assign-nested-env-dyn-bash", '#!/usr/bin/env bash\nenv X=1 env "$v" bash a >/dev/null'),
    ("report", 2, "env-dyn-before-dyn-path-bash", '#!/usr/bin/env bash\nenv "$v" "$r/bin/bash" a >/dev/null'),
    ("report", 2, "env-dyn-assign-cat", "#!/usr/bin/env bash\nenv X=$x cat a >/dev/null"),
    ("report", 2, "env-flag-cat", "#!/usr/bin/env bash\nenv -i cat a >/dev/null"),
    ("report", 2, "env-lone-dash-bash", "#!/usr/bin/env bash\nenv - bash a >/dev/null"),
    ("report", 2, "env-blank-assign-cat", '#!/usr/bin/env bash\nenv FOO="a b" cat a >/dev/null'),
    ("report", 2, "env-newline-assign-cat", '#!/usr/bin/env bash\nenv "A=1\n" cat a >/dev/null'),
    ("report", 2, "env-invalid-name-assign-cat", "#!/usr/bin/env bash\nenv 1A=1 cat a >/dev/null"),
    ("report", 2, "env-plain-path-bash", "#!/usr/bin/env bash\nenv /bin/bash a >/dev/null"),
    ("report", 2, "env-glob-command", "#!/usr/bin/env bash\nenv /bin/ba?h a >/dev/null"),
    ("report", 2, "env-star-command", "#!/usr/bin/env bash\nenv /bin/ba*h a >/dev/null"),
    ("report", 2, "env-bracket-command", "#!/usr/bin/env bash\nenv /bin/ba[s]h a >/dev/null"),
    ("report", 2, "env-brace-command", "#!/usr/bin/env bash\nenv {bash,a} >/dev/null"),
    ("report", 2, "env-tilde-command", "#!/usr/bin/env bash\nenv ~/run a >/dev/null"),
    ("accept", 0, "env-plain-cat", "#!/usr/bin/env bash\nenv cat a >/dev/null"),
    ("accept", 0, "env-plain-assigns-cat-bash-arg", "#!/usr/bin/env bash\nenv A=1 B=x/y cat a bash >/dev/null"),
    ("accept", 0, "env-bare", "#!/usr/bin/env bash\nenv >/dev/null"),
    ("accept", 0, "env-assign-only", "#!/usr/bin/env bash\nenv A=1 >/dev/null"),
    ("accept", 0, "env-plain-path-printf", "#!/usr/bin/env bash\nenv /usr/bin/printf x >/dev/null"),
    ("accept", 0, "fd2-out-file-1to2", "#!/usr/bin/env bash\nbash a 2>saved.log 1>&2"),
    ("accept", 0, "fd2-append-file-1to2", "#!/usr/bin/env bash\nbash a 2>>saved.log 1>&2"),
    ("accept", 0, "fd2-clobber-file-1to2", "#!/usr/bin/env bash\nbash a 2>|saved.log 1>&2"),
    ("accept", 0, "amp-out-file-1to2", "#!/usr/bin/env bash\nbash a &>saved.log 1>&2"),
    ("accept", 0, "amp-append-file-1to2", "#!/usr/bin/env bash\nbash a &>>saved.log 1>&2"),
    ("accept", 0, "dup-word-file-1to2", "#!/usr/bin/env bash\nbash a >&saved.log 1>&2"),
    ("accept", 0, "block-fd2-out-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-fd2-out-file-dup2", "#!/usr/bin/env bash\n{ bash a 2>saved.log >&2; } >/dev/null"),
    ("accept", 0, "block-fd2-append-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>>saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-fd2-clobber-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>|saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-amp-out-file-1to2", "#!/usr/bin/env bash\n{ bash a &>saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-amp-append-file-1to2", "#!/usr/bin/env bash\n{ bash a &>>saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-dup-word-file-1to2", "#!/usr/bin/env bash\n{ bash a >&saved.log 1>&2; } >/dev/null"),
    ("report", 2, "fd2-out-null-1to2", "#!/usr/bin/env bash\nbash a 2>/dev/null 1>&2"),
    ("report", 2, "block-fd2-out-null-1to2", "#!/usr/bin/env bash\n{ bash a 2>/dev/null 1>&2; } >/dev/null"),
    ("accept", 0, "fd2-null-then-out-file-1to2", "#!/usr/bin/env bash\nbash a 2>/dev/null 2>saved.log 1>&2"),
    ("accept", 0, "fd2-null-then-append-file-1to2", "#!/usr/bin/env bash\nbash a 2>/dev/null 2>>saved.log 1>&2"),
    ("accept", 0, "fd2-null-then-clobber-file-1to2", "#!/usr/bin/env bash\nbash a 2>/dev/null 2>|saved.log 1>&2"),
    ("accept", 0, "block-fd2-null-then-out-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>/dev/null 2>saved.log 1>&2; } >/dev/null"),
    ("accept", 0, "block-fd2-null-then-amp-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>/dev/null &>saved.log 1>&2; } >/dev/null"),
    ("report", 2, "fd2-file-then-null-1to2", "#!/usr/bin/env bash\nbash a 2>saved.log 2>/dev/null 1>&2"),
    ("report", 2, "amp-file-then-fd2-null-1to2", "#!/usr/bin/env bash\nbash a &>saved.log 2>/dev/null 1>&2"),
    ("report", 2, "block-fd2-file-then-null-1to2", "#!/usr/bin/env bash\n{ bash a 2>saved.log 2>/dev/null 1>&2; } >/dev/null"),
    ("report", 2, "block-amp-file-then-fd2-null-1to2", "#!/usr/bin/env bash\n{ bash a &>saved.log 2>/dev/null 1>&2; } >/dev/null"),
    ("accept", 0, "out-file-2to1-1to2", "#!/usr/bin/env bash\nbash a >saved.log 2>&1 1>&2"),
    ("accept", 0, "fd2-null-out-file-2to1-1to2", "#!/usr/bin/env bash\nbash a 2>/dev/null >saved.log 2>&1 1>&2"),
    ("accept", 0, "block-out-file-2to1-1to2", "#!/usr/bin/env bash\n{ bash a >saved.log 2>&1 1>&2; } >/dev/null"),
    ("accept", 0, "block-fd1-out-file-2to1-1to2", "#!/usr/bin/env bash\n{ bash a 1>saved.log 2>&1 1>&2; } >/dev/null"),
    ("accept", 0, "bare-2to1-1to2", "#!/usr/bin/env bash\nbash a 2>&1 1>&2"),
    ("accept", 0, "block-file-outer-2to1-1to2", "#!/usr/bin/env bash\n{ bash a 2>&1 1>&2; } >saved.log"),
    ("report", 2, "block-null-outer-2to1-1to2", "#!/usr/bin/env bash\n{ bash a 2>&1 1>&2; } >/dev/null"),
    ("report", 2, "fd2-close-then-1to2", "#!/usr/bin/env bash\nbash a 2>&- 1>&2"),
    ("report", 2, "fd2-close-then-dup2", "#!/usr/bin/env bash\nbash a 2>&- >&2"),
    ("report", 2, "block-fd2-close-then-1to2", "#!/usr/bin/env bash\n{ bash a 2>&- 1>&2; } >/dev/null"),
    ("accept", 0, "fd2-close-then-file-1to2", "#!/usr/bin/env bash\nbash a 2>&- 2>saved.log 1>&2"),
    ("accept", 0, "block-fd2-close-then-file-1to2", "#!/usr/bin/env bash\n{ bash a 2>&- 2>saved.log 1>&2; } >/dev/null"),
    ("report", 2, "if-inherit-stderr", "if true; then\nbash a >&2; fi 2>/dev/null"),
    ("report", 2, "else-inherit-stderr", "if false; then :; else\nbash a >&2; fi 2>/dev/null"),
    ("report", 2, "for-inherit-stderr", "for i in 1; do\nbash a 1>&2; done 2>/dev/null"),
    ("report", 2, "while-inherit-stderr", "while true; do\nbash a >&2; break; done 2>/dev/null"),
    ("report", 2, "until-inherit-stderr", "until false; do\nbash a >&2; break; done 2>/dev/null"),
    ("report", 2, "case-inherit-stderr", "case x in *)\nbash a >&2 ;; esac 2>/dev/null"),
    ("report", 2, "subshell-inherit-stderr", "(\nbash a >&2 ) 2>/dev/null"),
    ("report", 2, "block-pipe-both-null", "{\nbash a >&2 | cat; } &>/dev/null"),
    ("report", 2, "if-pipe-stderr-null", "if true; then\nbash a >&2 | cat; fi 2>/dev/null"),
    ("report", 3, "nested-stderr-copy", "{\n( if true; then\nsh a >&2; fi ) 2>&1; } >/dev/null"),
    ("report", 1, "nested-time-inherit", "{\n( time python3 a ); } >/dev/null"),
    ("report", 2, "time-copy-stderr", "{\ntime bash a >&2; } 2>/dev/null"),
    ("report", 1, "pipe-right-inherit", "{\ncat | bash a; } >/dev/null"),
    ("report", 2, "pipe-both-copy-first", "{\nbash a >&2 |& cat; } 2>/dev/null"),
    ("report", 2, "pipe-both-redirect-first", "{\nbash a >&2; } >/dev/null |& cat"),
    ("report", 2, "unknown-outer-stderr", "{\nbash a >&2 | cat; } 2>&3"),
    ("report", 2, "closed-outer-stderr", "{\nbash a >&2; } 2>&-"),
    ("accept", 0, "nested-rescue-file", "{ ( bash a 2>file >&2 ); } &>/dev/null"),
    ("accept", 0, "pipe-rescue-copy", "{ bash a 2>&1 >&2 | cat; } &>/dev/null"),
    ("accept", 0, "pipe-both-implicit-copy", "{ bash a >&2; } 2>/dev/null |& cat"),
    ("accept", 0, "pipe-chain-implicit-copy", "{ cat | { bash a >&2; } |& cat; } 2>/dev/null"),
    ("report", 2, "pipe-chain-left-stderr", "{\nbash a >&2 | cat |& cat; } 2>/dev/null"),
    ("accept", 0, "nested-status", "{ bash a >&2 || status=$?; } 2>/dev/null"),
    ("accept", 0, "nested-negated", "{ ! bash a >&2; } 2>/dev/null"),
    ("accept", 0, "nested-condition", "if bash a >&2; then :; fi 2>/dev/null"),
    ("accept", 0, "captured-stdout", '{ x="$(bash a)"; } >/dev/null'),
    ("accept", 0, "function-definition", "{ f() { bash a; }; } >/dev/null"),
)


class DiscardedStdoutPolicyTest(unittest.TestCase):
    """Exercise statement cases, quote/heredoc regressions, repository scan, and operational refusals."""

    def setUp(self) -> None:
        """Create an isolated temporary directory for planted test scripts."""
        self._tmpdir = tempfile.TemporaryDirectory(prefix="golusoris-discarded-stdout-")
        self.root = Path(self._tmpdir.name).resolve()
        self.addCleanup(self._tmpdir.cleanup)

    def write_script(self, name: str, content: str) -> Path:
        """Write UTF-8 shell script content into the temporary directory."""
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(f"{content}\n", encoding="utf-8")
        return path

    def run_main(self, argv: list[str]) -> tuple[int, str, str]:
        """Run policy.main() with argv and capture (exit_code, stdout, stderr)."""
        out = io.StringIO()
        err = io.StringIO()
        with (
            patch.object(sys, "argv", ["discarded_stdout_policy.py", *argv]),
            redirect_stdout(out),
            redirect_stderr(err),
        ):
            code = policy.main()
        return code, out.getvalue(), err.getvalue()

    def assert_single_report(self, path: Path, line: int) -> None:
        """Assert that scanning path reports one finding at line naming expect_success."""
        code, out, err = self.run_main([str(path)])
        self.assertEqual(code, 1, f"stdout={out!r} stderr={err!r}")
        self.assertEqual(err, "")
        lines = out.splitlines()
        self.assertEqual(len(lines), 1, f"unexpected findings: {lines!r}")
        self.assertTrue(lines[0].startswith(f"{path}:{line}: "), lines[0])
        self.assertIn("expect_success", lines[0])

    def test_table_cases(self) -> None:
        """Verify every migrated CASES row and AST boundary case produces its expected verdict and line."""
        for verdict, want_line, slug, content in GUARD_CASES:
            with self.subTest(case=slug):
                planted = self.write_script(f"guard-{slug}.sh", content)
                if verdict == "report":
                    self.assert_single_report(planted, want_line)
                else:
                    code, out, err = self.run_main([str(planted)])
                    self.assertEqual((code, out, err), (0, "", ""))

    def test_inherited_finding_locations(self) -> None:
        """Group shared redirects but preserve distinct calls and known null targets."""
        source = (
            "{ bash a; sh b; } >/dev/null\n"
            "{ bash c >&2; sh d >&2; } 2>/dev/null\n"
            "{ bash e >&2 | cat; } 2>/dev/null 3>&1\n"
            "{ bash f >&2 | cat; } 2>&3\n"
        )
        self.assertEqual(
            policy.check_source("locations.sh", source),
            [
                policy.Finding("locations.sh", 1),
                policy.Finding("locations.sh", 2),
                policy.Finding("locations.sh", 2),
                policy.Finding("locations.sh", 3),
                policy.Finding("locations.sh", 4, policy.UNSUPPORTED_REDIR_MESSAGE),
            ],
        )

    def _bash_markers(self, source: str, count: int) -> set[str]:
        """Check each stub ran once and collect markers from both streams and saved files."""
        bash = shutil.which("bash")
        self.assertIsNotNone(bash)
        stub = (
            "set -eo pipefail\n"
            "bash() { printf '%s\\n' \"$1\" >>calls; printf '%s\\n' \"$1\"; }\n"
        )
        result = subprocess.run(  # noqa: S603 - fixed Bash program and generated literal cases
            [bash, "--noprofile", "--norc"],
            input=stub + source,
            cwd=self.root,
            text=True,
            capture_output=True,
            check=True,
            timeout=10,
        )
        calls = (self.root / "calls").read_text(encoding="utf-8").splitlines()
        self.assertEqual(calls, [f"marker{i}" for i in range(1, count + 1)])
        kept = set(result.stdout.splitlines() + result.stderr.splitlines())
        for i in range(1, count + 1):
            saved = self.root / f"file{i}"
            if saved.exists():
                kept.update(saved.read_text(encoding="utf-8").splitlines())
        return kept

    def test_inherited_redirects_against_bash(self) -> None:
        """Compare exactly one finding per lost marker with a single real Bash batch."""
        constructs = (
            "%s", "{ %s; }", "( %s )", "if true; then %s; fi",
            "if false; then :; else %s; fi", "for i in 1; do %s; done",
            "while true; do %s; break; done", "until false; do %s; break; done",
            "case x in *) %s ;; esac", "{ ( %s ); }",
        )
        inner = ("", ">&2", "1>&2", ">&2 2>&1", "2>&1 >&2", ">&2 | cat", "2>file >&2")
        outer = (
            "", "2>/dev/null", "&>/dev/null", ">/dev/null", ">/dev/null 2>&1",
            "2>&1 >/dev/null", "2>file",
        )
        cases = []
        for i, (form, local, enclosing) in enumerate(itertools.product(constructs, inner, outer), 1):
            command = form % f"bash marker{i} {local}"
            cases.append(f"{command} {enclosing}".replace("file", f"file{i}"))
        source = "\n".join(cases) + "\n"
        kept = self._bash_markers(source, len(cases))
        reports = Counter(f.line for f in policy.check_source("matrix.sh", source))
        compared = 0
        for line, case in enumerate(cases, 1):
            expected = int(f"marker{line}" not in kept)
            self.assertEqual(reports[line], expected, case)
            compared += 1
        self.assertEqual(compared, 490)

    def test_redirect_word_substitutions_against_bash(self) -> None:
        """Substitutions in redirects see only the redirects before them, as in Bash."""
        forms = (
            "cat <<EOF %s\n$(bash marker0 %s)\nEOF", "cat %s <<EOF\n$(bash marker0 %s)\nEOF",
            "{ cat; } <<EOF %s\n$(bash marker0 %s)\nEOF", "{ cat; } %s <<EOF\n$(bash marker0 %s)\nEOF",
        )
        outer = ("", "2>/dev/null", "2>&1", "2>saved.log")
        cases = [
            form % (enclosing, local)
            for form, enclosing, local in itertools.product(forms, outer, ("", ">&2", ">/dev/null"))
        ]
        for i, case in enumerate(cases, 1):
            cases[i - 1] = case.replace("marker0", f"marker{i}").replace("saved.log", f"file{i}")
        self.assertEqual(len(cases), 48)
        kept = self._bash_markers("\n".join(cases) + "\n", len(cases))
        self.assertGreater(len(cases), len(kept))
        for i, case in enumerate(cases, 1):
            found = policy.check_source("words.sh", case + "\n")
            self.assertEqual(len(found), int(f"marker{i}" not in kept), case)

    def test_argument_substitutions_against_bash(self) -> None:
        """Substitutions in simple commands see none of the command's redirects, as in Bash."""
        commands = (
            'echo "$(bash marker0 >&2)" %s', "y0=$(bash marker0 >&2) %s",
            "export y0=$(bash marker0 >&2) %s", "declare y0=$(bash marker0 >&2) %s",
            "typeset y0=$(bash marker0 >&2) %s", "readonly y0=$(bash marker0 >&2) %s",
        )
        local = ("", "2>/dev/null", "2>saved.log", "2>&1", "|& cat")
        inner = [command % after for command, after in itertools.product(commands, local)]
        inner.append(': 2>"$(bash marker0 >&2)saved.log"')
        cases = [form % case for case, form in itertools.product(inner, ("%s", "{ %s; } 2>/dev/null"))]
        for i, case in enumerate(cases, 1):
            case = case.replace("marker0", f"marker{i}").replace("saved.log", f"file{i}")
            cases[i - 1] = case.replace("y0", f"y{i}")
        self.assertEqual(len(cases), 62)
        kept = self._bash_markers("\n".join(cases) + "\n", len(cases))
        self.assertEqual(len(kept - {""}), 31)
        for i, case in enumerate(cases, 1):
            found = policy.check_source("arguments.sh", case + "\n")
            self.assertEqual(len(found), int(f"marker{i}" not in kept), case)

    def test_stderr_pipe_ends_at_process_substitution(self) -> None:
        """The implied 2>&1 of a |& pipe does not reach into a process substitution."""
        for pipe in ("|", "|&"):
            source = f"{{ echo >({{ bash a >&2; }}) {pipe} cat; }} 2>/dev/null\n"
            self.assertEqual(len(policy.check_source("process.sh", source)), 1, source)

    def test_regression_sed_nested_quotes_in_command_substitution(self) -> None:
        """Report a discarded interpreter call after v=\"$(sed -n 's/x\"\\([^\"]*\\)\".*/\\1/p' \"$f\")\"."""
        suite = "\n".join(
            [
                "#!/usr/bin/env bash",
                "set -euo pipefail",
                'suite_root="$(mktemp -d)"',
                "trap 'rm -rf \"$suite_root\"' EXIT",
                'f="$suite_root/sample.go"',
                'printf \'x"ok"\\n\' >"$f"',
                'v="$(sed -n \'s/x"\\([^"]*\\)".*/\\1/p\' "$f")"',
                '[[ "$v" == "ok" ]]',
                'bash "$suite_root/check.sh" >/dev/null',
            ]
        )
        planted = self.write_script("sed_quote_trap_test.sh", suite)
        self.assert_single_report(planted, 9)

    def test_quotes_of_one_file_do_not_reach_the_next(self) -> None:
        """Report a call in the second file although the first one ends in uneven quote text."""
        first = self.write_script("first_test.sh", "#!/usr/bin/env bash\nv=\"$(sed -n 's/x\"y/z/p' f)\"")
        second = self.write_script("second_test.sh", "#!/usr/bin/env bash\nbash check.sh >/dev/null")
        code, out, err = self.run_main([str(first), str(second)])
        self.assertEqual((code, err), (1, ""))
        self.assertEqual([line.split(": ")[0] for line in out.splitlines()], [f"{second}:2"])

    def test_regression_python_heredoc_odd_quotes_in_command_substitution(self) -> None:
        """Report a discarded interpreter call after a \"$(python3 - <<'PY' ... PY)\" block with odd quotes."""
        suite = "\n".join(
            [
                "#!/usr/bin/env bash",
                "set -euo pipefail",
                'suite_root="$(mktemp -d)"',
                "trap 'rm -rf \"$suite_root\"' EXIT",
                "out=\"$(python3 - <<'PY'",
                "print('it\\'s uneven: \"')",
                "PY",
                ')"',
                '[[ -n "$out" ]]',
                'python3 "$suite_root/check.py" >/dev/null',
            ]
        )
        planted = self.write_script("py_heredoc_quote_trap_test.sh", suite)
        self.assert_single_report(planted, 10)

    def test_heredoc_text_never_reported(self) -> None:
        """Never report interpreter calls that a here-document only holds as text."""
        suite = "\n".join(
            [
                "#!/usr/bin/env bash",
                "cat <<'EOF'",
                "bash check.sh >/dev/null",
                "env -S 'bash check.sh' >/dev/null",
                "EOF",
                "cat <<EOF",
                "python3 check.py >/dev/null",
                "\\$(sh check.sh >/dev/null)",
                "EOF",
            ]
        )
        planted = self.write_script("heredoc_only_test.sh", suite)
        code, out, err = self.run_main([str(planted)])
        self.assertEqual((code, out, err), (0, "", ""))

    def test_repository_without_arguments(self) -> None:
        """Scanning this repository with no CLI arguments exits 0."""
        code, out, err = self.run_main([])
        self.assertEqual(code, 0, f"stdout={out!r} stderr={err!r}")
        self.assertEqual((out, err), ("", ""))

    def test_default_discovery_across_scripts_tree(self) -> None:
        """Default discovery scans regular *_test.sh suites at any depth below scripts/ only."""
        bad = "#!/usr/bin/env bash\nbash check.sh >/dev/null"
        ci_bad = self.write_script("scripts/ci/ci_bad_test.sh", bad)
        lib_bad = self.write_script(
            "scripts/ci/lib/lib_bad_test.sh",
            "#!/usr/bin/env bash\n:\nsh check.sh >/dev/null",
        )
        hook_bad = self.write_script(
            "scripts/hooks/hook_bad_test.sh",
            "#!/usr/bin/env bash\n:\n:\npython3 check.py >/dev/null",
        )
        self.write_script(
            "scripts/ci/clean_test.sh",
            "#!/usr/bin/env bash\nexpect_success bash check.sh",
        )
        self.write_script("x_test.sh", bad)
        self.write_script("scripts/ci/x.sh", bad)
        (self.root / "scripts" / "hooks" / "dir_test.sh").mkdir(parents=True, exist_ok=True)
        with patch.object(policy, "repository_root", return_value=self.root):
            code, out, err = self.run_main([])
        self.assertEqual(code, 1, f"stdout={out!r} stderr={err!r}")
        self.assertEqual(err, "")
        self.assertEqual(
            out.splitlines(),
            [
                f"{ci_bad}:2: {policy.FINDING_MESSAGE}",
                f"{lib_bad}:3: {policy.FINDING_MESSAGE}",
                f"{hook_bad}:4: {policy.FINDING_MESSAGE}",
            ],
        )

    def test_finding_messages_distinguish_null_and_unsupported(self) -> None:
        """Emit the /dev/null message for /dev/null targets and unsupported message for other refused forms."""
        planted = self.write_script(
            "messages_test.sh",
            "\n".join(
                [
                    "#!/usr/bin/env bash",
                    "bash a >/dev/null >f",
                    "bash a 2>/dev/null >&2",
                    "bash a 1>&/dev/null",
                    "{ bash a; } 3>&1",
                    "bash a 2>&- 1>&2",
                ]
            ),
        )
        code, out, err = self.run_main([str(planted)])
        self.assertEqual(code, 1, f"stdout={out!r} stderr={err!r}")
        self.assertEqual(err, "")
        null_msg = "interpreter stdout discarded to /dev/null; use expect_success"
        unsup_msg = "unsupported redirection on an interpreter call; use expect_success or a plain form"
        self.assertEqual(
            out.splitlines(),
            [
                f"{planted}:2: {null_msg}",
                f"{planted}:3: {null_msg}",
                f"{planted}:4: {unsup_msg}",
                f"{planted}:5: {unsup_msg}",
                f"{planted}:6: {unsup_msg}",
            ],
        )

    def test_unreadable_directory_fails_closed(self) -> None:
        """An unreadable directory below scripts/ exits 3 naming unreadable directory."""
        if not hasattr(os, "geteuid") or os.geteuid() == 0:
            self.skipTest("chmod 0 does not block root")
        self.write_script(
            "scripts/ci/clean_test.sh",
            "#!/usr/bin/env bash\nexpect_success bash check.sh",
        )
        locked = self.root / "scripts" / "locked"
        locked.mkdir(parents=True)
        locked.chmod(0)
        self.addCleanup(locked.chmod, 0o700)
        with patch.object(policy, "repository_root", return_value=self.root):
            code, out, err = self.run_main([])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("unreadable directory", err)

    def test_unsearchable_directory_fails_closed(self) -> None:
        """A listable but unsearchable (mode 0444) directory below scripts/ exits 3."""
        if not hasattr(os, "geteuid") or os.geteuid() == 0:
            self.skipTest("chmod 0444 does not block root")
        self.write_script(
            "scripts/ci/clean_test.sh",
            "#!/usr/bin/env bash\nexpect_success bash check.sh",
        )
        hidden = self.write_script(
            "scripts/unsearchable/hidden_test.sh",
            "#!/usr/bin/env bash\nbash check.sh >/dev/null",
        )
        locked = hidden.parent
        locked.chmod(0o444)
        self.addCleanup(locked.chmod, 0o700)
        with patch.object(policy, "repository_root", return_value=self.root):
            code, out, err = self.run_main([])
        self.assertEqual(code, 3, f"stdout={out!r} stderr={err!r}")
        self.assertEqual(out, "")
        self.assertIn("hidden_test.sh", err)

    def test_symlinked_test_file_not_reported(self) -> None:
        """Default discovery skips symlinked *_test.sh files and symlinked directories."""
        self.write_script(
            "scripts/ci/clean_test.sh",
            "#!/usr/bin/env bash\nexpect_success bash check.sh",
        )
        outside = self.write_script(
            "outside_bad.sh",
            "#!/usr/bin/env bash\nbash check.sh >/dev/null",
        )
        (self.root / "scripts" / "ci" / "x_test.sh").symlink_to(outside)
        outside_dir = self.root / "outside_dir"
        self.write_script(
            "outside_dir/y_test.sh",
            "#!/usr/bin/env bash\nbash check.sh >/dev/null",
        )
        (self.root / "scripts" / "linked_dir").symlink_to(outside_dir)
        with patch.object(policy, "repository_root", return_value=self.root):
            code, out, err = self.run_main([])
        self.assertEqual((code, out, err), (0, "", ""))

    def test_symlinked_scripts_root_returns_empty(self) -> None:
        """Default discovery returns an empty list when scripts/ itself is a symlink."""
        outside_dir = self.root / "outside_scripts"
        self.write_script(
            "outside_scripts/ci/bad_test.sh",
            "#!/usr/bin/env bash\nbash check.sh >/dev/null",
        )
        (self.root / "scripts").symlink_to(outside_dir)
        self.assertEqual(policy.default_test_files(self.root), [])

    def test_out_of_order_walk_sorted_by_line(self) -> None:
        """Findings visited later-line-first by the AST stack are reported in line order."""
        planted = self.write_script(
            "branch_order_test.sh",
            "\n".join(
                [
                    "#!/usr/bin/env bash",
                    "if cond; then",
                    "\tbash a >/dev/null",
                    "else",
                    "\tbash b >/dev/null",
                    "fi",
                ]
            ),
        )
        code, out, err = self.run_main([str(planted)])
        self.assertEqual(code, 1, f"stdout={out!r} stderr={err!r}")
        self.assertEqual(err, "")
        self.assertEqual(
            out.splitlines(),
            [
                f"{planted}:3: {policy.FINDING_MESSAGE}",
                f"{planted}:5: {policy.FINDING_MESSAGE}",
            ],
        )

    def test_zero_files_fails_closed(self) -> None:
        """Zero discovered test files write an error to stderr and exit 3."""
        with patch.object(policy, "repository_root", return_value=self.root):
            code, out, err = self.run_main([])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("no test files", err)

    def test_missing_and_unreadable_files_fail_closed(self) -> None:
        """Missing, unreadable, or invalid-UTF-8 files and directories write to stderr and exit 3."""
        missing = self.root / "missing_test.sh"
        code, out, err = self.run_main([str(missing)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("unreadable test file", err)

        directory = self.root / "directory_test.sh"
        directory.mkdir()
        code, out, err = self.run_main([str(directory)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("unreadable test file", err)

        bad_utf8 = self.root / "bad_utf8_test.sh"
        bad_utf8.write_bytes(b"#!/usr/bin/env bash\n\xff\xfe\n")
        code, out, err = self.run_main([str(bad_utf8)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("unreadable test file", err)

        if hasattr(os, "geteuid") and os.geteuid() != 0:
            unreadable = self.write_script("unreadable_test.sh", "#!/usr/bin/env bash")
            unreadable.chmod(0)
            self.addCleanup(unreadable.chmod, 0o600)
            code, out, err = self.run_main([str(unreadable)])
            self.assertEqual(code, 3)
            self.assertEqual(out, "")
            self.assertIn("unreadable test file", err)

    def test_parse_error_fails_closed(self) -> None:
        """Shell syntax errors write a diagnostic to stderr and exit 3."""
        broken = self.write_script("broken_test.sh", "#!/usr/bin/env bash\nif then")
        code, out, err = self.run_main([str(broken)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn(str(broken), err)

    def test_shfmt_not_found_fails_closed(self) -> None:
        """Missing SHFMT_BIN writes an error to stderr and exits 3."""
        valid = self.write_script("valid_test.sh", "#!/usr/bin/env bash\necho ok")
        absent = str(self.root / "no-such-shfmt")
        with patch.dict(os.environ, {"SHFMT_BIN": absent}):
            code, out, err = self.run_main([str(valid)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("no-such-shfmt", err)

    def test_node_limit_reached_fails_closed(self) -> None:
        """Exceeding MAX_AST_NODES writes an error to stderr and exits 3."""
        valid = self.write_script("limit_test.sh", "#!/usr/bin/env bash\necho a\necho b")
        with patch.object(policy, "MAX_AST_NODES", 3):
            code, out, err = self.run_main([str(valid)])
        self.assertEqual(code, 3)
        self.assertEqual(out, "")
        self.assertIn("exceeds", err)

    def test_wiring_and_docstring_self_check(self) -> None:
        """python-tests.sh registers this suite and both modules pass docstring coverage."""
        repo = Path(__file__).resolve().parents[2]
        runner = (repo / "scripts/ci/python-tests.sh").read_text(encoding="utf-8")
        self.assertIn("scripts/ci/discarded_stdout_policy_test.py", runner)
        here = Path(__file__).resolve().parent
        for name in ("discarded_stdout_policy.py", "discarded_stdout_policy_test.py"):
            target = here / name
            text = target.read_text(encoding="utf-8")
            self.assertEqual(docstring_coverage_policy.check_source(str(target), text), [])


if __name__ == "__main__":
    unittest.main()
