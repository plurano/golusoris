# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
#
# Pinned-schema Git fetch helpers for scripts/ci/*.sh (sourced, never executed; callers set strict mode).
# shellcheck shell=bash

# Bounds SCHEMA_FETCH_DELAY_SECONDS to 0..60 so invalid delay configuration fails before network I/O.
_schema_fetch_delay() {
	local raw="${SCHEMA_FETCH_DELAY_SECONDS-10}"
	if [[ ! "$raw" =~ ^[0-9]{1,2}$ ]] || ((10#$raw > 60)); then
		printf 'SCHEMA_FETCH_DELAY_SECONDS must be an integer between 0 and 60; got %s\n' \
			"$raw" >&2
		return 2
	fi
	printf '%d\n' "$((10#$raw))"
}

# Wipes destination before fetch+checkout because filter=tree:0 loads blobs lazily during checkout; no background maintenance may outlive the caller's cleanup.
_fetch_pinned_tree_once() {
	local url="$1"
	local commit="$2"
	local destination="$3"
	shift 3
	rm -rf -- "$destination" &&
		mkdir -p -- "$destination" &&
		git -C "$destination" init -q --template= &&
		git -C "$destination" config http.lowSpeedLimit 1000 &&
		git -C "$destination" config http.lowSpeedTime 60 &&
		git -C "$destination" config maintenance.auto false &&
		git -C "$destination" sparse-checkout set --no-cone -- "$@" &&
		GIT_TERMINAL_PROMPT=0 git -C "$destination" \
			fetch -q --depth=1 --filter=tree:0 --no-tags -- "$url" "$commit" &&
		GIT_TERMINAL_PROMPT=0 git -C "$destination" \
			checkout -q --detach FETCH_HEAD
}

# Retries transient Git partial fetches with doubling backoff and enforces an exact commit HEAD.
fetch_pinned_tree() {
	local url="$1"
	local commit="$2"
	local destination="$3"
	shift 3
	local delay
	delay="$(_schema_fetch_delay)" || return $?
	local max_attempts=4
	local attempt status=0 output=""
	for ((attempt = 1; attempt <= max_attempts; attempt++)); do
		status=0
		output="$(_fetch_pinned_tree_once "$url" "$commit" "$destination" "$@" 2>&1)" || status=$?
		if ((status == 0)); then
			break
		fi
		if ((attempt == max_attempts)); then
			printf '%s\n' "$output" >&2
			return "$status"
		fi
		printf '::warning::schema fetch attempt %d/%d for %s at %s failed (exit %d); retrying in %ds\n' \
			"$attempt" "$max_attempts" "$url" "$commit" "$status" "$delay" >&2
		if ((delay > 0)); then
			sleep "$delay"
		fi
		delay=$((delay * 2))
	done
	local actual_head
	actual_head="$(git -C "$destination" rev-parse HEAD)"
	if [[ "$actual_head" != "$commit" ]]; then
		printf 'schema checkout HEAD is %s, want %s\n' "$actual_head" "$commit" >&2
		return 1
	fi
}
