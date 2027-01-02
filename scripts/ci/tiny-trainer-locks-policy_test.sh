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

# repository Dockerfiles: each image lock target yields a version, while copier has no Dockerfile
for target in ai/tiny/trainers/gemma ai/tiny/trainers/litert ai/tiny/serve/tflite/sidecar; do
	extract_dockerfile_python_version "$repo_root/$target/Dockerfile" >/dev/null
done
if [[ "$COPIER_LOCK_TARGET" != internal/scaffold/copier || "$COPIER_PYTHON_VERSION" != 3.11 ]]; then
	printf 'unexpected copier target (%s) or Python version (%s)\n' "$COPIER_LOCK_TARGET" "$COPIER_PYTHON_VERSION" >&2
	exit 1
fi
if [[ -e "$repo_root/$COPIER_LOCK_TARGET/Dockerfile" ]]; then
	printf 'copier lock target must not carry a Dockerfile\n' >&2
	exit 1
fi

expected_contexts="$suite_root/expected-contexts.tsv"
cat >"$expected_contexts" <<EOF
GEMMA_LOCK_EXCLUDE_NEWER	ai/tiny/trainers/gemma/requirements.lock	file:ai/tiny/trainers/gemma/requirements.in
LITERT_LOCK_EXCLUDE_NEWER	ai/tiny/trainers/litert/requirements.lock	file:ai/tiny/trainers/litert/requirements.in
SIDECAR_LOCK_EXCLUDE_NEWER	ai/tiny/serve/tflite/sidecar/requirements.lock	file:ai/tiny/serve/tflite/sidecar/requirements.in
COPIER_LOCK_EXCLUDE_NEWER	$COPIER_LOCK_TARGET/requirements.lock	file:$COPIER_LOCK_TARGET/requirements.in
AUDIT_LOCK_EXCLUDE_NEWER	scripts/ci/tiny-trainer-pip-audit.lock	pin:pip-audit==$PIP_AUDIT_VERSION
EOF
actual_contexts="$suite_root/actual-contexts.tsv"
main --contexts >"$actual_contexts"
if ! cmp -s "$expected_contexts" "$actual_contexts"; then
	printf 'unexpected --contexts output:\n%s\n' "$(cat "$actual_contexts")" >&2
	exit 1
fi
if [[ "$(target_python_version "$repo_root" "$COPIER_LOCK_TARGET")" != "$COPIER_PYTHON_VERSION" ]]; then
	printf 'expected copier Python version %s\n' "$COPIER_PYTHON_VERSION" >&2
	exit 1
fi

stub_audit_src="$suite_root/src"
stub_compile_index="$suite_root/compile-index.json"
stub_bin="$suite_root/stub-bin"
stub_call_log="$suite_root/pip-audit-calls.log"
stub_ignore_log="$suite_root/pip-audit-ignores.log"
stub_flagged_file="$suite_root/flagged-locks.txt"
stub_docker_args="$suite_root/docker-args.txt"
audit_err="$suite_root/audit.err"
audit_out="$suite_root/audit.out"
stub_vex="$stub_audit_src/.trivy/openvex.json"
sidecar_lock=ai/tiny/serve/tflite/sidecar/requirements.lock
copier_lock="$COPIER_LOCK_TARGET/requirements.lock"
mkdir -p "$stub_audit_src/.trivy" "$stub_bin"
mkdir -p "$stub_audit_src/scripts/ci"
printf 'pip-audit==1\n' >"$stub_audit_src/scripts/ci/tiny-trainer-pip-audit.lock"
for target in "${LOCK_TARGETS[@]}"; do
	mkdir -p "$stub_audit_src/$target"
	printf 'fixture==1\n' >"$stub_audit_src/$target/requirements.lock"
done
printf '{"statements":[]}\n' >"$stub_vex"

cat >"$stub_bin/uv" <<'EOF'
#!/usr/bin/env bash
set -eu
if [[ "$STUB_FAILURE" == "$1" ]]; then
	exit 9
fi
if [[ "$1" == pip ]]; then
	mkdir -p "$AUDIT_HOME/venv/bin"
	cp "$STUB_BIN/pip-audit" "$AUDIT_HOME/venv/bin/pip-audit"
fi
EOF
chmod 0755 "$stub_bin/uv"

cat >"$stub_bin/pip-audit" <<'EOF'
#!/usr/bin/env python3
import json
import os
import re
import sys
from pathlib import Path

args = sys.argv[1:]
req = Path(args[args.index("--requirement") + 1])
with Path(os.environ["STUB_CALL_LOG"]).open("a", encoding="utf-8") as log:
    print(req, file=log)
if any(arg.split("=")[0] == "--ignore-vuln" for arg in args):
    Path(os.environ["STUB_IGNORE_LOG"]).write_text(str(args), encoding="utf-8")
    sys.exit(2)
if not {"--strict", "--disable-pip", "--require-hashes"} <= set(args):
    sys.exit(2)
if args[args.index("--format") + 1] != "json":
    sys.exit(2)
