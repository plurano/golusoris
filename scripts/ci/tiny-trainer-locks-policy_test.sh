#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly repo_root

# shellcheck source=scripts/ci/lib/policy-test.sh
. "$repo_root/scripts/ci/lib/policy-test.sh"
policy_suite_init "tiny-trainer-locks-policy"

require_error_matches() {
	local path="$1"
	shift
	local status=0 output
	output="$("$@" 2>&1)" || status=$?
	if ((status == 0)); then
		printf 'expected failure: %s\n' "$*" >&2
		return 1
	fi
	if ! grep -Fq -- "$path" <<<"$output"; then
		printf 'expected error to name %s, got: %s\n' "$path" "$output" >&2
		return 1
	fi
}

# shellcheck disable=SC1091 # Source path is dynamically resolved from repo_root at runtime.
source "$repo_root/scripts/ci/tiny-trainer-locks.sh"

# positive (3.11.16)
positive_fixture="$suite_root/positive.Dockerfile"
cat >"$positive_fixture" <<'EOF'
# syntax=docker/dockerfile:1.28
ARG PYTHON_IMAGE="python:3.11.16-slim-bookworm@sha256:4b4c524dc3dce996864e030c7bd9c6b0e517597189fee48f48e05b499442444b"
FROM ${PYTHON_IMAGE}
EOF
extracted="$(extract_dockerfile_python_version "$positive_fixture")"
if [[ "$extracted" != "3.11.16" ]]; then
	printf 'positive fixture: expected 3.11.16, got %s\n' "$extracted" >&2
	exit 1
fi

# negative: no ARG line
no_arg_fixture="$suite_root/no_arg.Dockerfile"
cat >"$no_arg_fixture" <<'EOF'
# syntax=docker/dockerfile:1.28
FROM debian:bookworm-slim
ARG VCS_REF="unknown"
EOF
require_error_matches "$no_arg_fixture" extract_dockerfile_python_version "$no_arg_fixture"

# negative: two ARG lines
two_arg_fixture="$suite_root/two_arg.Dockerfile"
cat >"$two_arg_fixture" <<'EOF'
# syntax=docker/dockerfile:1.28
ARG PYTHON_IMAGE="python:3.11.16-slim-bookworm@sha256:4b4c524dc3dce996864e030c7bd9c6b0e517597189fee48f48e05b499442444b"
FROM ${PYTHON_IMAGE}
ARG PYTHON_IMAGE="python:3.14.8-slim-trixie@sha256:fbecd461fc72d21b2143c6eaba25143738079154a6d0ea3da3aec724f50eed4a"
EOF
require_error_matches "$two_arg_fixture" extract_dockerfile_python_version "$two_arg_fixture"

# negative: python:3.14-slim without patch
no_patch_fixture="$suite_root/no_patch.Dockerfile"
cat >"$no_patch_fixture" <<'EOF'
# syntax=docker/dockerfile:1.28
ARG PYTHON_IMAGE="python:3.14-slim-bookworm@sha256:4b4c524dc3dce996864e030c7bd9c6b0e517597189fee48f48e05b499442444b"
FROM ${PYTHON_IMAGE}
EOF
require_error_matches "$no_patch_fixture" extract_dockerfile_python_version "$no_patch_fixture"

# boundary: digest present
boundary_digest_fixture="$suite_root/boundary_digest.Dockerfile"
cat >"$boundary_digest_fixture" <<'EOF'
ARG PYTHON_IMAGE="python:3.11.16-slim-bookworm@sha256:4b4c524dc3dce996864e030c7bd9c6b0e517597189fee48f48e05b499442444b"
FROM ${PYTHON_IMAGE}
EOF
extracted="$(extract_dockerfile_python_version "$boundary_digest_fixture")"
if [[ "$extracted" != "3.11.16" ]]; then
	printf 'boundary digest fixture: expected 3.11.16, got %s\n' "$extracted" >&2
	exit 1
fi

