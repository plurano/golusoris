#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# pre-push: run the strict MkDocs build when pushed paths touch mkdocs.yml or docs/.
# lefthook leaves deleted files out of {push_files}: only the hosted job checks a push that just deletes pages.

set -euo pipefail

readonly max_paths=4096

# shellcheck source=scripts/hooks/lib.sh
. "$(dirname "$0")/lib.sh"

# has_docs_path reports whether any path argument equals mkdocs.yml or lies below docs/.
has_docs_path() {
	local arg normalized
	local path_count=0
	for arg in "$@"; do
		((path_count += 1))
		if (( path_count > max_paths )); then
			break
		fi
		# Windows Git passes backslash-separated paths in hook arguments.
		normalized="${arg//\\//}"
		case "$normalized" in
			mkdocs.yml | docs/*)
				return 0
				;;
		esac
	done
	return 1
}

# check_clean_docs fails when mkdocs.yml or docs/ differs from HEAD or holds untracked files.
check_clean_docs() {
	local root="$1"
	local diff_status=0
	git -C "$root" diff --quiet HEAD -- mkdocs.yml docs || diff_status=$?
	if (( diff_status == 1 )); then
		fail "docs/ or mkdocs.yml differs from HEAD; commit or stash changes before pushing"
	elif (( diff_status != 0 )); then
		fail "git diff HEAD failed with exit code $diff_status"
	fi
	local untracked=''
	untracked="$(git -C "$root" ls-files --others --exclude-standard -- docs mkdocs.yml)" ||
		fail "git ls-files failed"
	if [[ -n "$untracked" ]]; then
		local first_untracked="${untracked%%$'\n'*}"
		if [[ "$first_untracked" == mkdocs.yml ]]; then
			fail "mkdocs.yml is untracked (differs from HEAD)"
		fi
		fail "docs/ holds untracked file(s) not in HEAD: $first_untracked"
	fi
}

# main validates pushed paths and runs the strict MkDocs build when docs changed.
main() {
	if [[ "${1:-}" != "--pushed" ]]; then
		fail "usage: ${0##*/} --pushed [PATH...]"
	fi
	shift

	local root
	root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)" ||
		fail "cannot resolve repository root"

	if (( $# > max_paths )); then
		note "pushed path count exceeds $max_paths ($#); building docs anyway"
	else
		has_docs_path "$@" || skip "no changed docs files"
	fi

	check_clean_docs "$root"

	if ! docker_available; then
		skip "docker is not available; hosted MkDocs job stays authoritative"
	fi

	bash "$root/scripts/ci/mkdocs-build.sh" --root "$root"
}

main "$@"