output = Path(args[args.index("--output") + 1])
fault = os.environ["STUB_FAILURE"] if req.name == "tiny-trainer-pip-audit.lock" else ""
if fault in ("fatal", "stale"):
    sys.exit(1)
if fault == "empty":
    output.touch()
    sys.exit(0)
pins = re.findall(r"^([\w.-]+)==([^\s;\\]+)", req.read_text(encoding="utf-8"), re.M)
deps = {name.lower(): {"name": name, "version": version, "vulns": []} for name, version in pins}
for line in Path(os.environ["STUB_FLAGGED_FILE"]).read_text(encoding="utf-8").splitlines():
    lock, advisory, *package = line.split("\t")
    if req == Path(os.environ["AUDIT_SRC"]) / lock:
        dep = deps[package[0]] if package else next(iter(deps.values()))
        dep["vulns"].append({"id": advisory, "aliases": [], "fix_versions": [], "description": ""})
if fault == "unflagged":
    next(iter(deps.values()))["vulns"].append(
        {"id": "CVE-unflagged", "aliases": [], "fix_versions": [], "description": ""}
    )
data = {"dependencies": list(deps.values()), "fixes": []}
output.write_text("{" if fault == "invalid" else json.dumps(data), encoding="utf-8")
status = int(any(dep["vulns"] for dep in deps.values()))
sys.exit({"unexpected": 2, "unreported": 1, "unflagged": 0}.get(fault, status))
EOF
chmod 0755 "$stub_bin/pip-audit"

# Fault-inject missing or failed compile output before delegating to the Python stub.
run_compile_stub() {
	local mount_src="" item
	for item in "$@"; do
		case "$item" in
			type=bind,src=*,dst=/src)
				mount_src="${item#type=bind,src=}"
				mount_src="${mount_src%,dst=/src}"
				;;
		esac
	done
	if [[ -n "${stub_compile_pkg:-}" && -f "$mount_src/requirements.in" ]] &&
		grep -Eq "^${stub_compile_pkg}==" "$mount_src/requirements.in"; then
		case "${stub_compile_fault:-}" in
			no-output) return 0 ;;
			fail)
				printf '# partial lock\n' >"$mount_src/requirements.lock"
				return 1
				;;
		esac
	fi
	REGEN_STUB_INDEX="$stub_compile_index" \
		python3 -B "$repo_root/scripts/ci/testdata/regen_docker_stub.py" "$@"
}

