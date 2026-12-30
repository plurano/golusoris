# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
#
# Shared copy deduplicates expect_failure across suites (one implementation); sourced so callers own strict mode.
# shellcheck shell=bash

# Suite root with EXIT cleanup so a failing suite leaves no temp dirs.
policy_suite_init() {
	local name="$1"
	suite_root="$(mktemp -d "${TMPDIR:-/tmp}/$name.XXXXXX")"
	readonly suite_root
	trap 'find "$suite_root" -depth -delete' EXIT
}

# Output discarded because only the status matters.
expect_failure() {
	local status=0
	"$@" >/dev/null 2>&1 || status=$?
	if (( status == 0 )); then
		printf 'expected failure: %s\n' "$*" >&2
		return 1
	fi
}

# Captured output stays hidden until non-zero exit so passing checks stay quiet without losing diagnostics.
expect_success() {
	local output="" status=0
	output="$("$@" 2>&1)" || status=$?
	if (( status != 0 )); then
		printf 'expected success, got exit %d: %s\n' "$status" "$*" >&2
		if [[ -n "$output" ]]; then
			printf '%s\n' "$output" >&2
		fi
		return 1
	fi
}

# Callers with extra output checks read it without re-running the command.
policy_failure_output=""

# Pattern check so a suite fails for the intended reason, not any error.
expect_failure_matching() {
	local pattern="$1"
	shift
	local status=0
	policy_failure_output="$("$@" 2>&1)" || status=$?
	if (( status == 0 )); then
		printf 'expected failure: %s\n' "$*" >&2
		return 1
	fi
	if [[ "$policy_failure_output" != *"$pattern"* ]]; then
		printf 'missing failure %q in: %s\n' "$pattern" "$policy_failure_output" >&2
		return 1
	fi
}

# Combined output would let stdout mask an unrelated failure on stderr.
expect_failure_msg() {
	if [[ -z "${1:-}" ]]; then
		printf 'expected a failure message\n' >&2
		return 1
	fi
	if [[ -z "${2:-}" ]]; then
		printf 'expected a command\n' >&2
		return 1
	fi
	local want="$1"
	shift
	local err status=0
	err="$("$@" 2>&1 >/dev/null)" || status=$?
	((status != 0)) || {
		printf 'expected failure: %s (%s)\n' "$*" "$want" >&2
		return 1
	}
	grep -Fq -- "$want" <<<"$err" || {
		printf 'wrong failure for %s: %s\n' "$*" "$err" >&2
		return 1
	}
}

# Literal string check so required publication controls and flags cannot be omitted.
require_literal() {
	local path="${1:?expected a file}" literal
	shift
	if (($# == 0)); then
		printf 'expected a literal\n' >&2
		return 1
	fi
	for literal in "$@"; do
		if [[ -z "$literal" ]]; then
			printf 'expected a literal\n' >&2
			return 1
		fi
		if ! grep -Fq -- "$literal" "$path"; then
			printf '%s lacks required publication control: %s\n' "$path" "$literal" >&2
			return 1
		fi
	done
}

# Stop at any following step, including an unnamed run or uses entry.
policy_step_block() {
	awk -v marker="      - name: $2" '
		$0 == marker { active = 1; next }
		active && /^      -[[:space:]]/ { exit }
		active { print }
	' "$1"
}

# Unconditional step guard so validation and signing cannot be skipped on new or resumed runs.
require_unconditional_step() {
	local path="$1"
	local step="$2"
	local block
	block="$(policy_step_block "$path" "$step")" || return 1
	if [[ -z "$block" ]] || grep -Eq '^        (if|continue-on-error)[[:space:]]*:' <<<"$block"; then
		printf '%s must run %s on new and resumed publication\n' "$path" "$step" >&2
		return 1
	fi
}
