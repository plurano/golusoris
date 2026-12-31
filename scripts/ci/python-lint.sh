#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

readonly max_python_files=4096

# collect_files appends the Python files in CI scope to files; a scope failure is an error, not an empty list.
collect_files() {
	local root="$1"
	local listing
	listing="$(python3 "$root/scripts/ci/ci_scope.py" --root "$root" files '*.py')" || return 1
	append_source_files Ruff "$root" "$max_python_files" <<<"$listing"
}

check_noqa_explanations() {
	local root="$1"
	shift
	local path line
	local line_number
	local explained_noqa='#[[:space:]]*noqa:[[:space:]]*[A-Z][A-Z0-9]*(,[[:space:]]*[A-Z][A-Z0-9]*)*[[:space:]]+-[[:space:]]+[^[:space:]]'
	for path in "$@"; do
		line_number=0
		while IFS= read -r line || [[ -n "$line" ]]; do
			((line_number += 1))
			if [[ "$line" == *'# ruff: noqa'* ]]; then
				printf 'Ruff file-level noqa is forbidden; use a scoped explained suppression: %s:%d\n' \
					"$path" "$line_number" >&2
				return 1
			fi
			if [[ "$line" == *'# noqa'* ]] &&
				[[ ! "$line" =~ $explained_noqa ]]; then
				printf 'Ruff noqa needs specific codes and an inline WHY: %s:%d\n' \
					"$path" "$line_number" >&2
				return 1
			fi
		done <"$root/$path"
	done
}

# main runs the pinned Ruff image on the selected files and checks that each noqa has a reason.
main() {
	local script_root
	script_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
	# shellcheck source=scripts/ci/lib/lint-tools.sh
	. "$script_root/scripts/ci/lib/lint-tools.sh"
	local root
	root="$(resolve_root "$script_root" "$@")"
	readonly root
	git -C "$root" rev-parse --is-inside-work-tree >/dev/null

	# shellcheck source=/dev/null
	. "$root/tools/tool-versions.env"
	local docker_bin="${DOCKER_BIN:-}"
	if [[ -z "$docker_bin" ]] && command -v docker >/dev/null; then
		docker_bin="$(command -v docker)"
	fi
	if [[ -z "$docker_bin" || ! -x "$docker_bin" ]]; then
		printf 'Docker is required for digest-pinned Ruff %s\n' "$RUFF_VERSION" >&2
		return 1
	fi

	# --config makes ruff.toml the only rule source; Ruff then ignores nested config files.
	# Checked before the scoped no-files exit so no run passes without it.
	if [[ ! -f "$root/ruff.toml" || -L "$root/ruff.toml" ]]; then
		printf 'Ruff rule source missing: ruff.toml must be a regular file at the root\n' >&2
		return 1
	fi
	local -a files=()
	collect_files "$root"
	if (( ${#files[@]} == 0 )); then
		if [[ -n "${CI_SCOPE_BASE:-}" ]]; then
			printf 'ci-scope: no Python files changed; skipping ruff\n'
			return 0
		fi
		printf 'Ruff selected no repository Python files\n' >&2
		return 1
	fi
	check_noqa_explanations "$root" "${files[@]}"

	local image="ghcr.io/astral-sh/ruff:${RUFF_VERSION}@${RUFF_IMAGE_DIGEST}"
	run_unprivileged_container "$docker_bin" 32m \
		--network none --read-only --cap-drop ALL \
		-v "$root:/repo:ro" \
		-w /repo \
		"$image" check \
		--config ruff.toml \
		--no-cache \
		--output-format concise \
		-- "${files[@]}"
	printf 'Ruff: %d repository Python files passed\n' "${#files[@]}"
}

main "$@"