# Run the container sh -c audit script or uv pip compile stub locally.
docker() {
	printf '%s\n' "$@" >>"$stub_docker_args"
	if [[ "${stub_failure:-}" == docker ]]; then
		return 125
	fi
	local arg
	for arg in "$@"; do
		if [[ "$arg" == compile ]]; then
			run_compile_stub "$@"
			return $?
		fi
	done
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
	AUDIT_HOME="$tiny_trainer_lock_tmp/audit" \
		STUB_BIN="$stub_bin" \
		STUB_FAILURE="${stub_failure:-}" \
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

# Assert that pip-audit audited all five expected locks in order.
assert_every_lock_audited() {
	local case_name="$1"
	local expected="$suite_root/expected-calls.txt"
	cat >"$expected" <<EOF
$stub_audit_src/scripts/ci/tiny-trainer-pip-audit.lock
$stub_audit_src/ai/tiny/trainers/gemma/requirements.lock
$stub_audit_src/ai/tiny/trainers/litert/requirements.lock
$stub_audit_src/ai/tiny/serve/tflite/sidecar/requirements.lock
$stub_audit_src/$copier_lock
EOF
	local count
	count="$(wc -l <"$stub_call_log")"
	count="${count//[[:space:]]/}"
	if ((count != MAX_LOCK_CONTEXTS)) || ! cmp -s "$expected" "$stub_call_log"; then
		fail_audit_case "$case_name" "expected $MAX_LOCK_CONTEXTS ordered lock calls, got $count ($(tr '\n' ' ' <"$stub_call_log"))"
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
	tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
	: >"$stub_call_log"
	: >"$stub_ignore_log"
	: >"$stub_docker_args"
	: >"$stub_flagged_file"
	if (($# > 0)); then
		printf '%s\n' "$@" >"$stub_flagged_file"
	fi
	audit_status=0
	if [[ "${stub_failure:-}" == mkdir ]]; then
		tiny_trainer_lock_tmp="$stub_flagged_file"
	elif [[ "${stub_failure:-}" == stale ]]; then
		mkdir -p "$tiny_trainer_lock_tmp/audit/reports"
		printf '%s\n' '{"dependencies":[{"name":"pip-audit","version":"1","vulns":[]}],"fixes":[]}' \
			>"$tiny_trainer_lock_tmp/audit/reports/0.json"
	fi
	audit_locks "$stub_audit_src" "${audit_scope:-}" >"$audit_out" 2>"$audit_err" || audit_status=$?
	if [[ -s "$stub_ignore_log" ]]; then
		fail_audit_case "arguments" "unexpected --ignore-vuln: $(cat "$stub_ignore_log")"
	fi
}

# Every tool failure takes precedence over a finding in a later lock.
for fault in stale fatal empty unexpected unreported unflagged invalid docker venv pip mkdir; do
	stub_failure="$fault" run_audit_case "$sidecar_lock"$'\tCVE-sidecar'
	if ((audit_status != 3)); then
		fail_audit_case "$fault" "expected exit 3, got $audit_status ($(cat "$audit_err"))"
	fi
	case "$fault" in
		fatal | empty | unexpected | unreported | unflagged | invalid) assert_every_lock_audited "$fault" ;;
		*) [[ ! -s "$stub_call_log" ]] || fail_audit_case "$fault" "unexpected scan" ;;
	esac
done

# Check main against the repository locks or a fixture that must fail before Docker.
assert_main_status() {
	local stub_audit_src="$repo_root" stub_failure="$1" expected="$2" status=0
	local mode="${3:---audit}" refusal="${4-}"
	: >"$stub_docker_args"
	: >"$stub_call_log"
	: >"$stub_flagged_file"
	if [[ "$stub_failure" == finding ]]; then
		printf '%s\tCVE-first\n' "$audit_lock" >"$stub_flagged_file"
	fi
	TMPDIR="$suite_root" main "$mode" >"$audit_out" 2>"$audit_err" || status=$?
	if [[ -n "$refusal" ]]; then
		if [[ -s "$stub_docker_args" ]]; then
			fail_audit_case "main $mode $stub_failure" "Docker ran before refusal ($(cat "$audit_err"))"
		fi
		if ((status != expected)) || ! grep -Fxq -- "$refusal" "$audit_err"; then
			fail_audit_case "main $mode $stub_failure" "expected exit $expected before Docker with '$refusal', got $status ($(cat "$audit_err"))"
		fi
		return 0
	fi
	if ((status != expected)) || [[ ! -s "$stub_docker_args" || -s "$stub_ignore_log" ]]; then
		fail_audit_case "main $stub_failure" "expected $expected, got $status ($(cat "$audit_err"))"
	fi
	if [[ "$stub_failure" != docker ]]; then
		assert_every_lock_audited "main $stub_failure"
	fi
}

audit_lock=scripts/ci/tiny-trainer-pip-audit.lock
assert_main_status docker 3
assert_main_status finding 1
assert_main_status clean 0

run_audit_case
if ((audit_status != 0)) || [[ -s "$audit_err" ]]; then
	fail_audit_case "positive" "expected clean exit, got $audit_status ($(cat "$audit_err"))"
fi
for arg in AUDIT_HOME=/audit AUDIT_SRC=/src "$(id -u):$(id -g)" \
	"type=bind,src=$stub_audit_src,dst=/src,readonly" "type=bind,src=$tiny_trainer_lock_tmp/audit,dst=/audit"; do
	grep -Fxq -- "$arg" "$stub_docker_args" || fail_audit_case "positive" "missing $arg"
done
assert_every_lock_audited "positive"

# Exact summaries catch extra clean locks and changes in lock order.
gemma_lock=ai/tiny/trainers/gemma/requirements.lock
run_audit_case "$gemma_lock"$'\tCVE-gemma' "$sidecar_lock"$'\tCVE-sidecar'
assert_every_lock_audited "negative"
assert_single_stderr_line "negative"
if ((audit_status != 1)) || [[ "$(cat "$audit_err")" != "pip-audit failed for lock(s): $gemma_lock $sidecar_lock" ]]; then
	fail_audit_case "negative" "expected both findings, got $audit_status ($(cat "$audit_err"))"
fi

run_audit_case "$audit_lock"$'\tCVE-first'
assert_every_lock_audited "boundary"
assert_single_stderr_line "boundary"
if ((audit_status != 1)) || [[ "$(cat "$audit_err")" != "pip-audit failed for lock(s): $audit_lock" ]]; then
	fail_audit_case "boundary" "expected only the first lock, got $audit_status ($(cat "$audit_err"))"
fi

# A scoped audit scans the locks of one image and of pip-audit, so findings in another image cannot block that image.
scoped_calls() {
	printf '%s\n' "$1/$audit_lock" "$1/$2"
}

# Assert the exit status of a scoped audit and that it scanned exactly those two locks.
assert_scoped_audit() {
	local case_name="$1" lock="$2" expected="$3"
	shift 3
	audit_scope="${lock%/requirements.lock}" run_audit_case "$@"
	if ((audit_status != expected)) || [[ "$(cat "$stub_call_log")" != "$(scoped_calls "$stub_audit_src" "$lock")" ]]; then
		fail_audit_case "$case_name" "expected exit $expected for $lock, got $audit_status ($(cat "$stub_call_log" "$audit_err"))"
	fi
}
assert_scoped_audit "scoped clean" "$sidecar_lock" 0 "$gemma_lock"$'\tCVE-gemma'
assert_scoped_audit "scoped pip-audit finding" "$sidecar_lock" 1 "$audit_lock"$'\tCVE-first'
assert_scoped_audit "scoped finding" "$sidecar_lock" 1 "$sidecar_lock"$'\tCVE-sidecar'
assert_scoped_audit "scoped trainer" "$gemma_lock" 1 "$gemma_lock"$'\tCVE-gemma'
assert_scoped_audit "scoped copier clean" "$copier_lock" 0 "$gemma_lock"$'\tCVE-gemma'
assert_scoped_audit "scoped copier finding" "$copier_lock" 1 "$copier_lock"$'\tCVE-copier'

# main passes the scope on and names it.
: >"$stub_call_log"
: >"$stub_flagged_file"
scoped_out="$(stub_audit_src="$repo_root" TMPDIR="$suite_root" main --audit "${sidecar_lock%/requirements.lock}")"
if [[ "$(cat "$stub_call_log")" != "$(scoped_calls "$repo_root" "$sidecar_lock")" ]] ||
	[[ "$scoped_out" != *"tiny trainer locks: audit (${sidecar_lock%/requirements.lock} and pip-audit)" ]]; then
	fail_audit_case "main scoped" "got $(cat "$stub_call_log"): $scoped_out"
fi
: >"$stub_call_log"
scoped_copier_out="$(stub_audit_src="$repo_root" TMPDIR="$suite_root" main --audit "${copier_lock%/requirements.lock}")"
if [[ "$(cat "$stub_call_log")" != "$(scoped_calls "$repo_root" "$copier_lock")" ]] ||
	[[ "$scoped_copier_out" != *"tiny trainer locks: audit (${copier_lock%/requirements.lock} and pip-audit)" ]]; then
	fail_audit_case "main scoped copier" "got $(cat "$stub_call_log"): $scoped_copier_out"
fi

# The stub root has no Dockerfiles: a scoped audit ignores them, an audit of every lock refuses.
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
: >"$stub_call_log"
if ! process_locks --audit "$stub_audit_src" 3 "${sidecar_lock%/requirements.lock}" >"$audit_out" 2>"$audit_err" ||
	[[ "$(cat "$stub_call_log")" != "$(scoped_calls "$stub_audit_src" "$sidecar_lock")" ]]; then
	fail_audit_case "scoped without Dockerfiles" "got $(cat "$stub_call_log" "$audit_err")"
fi
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
: >"$stub_call_log"
if ! process_locks --audit "$stub_audit_src" 3 "${copier_lock%/requirements.lock}" >"$audit_out" 2>"$audit_err" ||
	[[ "$(cat "$stub_call_log")" != "$(scoped_calls "$stub_audit_src" "$copier_lock")" ]]; then
	fail_audit_case "scoped copier without Dockerfiles" "got $(cat "$stub_call_log" "$audit_err")"
fi
printf '%s\n' "$sidecar_lock"$'\tCVE-sidecar' >"$stub_flagged_file"
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
audit_status=0
process_locks --audit "$stub_audit_src" 3 "${sidecar_lock%/requirements.lock}" >"$audit_out" 2>"$audit_err" || audit_status=$?
if ((audit_status != 1)); then
	fail_audit_case "scoped finding through process_locks" "expected exit 1, got $audit_status ($(cat "$audit_err"))"
fi
: >"$stub_flagged_file"

# Missing lock in audit fails closed before Docker runs.
rm "$stub_audit_src/$copier_lock"
run_audit_case
if ((audit_status != 3)) || [[ -s "$stub_docker_args" ]] || ! grep -Fq "could not read lock $copier_lock" "$audit_err"; then
	fail_audit_case "missing copier lock audit" "expected refusal before Docker, got $audit_status ($(cat "$audit_err"))"
fi
printf 'fixture==1\n' >"$stub_audit_src/$copier_lock"

# Compile/check contract: universal Python 3.11 for copier, missing and stale locks refused.
stub_compile_src="$suite_root/compile-src"
mkdir -p "$stub_compile_src/scripts/ci" "$stub_compile_src/$COPIER_LOCK_TARGET"
for target in ai/tiny/trainers/gemma ai/tiny/trainers/litert ai/tiny/serve/tflite/sidecar; do
	mkdir -p "$stub_compile_src/$target"
	cp "$positive_fixture" "$stub_compile_src/$target/Dockerfile"
	printf 'fixture==1.0\n' >"$stub_compile_src/$target/requirements.in"
done
printf 'copier==9.19.3\n' >"$stub_compile_src/$COPIER_LOCK_TARGET/requirements.in"
cat >"$stub_compile_index" <<EOF
{
  "fixture": [["1.0", "2026-01-01T00:00:00Z", []]],
  "copier": [
    ["9.19.3", "2026-01-01T00:00:00Z", ["pywin32"]],
    ["9.20.0", "2026-01-01T00:00:00Z", ["pywin32"]]
  ],
  "pywin32": [["311", "2026-01-01T00:00:00Z", [], "sys_platform == 'win32'"]],
  "pip-audit": [["$PIP_AUDIT_VERSION", "2026-01-01T00:00:00Z", []]]
}
EOF
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
: >"$stub_docker_args"
process_locks --write "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err"
if [[ "$(cat "$audit_out")" != "tiny trainer locks: write ($MAX_LOCK_CONTEXTS contexts)" ]] ||
	! grep -Fq -- "--python-version $COPIER_PYTHON_VERSION --universal" "$stub_compile_src/$copier_lock" ||
	grep -Fq -- 'copier=' "$stub_docker_args"; then
	fail_audit_case "compile write copier" "unexpected copier compile output ($(cat "$audit_out" "$audit_err"))"
fi
for other_compiled in \
	ai/tiny/trainers/gemma/requirements.lock \
	ai/tiny/trainers/litert/requirements.lock \
	ai/tiny/serve/tflite/sidecar/requirements.lock \
	scripts/ci/tiny-trainer-pip-audit.lock; do
	if grep -Fq -- '--universal' "$stub_compile_src/$other_compiled"; then
		fail_audit_case "compile non-universal" "unexpected --universal in $other_compiled"
	fi
done
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
process_locks --check "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err"
if [[ "$(cat "$audit_out")" != "tiny trainer locks: check ($MAX_LOCK_CONTEXTS contexts)" ]]; then
	fail_audit_case "compile check clean" "got $(cat "$audit_out" "$audit_err")"
fi
rm "$stub_compile_src/$copier_lock"
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
check_status=0
process_locks --check "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err" || check_status=$?
if ((check_status != 1)) || ! grep -Fq "$copier_lock is stale" "$audit_err"; then
	fail_audit_case "missing copier lock check" "expected stale failure, got $check_status ($(cat "$audit_err"))"
fi
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
process_locks --write "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err"
printf 'copier==9.20.0\n' >"$stub_compile_src/$COPIER_LOCK_TARGET/requirements.in"
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
check_status=0
process_locks --check "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err" || check_status=$?
if ((check_status != 1)) || ! grep -Fq "$copier_lock is stale" "$audit_err"; then
	fail_audit_case "stale copier lock check" "expected stale failure, got $check_status ($(cat "$audit_err"))"
fi

# A failed compile or header write must leave every committed lock untouched.
assert_compile_write_refused() {
	local case_name="$1" pkg="$2" fault="$3"
	local snapshot_dir lock write_status=0
	local -a all_locks=(
		ai/tiny/trainers/gemma/requirements.lock
		ai/tiny/trainers/litert/requirements.lock
		ai/tiny/serve/tflite/sidecar/requirements.lock
		"$copier_lock"
		"$audit_lock"
	)
	snapshot_dir="$(mktemp -d "$suite_root/compile-snapshot.XXXXXX")"
	for lock in "${all_locks[@]}"; do
		mkdir -p "$snapshot_dir/$(dirname "$lock")"
		cp "$stub_compile_src/$lock" "$snapshot_dir/$lock"
	done
	tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
	: >"$stub_docker_args"
	if [[ "$fault" == docker ]]; then
		stub_failure=docker \
			process_locks --write "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err" || write_status=$?
	else
		stub_compile_pkg="$pkg" stub_compile_fault="$fault" \
			process_locks --write "$stub_compile_src" 1 '' >"$audit_out" 2>"$audit_err" || write_status=$?
	fi
	if ((write_status != 1)) || [[ "$(cat "$audit_out")" == *"tiny trainer locks: write"* ]]; then
		fail_audit_case "$case_name" "expected --write to exit 1, got $write_status ($(cat "$audit_out" "$audit_err"))"
	fi
	if [[ "$pkg" == pip-audit && "$(grep -Fxc compile "$stub_docker_args")" != "$MAX_LOCK_CONTEXTS" ]]; then
		fail_audit_case "$case_name" "expected $MAX_LOCK_CONTEXTS compile calls before failure"
	fi
	for lock in "${all_locks[@]}"; do
		if ! cmp -s "$snapshot_dir/$lock" "$stub_compile_src/$lock"; then
			fail_audit_case "$case_name" "committed lock $lock modified on failed --write"
		fi
	done
}

assert_compile_write_refused "copier compile without lock" copier no-output
assert_compile_write_refused "copier compile failure" copier fail
assert_compile_write_refused "docker compile failure" '' docker
# Make even a single premature install visible to cmp.
for target in "${LOCK_TARGETS[@]}"; do
	printf '# pending update\n' >>"$stub_compile_src/$target/requirements.lock"
done
assert_compile_write_refused "pip-audit compile without lock" pip-audit no-output
assert_compile_write_refused "pip-audit compile failure" pip-audit fail
(
	header_count=0
	# shellcheck disable=SC2329 # add_spdx_header invokes this stub indirectly.
	# Fail the first header write on the last lock, after the pending Copier update.
	printf() {
		if [[ "${2-}" == '# SPDX-FileCopyrightText:'* ]]; then
			((header_count += 1))
			if ((header_count == MAX_LOCK_CONTEXTS)); then
				return 1
			fi
		fi
		# shellcheck disable=SC2059 # Forward the original printf format and arguments unchanged.
		builtin printf "$@"
	}
	assert_compile_write_refused "pip-audit header printf failure" '' ''
	if ((header_count != MAX_LOCK_CONTEXTS)); then
		fail_audit_case "pip-audit header printf failure" "expected $MAX_LOCK_CONTEXTS headers, got $header_count"
	fi
)
# Bash 3.2 ignores failed subshells under set -e, and attaching || would disable it inside.
subshell_status=$?
((subshell_status == 0)) || exit "$subshell_status"
printf 'fixture==1.0\n' >"$suite_root/generated.lock"
expect_failure add_spdx_header "$positive_fixture" "$suite_root"
expect_failure materialize_lock --write "$suite_root/generated.lock" "$suite_root/missing-dir/requirements.lock"

# Expect usage and exit 2 before Docker starts.
assert_usage_refused() {
	local status=0
	: >"$stub_docker_args"
	TMPDIR="$suite_root" main "$@" >"$audit_out" 2>"$audit_err" || status=$?
	if ((status != 2)) || [[ -s "$stub_docker_args" ]] || ! grep -q '^usage: ' "$audit_err"; then
		fail_audit_case "usage $*" "expected exit 2 before Docker, got $status ($(cat "$audit_err"))"
	fi
}
assert_usage_refused --audit ai/tiny/trainers/unknown
assert_usage_refused --audit internal/scaffold/unknown
assert_usage_refused --audit "$copier_lock"
assert_usage_refused --audit ''
assert_usage_refused --audit ai/tiny/trainers/gemma ai/tiny/trainers/litert
assert_usage_refused --check ai/tiny/trainers/gemma
assert_usage_refused --check "$COPIER_LOCK_TARGET"
assert_usage_refused --write "$COPIER_LOCK_TARGET"
assert_usage_refused --bogus

# Source a copy so even a broken --write can only install into the fixture.
(
	cp "$repo_root/scripts/ci/"{tiny-trainer-locks.sh,*.py} "$stub_compile_src/scripts/ci/"
	mkdir -p "$stub_compile_src/.trivy"
	cp "$stub_vex" "$stub_compile_src/.trivy/"
	# shellcheck source=scripts/ci/tiny-trainer-locks.sh
	source "$stub_compile_src/scripts/ci/tiny-trainer-locks.sh"
	sidecar_dockerfile="$stub_compile_src/${sidecar_lock%/*}/Dockerfile"
	# Control: the untouched fixture reaches Docker, so an empty Docker log below means a refusal.
	: >"$stub_docker_args"
	stub_audit_src="$stub_compile_src" TMPDIR="$suite_root" main --audit >"$audit_out" 2>"$audit_err" ||
		fail_audit_case "fixture audit" "expected exit 0, got $? ($(cat "$audit_err"))"
	if [[ ! -s "$stub_docker_args" ]]; then
		fail_audit_case "fixture audit" "Docker did not start"
	fi
	cp "$no_arg_fixture" "$sidecar_dockerfile"
	reason="$sidecar_dockerfile: missing ARG PYTHON_IMAGE= directive"
	assert_main_status missing-version 1 --check "$reason"
	assert_main_status missing-version 1 --write "$reason"
	assert_main_status missing-version 3 --audit "$reason"
	cp "$positive_fixture" "$sidecar_dockerfile"

	collect_target_versions "$stub_compile_src" 1
	# shellcheck disable=SC2329 # process_locks calls this stub indirectly.
	# Keep the collected versions fixed so each case changes exactly one count.
	collect_target_versions() { :; }
	reason="lock authority must contain exactly $MAX_LOCK_TARGETS target entries"
	for mismatch in short-target extra-target short-version extra-version short-cutoff extra-cutoff; do
		(
			case "$mismatch" in
				short-target) unset 'LOCK_TARGETS[MAX_LOCK_TARGETS-1]' ;;
				extra-target) LOCK_TARGETS+=("$COPIER_LOCK_TARGET") ;;
				short-version) unset 'process_locks_versions[MAX_LOCK_TARGETS-1]' ;;
				extra-version) process_locks_versions+=("$COPIER_PYTHON_VERSION") ;;
				short-cutoff) unset 'LOCK_CUTOFF_NAMES[MAX_LOCK_TARGETS-1]' ;;
				extra-cutoff) LOCK_CUTOFF_NAMES+=(COPIER_LOCK_EXCLUDE_NEWER) ;;
			esac
			assert_main_status "$mismatch" 1 --check "$reason"
			assert_main_status "$mismatch" 1 --write "$reason"
			assert_main_status "$mismatch" 3 --audit "$reason"
		)
		subshell_status=$?
		((subshell_status == 0)) || exit "$subshell_status"
	done
)
subshell_status=$?
((subshell_status == 0)) || exit "$subshell_status"