# boundary: digest absent
boundary_no_digest_fixture="$suite_root/boundary_no_digest.Dockerfile"
cat >"$boundary_no_digest_fixture" <<'EOF'
ARG PYTHON_IMAGE="python:3.11.16-slim-bookworm"
FROM ${PYTHON_IMAGE}
EOF
extracted="$(extract_dockerfile_python_version "$boundary_no_digest_fixture")"
if [[ "$extracted" != "3.11.16" ]]; then
	printf 'boundary no digest fixture: expected 3.11.16, got %s\n' "$extracted" >&2
	exit 1
fi

# repository Dockerfiles: each lock target yields a version (values move with Renovate, so none is pinned here)
for target in ai/tiny/trainers/gemma ai/tiny/trainers/litert ai/tiny/serve/tflite/sidecar; do
	extract_dockerfile_python_version "$repo_root/$target/Dockerfile" >/dev/null
done

tiny_trainer_lock_tmp="$suite_root/lock-tmp"
stub_audit_home="$suite_root/audit-home"
stub_audit_src="$suite_root/src"
stub_bin="$suite_root/stub-bin"
stub_call_log="$suite_root/pip-audit-calls.log"
stub_ignore_log="$suite_root/pip-audit-ignores.log"
stub_flagged_file="$suite_root/flagged-locks.txt"
stub_docker_args="$suite_root/docker-args.txt"
audit_err="$suite_root/audit.err"
audit_out="$suite_root/audit.out"
stub_vex="$stub_audit_src/.trivy/openvex.json"
sidecar_lock=ai/tiny/serve/tflite/sidecar/requirements.lock
mkdir -p "$tiny_trainer_lock_tmp" "$stub_audit_home/venv/bin" "$stub_audit_src/.trivy" "$stub_bin"
mkdir -p "$stub_audit_src/scripts/ci"
printf 'pip-audit==1\n' >"$stub_audit_src/scripts/ci/tiny-trainer-pip-audit.lock"
for target in "${LOCK_TARGETS[@]}"; do
	mkdir -p "$stub_audit_src/$target"
	printf 'fixture==1\n' >"$stub_audit_src/$target/requirements.lock"
done
printf '{"statements":[]}\n' >"$stub_vex"

cat >"$stub_bin/uv" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod 0755 "$stub_bin/uv"

cat >"$stub_audit_home/venv/bin/pip-audit" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
req=""
ignored=""
for ((i = 0; i < 32 && $# > 0; i++)); do
	case "$1" in
		--requirement)
			req="${2:?missing --requirement value}"
			shift
			;;
		--ignore-vuln)
			ignored+=$'\t'"${2:?missing --ignore-vuln value}"
			shift
			;;
	esac
	shift
done
if [[ -z "$req" ]]; then
	printf 'stub pip-audit: missing --requirement\n' >&2
	exit 2
fi
printf '%s\n' "$req" >>"$STUB_CALL_LOG"
printf '%s%s\n' "$req" "$ignored" >>"$STUB_IGNORE_LOG"
line_no=0
while IFS=$'\t' read -r flagged_lock advisory; do
	((line_no += 1))
	((line_no <= 32)) || exit 2
	if [[ "$req" == "$AUDIT_SRC/$flagged_lock" && "$ignored"$'\t' != *$'\t'"$advisory"$'\t'* ]]; then
		exit 1
	fi
done <"$STUB_FLAGGED_FILE"
exit 0
EOF
chmod 0755 "$stub_audit_home/venv/bin/pip-audit"

