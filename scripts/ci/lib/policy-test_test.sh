#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "golusoris-policy-lib"

# Positive: expect_failure_matching accepts matching output and stores it in policy_failure_output.
if ! expect_failure_matching 'boom' bash -c 'printf boom; exit 3'; then
	printf 'expect_failure_matching rejected matching failing command\n' >&2
	exit 1
fi
if [[ "$policy_failure_output" != 'boom' ]]; then
	printf 'expected policy_failure_output to equal boom, got %q\n' "$policy_failure_output" >&2
	exit 1
fi

# Negative: commands that exit 0 are rejected by expect_failure_matching and expect_failure.
if expect_failure_matching 'boom' bash -c 'printf boom; exit 0' 2>/dev/null; then
	printf 'expect_failure_matching accepted a command that exited 0\n' >&2
	exit 1
fi
if expect_failure bash -c 'exit 0' 2>/dev/null; then
	printf 'expect_failure accepted a command that exited 0\n' >&2
	exit 1
fi

# Negative: failing command whose output lacks the pattern is rejected.
if expect_failure_matching 'target' bash -c 'printf other; exit 1' 2>/dev/null; then
	printf 'expect_failure_matching accepted output lacking pattern\n' >&2
	exit 1
fi

# Boundary: command executes exactly once during failure matching.
count_file="$suite_root/count"
# shellcheck disable=SC2016 # $1 expands in the child shell, which gets the path as an argument.
if ! expect_failure_matching 'ran' bash -c 'printf "tick\n" >> "$1"; printf "ran\n"; exit 1' _ "$count_file"; then
	printf 'expect_failure_matching rejected single-run command\n' >&2
	exit 1
fi
if [[ "$(wc -l <"$count_file")" -ne 1 ]]; then
	printf 'expected count file to hold exactly 1 line\n' >&2
	exit 1
fi

# Positive: expect_failure accepts a non-zero exit status.
if ! expect_failure bash -c 'exit 1'; then
	printf 'expect_failure rejected non-zero exit\n' >&2
	exit 1
fi

# Positive: expect_success stays silent on both streams and forwards leading assignments in one run.
ok_count="$suite_root/ok-count"
ok_script="$suite_root/ok.sh"
cat >"$ok_script" <<EOF
#!/usr/bin/env bash
[[ "\${SAMPLE_ENV:-}" == kept ]] || exit 1
printf 'tick\n' >>"$ok_count"
printf 'out\n'
printf 'err\n' >&2
EOF
ok_out="$suite_root/ok.out"
ok_err="$suite_root/ok.err"
if ! SAMPLE_ENV=kept expect_success bash "$ok_script" >"$ok_out" 2>"$ok_err"; then
	printf 'expect_success rejected command exiting 0\n' >&2
	exit 1
fi
if [[ -s "$ok_out" || -s "$ok_err" ]]; then
	printf 'expect_success was not silent on exit 0 (out=%q err=%q)\n' \
		"$(cat "$ok_out")" "$(cat "$ok_err")" >&2
	exit 1
fi
if [[ "$(wc -l <"$ok_count")" -ne 1 ]]; then
	printf 'expected passing expect_success command to run once\n' >&2
	exit 1
fi

# Negative: expect_success returns 1 and prints exit code, stdout, and stderr to stderr.
fail_script="$suite_root/fail.sh"
cat >"$fail_script" <<'EOF'
#!/usr/bin/env bash
printf 'out\n'
printf 'err\n' >&2
exit 7
EOF
neg_out="$suite_root/neg.out"
neg_err="$suite_root/neg.err"
neg_status=0
expect_success bash "$fail_script" >"$neg_out" 2>"$neg_err" || neg_status=$?
if (( neg_status != 1 )); then
	printf 'expected expect_success to return 1, got %d\n' "$neg_status" >&2
	exit 1
fi
if [[ -s "$neg_out" ]]; then
	printf 'expected expect_success failure to write nothing to stdout, got %q\n' \
		"$(cat "$neg_out")" >&2
	exit 1