# A full audit also refuses a missing Dockerfile before starting Docker.
tiny_trainer_lock_tmp="$(mktemp -d "$suite_root/lock-tmp.XXXXXX")"
: >"$stub_docker_args"
audit_status=0
process_locks --audit "$stub_audit_src" 3 '' >"$audit_out" 2>"$audit_err" || audit_status=$?
if ((audit_status != 3)) || [[ -s "$stub_docker_args" ]] || ! grep -Fq 'Dockerfile not found' "$audit_err"; then
	fail_audit_case "full audit without Dockerfiles" "expected exit 3, got $audit_status ($(cat "$audit_err"))"
fi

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
	if ((audit_status != 3)) || [[ -s "$stub_docker_args" ]] || ! grep -Fq -- "$reason" "$audit_err"; then
		fail_audit_case "$reason" "expected refusal before Docker, got $audit_status ($(cat "$audit_err"))"
	fi
}

printf 'Pillow==13.0.0 \\\n' >"$stub_audit_src/$sidecar_lock"
other_lock=ai/tiny/trainers/litert/requirements.lock
printf 'Pillow==12.0.0\n' >"$stub_audit_src/$other_lock"
write_pillow_vex 2099-12-31
finding="$sidecar_lock"$'\tGHSA-rr9w-vmjp-9cg9'
printf 'numpy==1.25.0\n' >>"$stub_audit_src/$sidecar_lock"
run_audit_case "$finding" "$finding"$'\tnumpy'
assert_every_lock_audited "second package"
if ((audit_status != 1)) || ! grep -Fxq "$sidecar_lock"$'\tnumpy\t1.25.0\tGHSA-rr9w-vmjp-9cg9' "$audit_out"; then
	fail_audit_case "second package" "expected NumPy failure, got $audit_status ($(cat "$audit_out"))"
