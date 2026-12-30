#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
# shellcheck source=scripts/ci/lib/publish-policy.sh
. "$repo_root/scripts/ci/lib/publish-policy.sh"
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

# Only stderr identifies the reason for a failed publication check.
expect_failure_msg 'boom' bash -c 'printf boom >&2; exit 3'
expect_failure_matching 'wrong failure for' expect_failure_msg boom bash -c 'printf boom; exit 1'
expect_failure_matching 'expected failure:' expect_failure_msg boom bash -c 'printf boom >&2'
expect_failure_matching 'expected failure: true (boom)' expect_failure_msg boom true
expect_failure_matching 'expected a failure message' expect_failure_msg '' false
expect_failure_matching 'expected a command' expect_failure_msg boom
expect_failure_matching 'expected a command' expect_failure_msg boom ''

# An empty list or a blank name would silently drop a workflow check.
steps="$suite_root/steps.yml"
printf '      - name: %s\n' First Last >"$steps"
check_step_order "$steps" First Last
expect_failure_matching 'must order publish steps' check_step_order "$steps" Last First
expect_failure_matching 'expected publish steps' check_step_order "$steps"
expect_failure_matching 'expected a step name' check_step_order "$steps" '' Last
for check in check_publish_policy check_publish_literals check_publish_release publish_job_block \
	check_step_order check_publish_job_shape \
	check_manifest_identity check_publish_exclusions \
	check_release_mutations check_publish_mutations; do
	expect_failure_matching 'expected a workflow file' "$check" ''
done
expect_failure_matching 'expected a call log' check_attestation_calls ''
expect_failure_matching 'expected a verifier' mutate_attestation ''
expect_failure_matching 'expected a deprecated command' check_publish_exclusions "$steps" ''
expect_failure_matching 'expected a nonempty workflow' check_publish_exclusions /dev/null deprecated
expect_failure_matching 'expected a nonempty workflow' check_publish_exclusions "$suite_root" deprecated
require_literal "$steps" First Last
expect_failure_matching 'lacks required publication control: Missing' require_literal "$steps" First Missing
expect_failure_matching 'expected a file' require_literal '' First
expect_failure_matching 'expected a literal' require_literal "$steps"
expect_failure_matching 'expected a literal' require_literal "$steps" First ''

# A later step may tolerate errors without changing the required step.
printf '%s\n' '      - name: First' '        run: verify' \
	'      - run: notify' '        continue-on-error: true' \
	'      - name: Last' '        continue-on-error: true' '        run: report' >"$steps"
require_unconditional_step "$steps" First
expect_failure_msg 'must run Last on new and resumed publication' require_unconditional_step "$steps" Last

expect_failure_msg 'must run Missing on new and resumed publication' require_unconditional_step "$steps" Missing

printf 'policy-test library tests passed\n'
