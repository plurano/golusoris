#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# The runner takes no more suites than this.
readonly max_suites=64

# main runs the Python policy suites when a push touches Python policy files.
main() {
	if [[ "${1:-}" != --pushed ]]; then
		printf 'usage: %s --pushed [PATH...]\n' "${0##*/}" >&2
		return 2
	fi
	shift
	if (( $# > 4096 )); then
		printf 'python-tests: pushed path count exceeds 4096\n' >&2
		return 2
	fi
	local path root selected=0
	local -a suites=()
	root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" || return $?
	for path in "$@"; do
		path="${path//\\//}"
		case "$path" in
			scripts/ci/*.py | .config/lefthook/scripts/*.py)
				if ! git -C "$root" diff --quiet HEAD -- "$path"; then
					printf 'python-tests: %s has uncommitted changes; commit them before pushing\n' "$path" >&2
					return 1
				fi
				# The symlink replay and imports read the worktree, so a file the push deletes must be gone there too.
				if ! git -C "$root" cat-file -e "HEAD:$path" 2>/dev/null && [[ -e "$root/$path" || -L "$root/$path" ]]; then
					printf 'python-tests: %s is deleted in the pushed commit but still in the worktree; remove or commit it\n' "$path" >&2
					return 1
				fi
				selected=1
				;;
		esac
		case "$path" in
			scripts/ci/*_test.py | .config/lefthook/scripts/test_*.py)
				# A deleted suite cannot run; the full run still covers what it left behind.
				if [[ -f "$root/$path" ]]; then suites+=(--suite "$path"); fi
				;;
		esac
	done
	if (( ${#suites[@]} > 2 * max_suites )); then
		printf 'python-tests: more than %d changed suites; split the change into smaller pull requests\n' "$max_suites" >&2
		return 2
	fi
	if (( selected )); then
		env -u CI_SCOPE_BASE bash "$root/scripts/ci/python-tests.sh" --root "$root" ${suites[@]+"${suites[@]}"} || return $?
		env -u CI_SCOPE_BASE bash "$root/scripts/ci/python-symlink-tmpdir.sh" --root "$root" || return $?
		return 0
	fi
	printf 'python-tests: no Python policy files pushed, skipping\n'
}

main "$@"