fi

run_audit_case "$finding" "$other_lock"$'\tGHSA-rr9w-vmjp-9cg9'
assert_every_lock_audited "same advisory"
if ((audit_status != 1)) || [[ "$(cat "$audit_err")" != "pip-audit failed for lock(s): $other_lock" ]]; then
	fail_audit_case "same advisory" "expected only $other_lock to fail, got $audit_status ($(cat "$audit_err"))"
fi

run_audit_case "$finding"
if ((audit_status != 0)); then
	fail_audit_case "valid VEX" "expected exit 0, got $audit_status ($(cat "$audit_err"))"
fi
assert_every_lock_audited "valid VEX"
row="$sidecar_lock"$'\tpillow\t13.0.0\tGHSA-rr9w-vmjp-9cg9'
if [[ "$(cat "$audit_out")" != "pip-audit ignores: $row"$'\nexcused\t'"$row" ]]; then
	fail_audit_case "valid VEX" "unexpected stdout: $(cat "$audit_out")"
fi

run_audit_case "$finding" "$sidecar_lock"$'\tGHSA-rr9w-vmjp-9cg9-extra'
if ((audit_status != 1)) || ! grep -Fq -- "$sidecar_lock" "$audit_err"; then
	fail_audit_case "second advisory" "expected sidecar failure, got $audit_status ($(cat "$audit_err"))"