fi
neg_message="$(cat "$neg_err")"
for token in "expected success, got exit 7: bash $fail_script" 'out' 'err'; do
	if [[ "$neg_message" != *"$token"* ]]; then
		printf 'missing %q in expect_success stderr: %s\n' "$token" "$neg_message" >&2
		exit 1
	fi
done

# Boundary: silent failure still prints the diagnostic and runs the command once.
silent_count="$suite_root/silent-count"
silent_script="$suite_root/silent.sh"
cat >"$silent_script" <<EOF
#!/usr/bin/env bash
printf 'tick\n' >>"$silent_count"
exit 4
EOF
silent_err="$suite_root/silent.err"
silent_status=0
expect_success bash "$silent_script" 2>"$silent_err" || silent_status=$?
if (( silent_status != 1 )); then
	printf 'expected silent failure to return 1, got %d\n' "$silent_status" >&2
	exit 1
fi
if [[ "$(cat "$silent_err")" != *"expected success, got exit 4: bash $silent_script"* ]]; then
	printf 'missing diagnostic on silent failure: %s\n' "$(cat "$silent_err")" >&2
	exit 1
fi
if [[ "$(wc -l <"$silent_count")" -ne 1 ]]; then
	printf 'expected failing expect_success command to run once\n' >&2
	exit 1
fi