# Run the container sh -c script locally against the stubbed audit environment.
docker() {
	printf '%s\n' "$@" >"$stub_docker_args"
	local step=0
	for ((step = 0; step < 64 && $# > 0; step++)); do
		if [[ "$1" == -c ]]; then
			shift
			break
		fi
		shift
	done
	if (($# == 0)); then
		printf 'stub docker: missing -c script argument\n' >&2
		return 2
	fi
	local script="$1"
	shift
	AUDIT_HOME="$stub_audit_home" \
		AUDIT_SRC="$stub_audit_src" \
		AUDIT_PYTHON_VERSION="$AUDIT_PYTHON_VERSION" \
		STUB_CALL_LOG="$stub_call_log" \
		STUB_IGNORE_LOG="$stub_ignore_log" \
		STUB_FLAGGED_FILE="$stub_flagged_file" \
		PATH="$stub_bin:$PATH" \
		sh -eu -c "$script" "$@"
}

# Fail the policy suite naming the audit_locks test case and reason.
fail_audit_case() {
	local case_name="$1"
	local detail="$2"
	printf 'audit_locks %s: %s\n' "$case_name" "$detail" >&2
	exit 1
}

# Assert that pip-audit audited all four expected locks in order.
assert_four_audited_locks() {
	local case_name="$1"
	local expected="$suite_root/expected-calls.txt"
	cat >"$expected" <<EOF
$stub_audit_src/scripts/ci/tiny-trainer-pip-audit.lock
$stub_audit_src/ai/tiny/trainers/gemma/requirements.lock
$stub_audit_src/ai/tiny/trainers/litert/requirements.lock
$stub_audit_src/ai/tiny/serve/tflite/sidecar/requirements.lock
EOF
	local count
	count="$(wc -l <"$stub_call_log")"
	count="${count//[[:space:]]/}"
	if ((count != 4)) || ! cmp -s "$expected" "$stub_call_log"; then
		fail_audit_case "$case_name" "expected 4 ordered lock calls, got $count ($(tr '\n' ' ' <"$stub_call_log"))"
	fi
}

# Assert stderr has a single summary line before path checks run.
assert_single_stderr_line() {
	local case_name="$1"
	local err_lines
	err_lines="$(wc -l <"$audit_err")"
	err_lines="${err_lines//[[:space:]]/}"
	if ((err_lines != 1)); then
		fail_audit_case "$case_name" "expected 1 stderr line, got $err_lines: $(cat "$audit_err")"
	fi
}

# Reset the call log and flagged list, then run audit_locks capturing status and stderr.
run_audit_case() {
	: >"$stub_call_log"
	: >"$stub_ignore_log"
	: >"$stub_docker_args"
	: >"$stub_flagged_file"
	if (($# > 0)); then
		printf '%s\n' "$@" >"$stub_flagged_file"
	fi
	audit_status=0
	audit_locks "$stub_audit_src" >"$audit_out" 2>"$audit_err" || audit_status=$?
}

# positive: no lock flagged -> exit 0 and 4 audited locks
run_audit_case
if ((audit_status != 0)); then
	fail_audit_case "positive" "expected exit 0, got $audit_status ($(cat "$audit_err"))"
fi
if [[ -s "$audit_err" ]]; then
	fail_audit_case "positive" "expected empty stderr, got: $(cat "$audit_err")"
fi
if ! grep -Fxq 'AUDIT_HOME=/audit' "$stub_docker_args" || ! grep -Fxq 'AUDIT_SRC=/src' "$stub_docker_args"; then
	fail_audit_case "positive" "missing AUDIT_HOME or AUDIT_SRC docker --env flag"
fi
assert_four_audited_locks "positive"

# negative (planted second flagged lock): gemma and sidecar flagged -> non-zero, stderr names both, 4 audited locks
run_audit_case \
	$'ai/tiny/trainers/gemma/requirements.lock\tCVE-gemma' \
	$'ai/tiny/serve/tflite/sidecar/requirements.lock\tCVE-sidecar'
if ((audit_status == 0)); then
	fail_audit_case "negative" "expected non-zero exit, got 0"
fi
assert_four_audited_locks "negative"
assert_single_stderr_line "negative"
for expected_lock in \
	ai/tiny/trainers/gemma/requirements.lock \
	ai/tiny/serve/tflite/sidecar/requirements.lock; do
	if ! grep -Fq -- "$expected_lock" "$audit_err"; then
		fail_audit_case "negative" "stderr missing $expected_lock: $(cat "$audit_err")"
	fi
done
for clean_lock in \
	scripts/ci/tiny-trainer-pip-audit.lock \
	ai/tiny/trainers/litert/requirements.lock; do
	if grep -Fq -- "$clean_lock" "$audit_err"; then
		fail_audit_case "negative" "stderr unexpectedly named $clean_lock: $(cat "$audit_err")"
	fi
done

# boundary: only the first lock flagged -> non-zero, stderr names only it, 4 audited locks
run_audit_case $'scripts/ci/tiny-trainer-pip-audit.lock\tCVE-first'
if ((audit_status == 0)); then
	fail_audit_case "boundary" "expected non-zero exit, got 0"
fi
assert_four_audited_locks "boundary"
assert_single_stderr_line "boundary"
if ! grep -Fq -- "scripts/ci/tiny-trainer-pip-audit.lock" "$audit_err"; then
	fail_audit_case "boundary" "stderr missing audit lock: $(cat "$audit_err")"
fi
for clean_lock in \
	ai/tiny/trainers/gemma/requirements.lock \
	ai/tiny/trainers/litert/requirements.lock \
	ai/tiny/serve/tflite/sidecar/requirements.lock; do
	if grep -Fq -- "$clean_lock" "$audit_err"; then
		fail_audit_case "boundary" "stderr unexpectedly named $clean_lock: $(cat "$audit_err")"
	fi
done

# Write a VEX file whose only statement covers pillow 13.0.0 and expires on $1.
write_pillow_vex() {
	cat >"$stub_vex" <<EOF
{"statements":[{
  "vulnerability":{"name":"GHSA-rr9w-vmjp-9cg9","aliases":["CVE-2026-137940"]},
  "products":[{"@id":"pkg:pypi/pillow@13.0.0"}],
  "status":"not_affected",
  "status_notes":"expires: $1"
}]}
EOF
}

# Expect the audit to refuse with reason $1 and never start docker.
assert_vex_refused() {
	local reason="$1"
	run_audit_case
	if ((audit_status == 0)) || [[ -s "$stub_docker_args" ]] || ! grep -Fq -- "$reason" "$audit_err"; then
		fail_audit_case "$reason" "expected refusal before Docker, got $audit_status ($(cat "$audit_err"))"
	fi
}

printf 'Pillow==13.0.0 \\\n' >"$stub_audit_src/$sidecar_lock"
other_lock=ai/tiny/trainers/litert/requirements.lock
printf 'Pillow==12.0.0\n' >"$stub_audit_src/$other_lock"
write_pillow_vex 2099-12-31
finding="$sidecar_lock"$'\tGHSA-rr9w-vmjp-9cg9'
run_audit_case "$finding" "$other_lock"$'\tGHSA-rr9w-vmjp-9cg9'
assert_four_audited_locks "same advisory"
if ((audit_status == 0)) || [[ "$(cat "$audit_err")" != "pip-audit failed for lock(s): $other_lock" ]]; then
	fail_audit_case "same advisory" "expected only $other_lock to fail, got $audit_status ($(cat "$audit_err"))"
fi

run_audit_case "$finding"
if ((audit_status != 0)); then
	fail_audit_case "valid VEX" "expected exit 0, got $audit_status ($(cat "$audit_err"))"
fi
assert_four_audited_locks "valid VEX"
awk -v sidecar="$stub_audit_src/$sidecar_lock" '
	{print $0 ($0 == sidecar ? "\tGHSA-rr9w-vmjp-9cg9" : "")}
' "$stub_call_log" >"$suite_root/expected-ignores.txt"
if ! cmp -s "$suite_root/expected-ignores.txt" "$stub_ignore_log"; then
	fail_audit_case "valid VEX" "unexpected ignores: $(cat "$stub_ignore_log")"
fi
if [[ "$(cat "$audit_out")" != "pip-audit ignores: $finding" ]]; then
	fail_audit_case "valid VEX" "unexpected stdout: $(cat "$audit_out")"
fi

run_audit_case "$finding" "$sidecar_lock"$'\tGHSA-rr9w-vmjp-9cg9-extra'
if ((audit_status == 0)) || ! grep -Fq -- "$sidecar_lock" "$audit_err"; then
	fail_audit_case "second advisory" "expected sidecar failure, got $audit_status ($(cat "$audit_err"))"
fi
assert_four_audited_locks "second advisory"

write_pillow_vex 2000-01-01
assert_vex_refused "GHSA-rr9w-vmjp-9cg9 expired on 2000-01-01"
write_pillow_vex 2099-12-31
printf 'pillow==13.1.0\n' >"$stub_audit_src/$sidecar_lock"
assert_vex_refused "no lock pins pillow==13.0.0"
rm "$stub_vex"
assert_vex_refused "OpenVEX file not found"

printf 'tiny trainer locks policy tests passed\n'