fi
assert_every_lock_audited "second advisory"

write_pillow_vex 2000-01-01
assert_scoped_audit "expired waiver of another image" "$gemma_lock" 0
assert_vex_refused "GHSA-rr9w-vmjp-9cg9 expired on 2000-01-01"
write_pillow_vex 2099-12-31
printf 'pillow==13.1.0\n' >"$stub_audit_src/$sidecar_lock"
assert_vex_refused "no lock pins pillow==13.0.0"
rm "$stub_vex"
assert_vex_refused "OpenVEX file not found"

# Print one job of a workflow without blank lines and comments, which do not end a step.
workflow_job() {
	awk -v job="  $2:" '/^  [^ #]/ { on = ($0 == job) } on && !/^[[:space:]]*(#|$)/' "$1"
}

audit_run=$'        shell: bash\n        run: bash scripts/ci/tiny-trainer-locks.sh --audit'
contracts_if=$'        if: github.event_name != \'push\' && !inputs.publish\n'
publish_if=$'        if: steps.existing.outputs.exists != \'true\'\n'
contracts_audit_head=$'      - name: Audit hash-locked dependencies\n'"$contracts_if$audit_run"
publish_audit_head=$'      - name: Audit hash-locked dependencies before publishing\n'"$publish_if"$'        shell: bash\n        env:\n          AUDIT_FOLDER: '
publish_audit_run="$(cat <<-'EOF'
	        run: |
	          set -euo pipefail
	          case "$AUDIT_FOLDER" in
	            ai/tiny/serve/tflite/sidecar|ai/tiny/trainers/gemma|ai/tiny/trainers/litert) ;;
	            *) printf 'unsupported audit folder: %q\n' "$AUDIT_FOLDER" >&2; exit 1 ;;
	          esac
	          bash scripts/ci/tiny-trainer-locks.sh --audit "$AUDIT_FOLDER"
	EOF
)"
publish_build=$'      - name: Build and push multi-arch candidate by digest\n'

