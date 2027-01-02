#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# pre-push: run one hook script with --pushed and every changed path, because lefthook's {push_files} drops deleted and renamed ones.
# Reads Git's ref lines on stdin; without any, as in a run by hand, HEAD counts as pushed.

set -euo pipefail

readonly max_refs=4096
readonly max_paths=4096

# shellcheck source=scripts/hooks/lib.sh
. "$(dirname "$0")/lib.sh"

# The hooks read the worktree, so a changed commit other than HEAD would pass unread.
check_ref_line() {
	local hook="$1" head="$2" line="$3" commit base diff_status=0
	local -a fields=()
	IFS=$' \t' read -r -a fields <<<"$line"
	((${#fields[@]} == 4)) || fail "$hook: malformed pre-push line (expected 4 fields, got ${#fields[@]})"
	[[ ! "${fields[1]}" =~ ^0+$ ]] || return 0
	commit="$(git rev-parse --verify --quiet "${fields[1]}^{commit}" </dev/null)" ||
		fail "$hook: ${fields[0]} names no commit: ${fields[1]}"
	[[ "$commit" != "$head" ]] || { head_pushed=1 && return 0; }
	base="$(git merge-base "$commit" refs/remotes/origin/main </dev/null)" ||
		fail "$hook: ${fields[0]} has no merge base with origin/main"
	git diff --quiet "$base" "$commit" </dev/null || diff_status=$?
	((diff_status <= 1)) || fail "$hook: git diff failed for ${fields[0]}"
	((diff_status == 0)) || fail "$hook: ${fields[0]} is not the checked-out commit; push it from a worktree that has it checked out"
}

# A terminal never ends the list, so a run by hand does not wait for one.
read_refs() {
	local line head ref_count=0
	[[ ! -t 0 ]] || return 0
	head="$(git rev-parse --verify HEAD </dev/null)" || fail "$1: cannot resolve HEAD"
	while IFS= read -r line || [[ -n "$line" ]]; do
		((ref_count += 1))
		((ref_count <= max_refs)) || fail "$1: pre-push ref count exceeds $max_refs"
		check_ref_line "$1" "$head" "$line"
	done
	((ref_count == 0 || head_pushed)) || skip "$1: no pushed ref changes anything against origin/main"
}

# main hands the hook every path that HEAD changes against origin/main, or skips or fails with the reason.
main() {
	local dir hook base path complete='' head_pushed=0
	local -a paths=()
	(($# == 1)) || fail "usage: ${0##*/} HOOK"
	dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)" || fail "cannot resolve script directory"
	hook="$dir/$1.sh"
	[[ "$1" != */* && -f "$hook" ]] || fail "no hook script scripts/hooks/$1.sh"
	base="$(git merge-base HEAD refs/remotes/origin/main 2>/dev/null)" ||
		skip "$1: no merge base with origin/main; hosted checks stay authoritative"
	read_refs "$1"
	# No path is empty, so an empty entry marks the end of a complete list.
	while IFS= read -r -d '' path; do
		[[ -n "$path" ]] || { complete=1 && break; }
		((${#paths[@]} < max_paths)) ||
			fail "$1: more than $max_paths changed paths against origin/main; split the change into smaller pull requests"
		paths+=("$path")
	done < <(git diff -z --name-only --no-renames "$base" HEAD && printf '\0')
	[[ -n "$complete" ]] || fail "$1: git diff failed"
	((${#paths[@]} > 0)) || skip "$1: HEAD changes nothing against origin/main"
	exec bash "$hook" --pushed ${paths[@]+"${paths[@]}"} </dev/null
}

main "$@"