# Reports direct bash, sh, or python3 commands discarding stdout with >/dev/null, > /dev/null, 1>/dev/null, &>/dev/null, or >/dev/null 2>&1.
# Shell functions wrapping a checker (run_policy, run_installer) are outside its reach.
check_no_discarded_interpreter_stdout() {
	if (( $# == 0 )); then
		printf 'no test files supplied\n' >&2
		return 1
	fi
	local path
	for path in "$@"; do
		if [[ ! -r "$path" ]]; then
			printf 'unreadable test file: %s\n' "$path" >&2
			return 1
		fi
	done
	awk -f "$repo_root/scripts/ci/lib/discarded-stdout.awk" "$@" >&2
}

# Verifies each planted one-statement suite produces the expected verdict and exact file:line diagnostic.
assert_guard_case() {
	local verdict="$1" want_line="$2" slug="$3" content="$4"
	local planted="$suite_root/guard-$slug.sh"
	printf '%s\n' "$content" >"$planted"
	if [[ "$verdict" == report ]]; then
		if ! expect_failure_matching "$planted:$want_line:" \
			check_no_discarded_interpreter_stdout "$planted"; then
			printf 'guard case %s expected report at line %s\n' "$slug" "$want_line" >&2
			return 1
		fi
		if [[ "$policy_failure_output" == *$'\n'* ]]; then
			printf 'guard case %s reported extra lines: %s\n' "$slug" "$policy_failure_output" >&2
			return 1
		fi
		return 0
	fi
	if ! check_no_discarded_interpreter_stdout "$planted"; then
		printf 'guard case %s was unexpectedly reported\n' "$slug" >&2
		return 1
	fi
}

# Reads verdict~line~name~suite rows from stdin and checks the guard's answer to each planted suite.
run_discarded_stdout_guard_tests() {
	while IFS='~' read -r verdict want_line slug encoded; do
		[[ -n "$verdict" ]] || continue
		local body=""
		printf -v body '%b' "$encoded"
		assert_guard_case "$verdict" "$want_line" "$slug" "$body"
	done
}

# Checks that the guard refuses an empty, missing or unreadable file list.
run_discarded_stdout_refusal_tests() {
	if ! expect_failure_matching 'no test files supplied' \
		check_no_discarded_interpreter_stdout </dev/null; then
		printf 'discarded-stdout guard accepted zero files\n' >&2
		exit 1
	fi
	if ! expect_failure_matching 'unreadable test file:' \
		check_no_discarded_interpreter_stdout "$suite_root/missing_test.sh"; then
		printf 'discarded-stdout guard accepted missing file\n' >&2
		exit 1
	fi
	if (( EUID != 0 )); then
		local unreadable="$suite_root/unreadable_test.sh"
		printf '%s\n' '#!/usr/bin/env bash' >"$unreadable"
		chmod 000 "$unreadable"
		if ! expect_failure_matching 'unreadable test file:' \
			check_no_discarded_interpreter_stdout "$unreadable"; then
			chmod 600 "$unreadable"
			printf 'discarded-stdout guard accepted unreadable file\n' >&2
			exit 1
		fi
		chmod 600 "$unreadable"
	fi
}

run_discarded_stdout_guard_tests <<'CASES'
report~2~cmd-bash~#!/usr/bin/env bash\nbash check.sh >/dev/null
report~2~cmd-sh~#!/usr/bin/env bash\nsh check.sh >/dev/null
report~2~cmd-python3~#!/usr/bin/env bash\npython3 check.py >/dev/null
report~2~spell-spaced~#!/usr/bin/env bash\nbash check.sh > /dev/null
report~2~spell-fd1~#!/usr/bin/env bash\nbash check.sh 1>/dev/null
report~2~spell-amp~#!/usr/bin/env bash\nbash check.sh &>/dev/null
report~2~spell-2to1~#!/usr/bin/env bash\nbash check.sh >/dev/null 2>&1
report~2~spell-before-cmd~#!/usr/bin/env bash\n>/dev/null bash check.sh
report~2~spell-before-2to1~#!/usr/bin/env bash\n>/dev/null 2>&1 bash check.sh
report~2~spell-middle~#!/usr/bin/env bash\nbash >/dev/null check.sh --flag
report~2~spell-trailing-comment~#!/usr/bin/env bash\nbash check.sh >/dev/null # quiet
report~2~prefix-blanks~#!/usr/bin/env bash\n\t  bash check.sh >/dev/null
report~2~prefix-subshell-cd~#!/usr/bin/env bash\n(cd "$repo" && bash "$check" "$a") >/dev/null
report~2~prefix-assign-plain~#!/usr/bin/env bash\nFOO=1 BAR=two sh check.sh >/dev/null
report~2~prefix-assign-dquote-blanks~#!/usr/bin/env bash\nFOO="two words" bash check.sh >/dev/null
report~2~prefix-assign-multiline-quote~#!/usr/bin/env bash\nFOO="line one\nline two" bash check.sh >/dev/null
report~2~prefix-assign-squote-blanks~#!/usr/bin/env bash\nFOO='two words' bash check.sh >/dev/null
report~2~prefix-assign-escaped-dquote~#!/usr/bin/env bash\nFOO="a \\" b" bash check.sh >/dev/null
report~2~prefix-assign-squote-backslash~#!/usr/bin/env bash\nFOO='a\\' bash check.sh >/dev/null
report~2~prefix-assign-ansi-c~#!/usr/bin/env bash\nFOO=$'don\\'t skip' bash check.sh >/dev/null
report~2~prefix-assign-escaped-blank~#!/usr/bin/env bash\nFOO=two\\ words bash check.sh >/dev/null
report~2~prefix-env-flag~#!/usr/bin/env bash\nenv -i bash check.sh >/dev/null
report~2~prefix-env-unset~#!/usr/bin/env bash\nenv -u TERRAFORM_BIN bash check.sh >/dev/null
report~2~prefix-env-long-unset~#!/usr/bin/env bash\nenv --unset=TERRAFORM_BIN python3 check.py >/dev/null
report~2~prefix-env-assign-redir~#!/usr/bin/env bash\nenv FOO="a b" >/dev/null 2>&1 bash check.sh
report~2~prefix-combined~#!/usr/bin/env bash\n(cd "$repo" && A="1 2" env -i -u B C=3 python3 check.py) >/dev/null
report~3~cont-first-line~#!/usr/bin/env bash\n\nFOO=1 bash check.sh \\\n\t--root "$root" \\\n\t>/dev/null
report~2~cont-leading-backslash~#!/usr/bin/env bash\n\\\nbash check.sh >/dev/null
report~3~comment-trailing-backslash~#!/usr/bin/env bash\n# comment ending in backslash \\\nbash check.sh >/dev/null
report~2~hash-in-word~#!/usr/bin/env bash\nbash check#1.sh >/dev/null
report~3~herestring-not-heredoc~#!/usr/bin/env bash\ncat <<<EOF\nbash check.sh >/dev/null
report~5~heredoc-after-end~#!/usr/bin/env bash\ncat <<'EOF'\nok\nEOF\nbash check.sh >/dev/null
report~5~heredoc-spaced-after-end~#!/usr/bin/env bash\ncat << "EOF"\nok\nEOF\nbash check.sh >/dev/null
report~5~heredoc-dashed-after-end~#!/usr/bin/env bash\ncat <<-'EOF'\n\tok\n\tEOF\nbash check.sh >/dev/null
accept~0~not-if~#!/usr/bin/env bash\nif bash check.sh >/dev/null; then :; fi
accept~0~not-elif~#!/usr/bin/env bash\nif false; then :;\nelif bash check.sh >/dev/null; then :; fi
accept~0~not-while~#!/usr/bin/env bash\nwhile bash check.sh >/dev/null; do break; done
accept~0~not-until~#!/usr/bin/env bash\nuntil bash check.sh >/dev/null; do break; done
accept~0~not-bang~#!/usr/bin/env bash\n! bash check.sh >/dev/null
accept~0~not-saved-status~#!/usr/bin/env bash\nbash check.sh >/dev/null || status=$?
accept~0~not-saved-status-quoted~#!/usr/bin/env bash\n(cd "$repo" && bash check.sh) >/dev/null 2>&1 || status="$?"
accept~0~not-comment-col1~#!/usr/bin/env bash\n# bash check.sh >/dev/null
accept~0~not-comment-indented~#!/usr/bin/env bash\n\t# bash check.sh >/dev/null
accept~0~not-comment-redirect~#!/usr/bin/env bash\nbash check.sh # >/dev/null
accept~0~not-heredoc-quoted~#!/usr/bin/env bash\ncat <<'EOF'\nbash check.sh >/dev/null\nEOF
accept~0~not-heredoc-spaced~#!/usr/bin/env bash\ncat << "EOF"\nsh check.sh >/dev/null\nEOF
accept~0~not-heredoc-dashed~#!/usr/bin/env bash\ncat <<-'EOF'\n\tpython3 check.py >/dev/null\n\tEOF
accept~0~not-printf-single~#!/usr/bin/env bash\nprintf '%s\\n' 'bash check.sh >/dev/null'
accept~0~not-printf-multiline~#!/usr/bin/env bash\nprintf '%s\\n' '\nbash check.sh >/dev/null\n'
accept~0~not-stderr-only~#!/usr/bin/env bash\nbash check.sh 2>/dev/null
accept~0~not-expect-failure~#!/usr/bin/env bash\nexpect_failure bash check.sh >/dev/null
accept~0~not-expect-failure-matching~#!/usr/bin/env bash\nexpect_failure_matching 'boom' bash check.sh >/dev/null
accept~0~not-wrapper-function~#!/usr/bin/env bash\nrun_policy >/dev/null\nrun_installer >/dev/null
accept~0~not-sh-prefix-command~#!/usr/bin/env bash\nshellcheck check.sh >/dev/null
accept~0~not-devnull-prefix-path~#!/usr/bin/env bash\nbash check.sh >/dev/null.log
accept~0~not-stdin-devnull~#!/usr/bin/env bash\npython3 check.py </dev/null
CASES
run_discarded_stdout_refusal_tests
check_no_discarded_interpreter_stdout "$repo_root"/scripts/ci/*_test.sh

printf 'policy-test library tests passed\n'