# Matching the whole step leaves no room for another condition, another scope or an ignored failure.
check_workflow_audits() {
	local contracts publish contracts_audit="${contracts_audit%$'\n'}" publish_audit="${publish_audit%$'\n'}"
	contracts="$(workflow_job "$1" contracts)"$'\n'
	publish="$(workflow_job "$1" publish)"$'\n'
	if [[ "$contracts" != *"$contracts_audit" && "$contracts" != *"$contracts_audit      - "* ]]; then
		printf 'contracts must run the exact audit step\n'
	elif [[ "$publish" != *"$publish_audit$publish_build"* ]]; then
		printf 'publish must run the exact audit step directly before the push\n'
	elif [[ "${publish%%"$publish_audit"*}" == *'uses: docker/build-push-action@'* ]]; then
		printf 'publish must not push before the audit\n'
	elif grep -Eq '^    continue-on-error:' <<<"$contracts$publish"; then
		printf 'contracts and publish must not ignore failures\n'
	elif grep -Eq '^    if:' <<<"$contracts"; then
		printf 'contracts must not be conditional\n'
	elif ! grep -Eq '^    needs: \[contracts,' <<<"$publish"; then
		printf 'publish must need contracts\n'
	fi
}

# Replace the single occurrence of $2 in workflow $1 with $3, then expect message $4.
assert_workflow_refused() {
	local mutated="$suite_root/mutated.yml" got
	python3 - "$@" "$mutated" <<'EOF'
import sys
from pathlib import Path

source, old, new, _, target = sys.argv[1:]
text = Path(source).read_text(encoding="utf-8")
if text.count(old) != 1:
    sys.exit(f"{source}: expected one occurrence of {old!r}, got {text.count(old)}")
Path(target).write_text(text.replace(old, new), encoding="utf-8")
EOF
	got="$(check_workflow_audits "$mutated")"
	if [[ "$got" != "$4" ]]; then
		printf '%s: expected "%s", got "%s"\n' "$1" "$4" "$got" >&2
		exit 1
	fi
}

for name in tiny-litert-sidecar-image tiny-trainer-images; do
	workflow="$suite_root/$name.yml"
	python3 -B "$repo_root/scripts/ci/composite_expand.py" "$repo_root/.github/workflows/$name.yml" >"$workflow"
	# shellcheck disable=SC2016 # The workflow expression stays literal.
	contracts_scope='' publish_scope='ai/tiny/trainers/${{ matrix.trainer }}'
	if [[ "$name" == tiny-litert-sidecar-image ]]; then
		contracts_scope=" ${sidecar_lock%/requirements.lock}"
		publish_scope="${contracts_scope# }"
	fi
	contracts_audit="$contracts_audit_head$contracts_scope"$'\n\n'
	publish_audit="$publish_audit_head$publish_scope"$'\n'"$publish_audit_run"$'\n\n'
	refusal="$(check_workflow_audits "$workflow")"
	if [[ -n "$refusal" ]]; then
		printf '%s: %s\n' "$workflow" "$refusal" >&2
		exit 1
	fi
	refusal='publish must run the exact audit step directly before the push'
	step="${publish_audit%$'\n'}"
	assert_workflow_refused "$workflow" "$publish_audit" '' "$refusal"
	assert_workflow_refused "$workflow" "$publish_audit$publish_build" "$publish_build$publish_audit" "$refusal"
	assert_workflow_refused "$workflow" "$step" "$step"$'        continue-on-error: true\n' "$refusal"
	assert_workflow_refused "$workflow" "$publish_audit" \
		"$publish_audit"$'      # A comment.\n        continue-on-error: true\n' "$refusal"
	assert_workflow_refused "$workflow" "$publish_audit" "${publish_audit/"$publish_if"/}" "$refusal"
	assert_workflow_refused "$workflow" "$publish_audit" "${publish_audit/"$publish_scope"/ai\/tiny\/other}" "$refusal"
	assert_workflow_refused "$workflow" "$publish_audit" \
		$'      - uses: docker/build-push-action@v0\n\n'"$publish_audit" 'publish must not push before the audit'
	step="${contracts_audit%$'\n'}"
	refusal='contracts must run the exact audit step'
	assert_workflow_refused "$workflow" "$contracts_audit" '' "$refusal"
	assert_workflow_refused "$workflow" "$step" "$step"$'        continue-on-error: true\n' "$refusal"
	assert_workflow_refused "$workflow" "$contracts_audit" \
		"$contracts_audit"$'      # A comment.\n        continue-on-error: true\n' "$refusal"
	assert_workflow_refused "$workflow" "$contracts_audit" "${contracts_audit/"$contracts_if"/}" "$refusal"
	assert_workflow_refused "$workflow" "$contracts_audit" "$contracts_audit_head"$' ai/tiny/other\n\n' "$refusal"
	assert_workflow_refused "$workflow" $'\n  contracts:\n' $'\n  contracts:\n    if: false\n' \
		'contracts must not be conditional'
	for job in contracts publish; do
		assert_workflow_refused "$workflow" $'\n  '"$job"$':\n' \
			$'\n  '"$job"$':\n    continue-on-error: true\n' 'contracts and publish must not ignore failures'
	done
	assert_workflow_refused "$workflow" 'needs: [contracts, publish-policy]' 'needs: [publish-policy]' \
		'publish must need contracts'
done

printf 'tiny trainer locks policy tests passed\n'
