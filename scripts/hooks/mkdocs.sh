#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# pre-push: run the strict MkDocs build on every pushed commit whose mkdocs.yml or docs/ differs from origin/main.
# Reads Git's ref lines on stdin: lefthook's {push_files} leaves out renamed and deleted pages.

set -euo pipefail

readonly max_refs=4096
export_root=""

# shellcheck source=scripts/hooks/lib.sh
. "$(dirname "$0")/lib.sh"

# remove_export deletes the exported copy of the pushed documentation.
remove_export() {
	if [[ -n "$export_root" ]]; then
		rm -rf "$export_root"
	fi
}

# docs_changed reports whether mkdocs.yml or docs/ differs between origin/main's merge base and the commit.
docs_changed() {
	local oid="$1" base diff_status=0
	base="$(git merge-base origin/main "$oid" </dev/null)" || fail "git merge-base failed for $oid"
	git diff --quiet "$base" "$oid" -- mkdocs.yml docs </dev/null || diff_status=$?
	if ((diff_status > 1)); then
		fail "git diff failed with exit code $diff_status for $oid"
	fi
	((diff_status == 1))
}

# pushed_docs_commits prints the pushed commits from stdin that change the documentation.
pushed_docs_commits() {
	local line oid ref_count=0
	local -a fields=()
	while IFS= read -r line || [[ -n "$line" ]]; do
		((ref_count += 1))
		if ((ref_count > max_refs)); then
			fail "pre-push ref count exceeds $max_refs"
		fi
		IFS=$' \t' read -r -a fields <<<"${line%$'\r'}"
		if ((${#fields[@]} != 4)); then
			fail "malformed pre-push line (expected 4 fields, got ${#fields[@]})"
		fi
		oid="${fields[1]}"
		if [[ ! "$oid" =~ ^([0-9a-fA-F]{40}|[0-9a-fA-F]{64})$ ]]; then
			fail "invalid local oid: $oid"
		fi
		if [[ ! "$oid" =~ ^0+$ ]] && docs_changed "$oid"; then
			printf '%s\n' "$oid"
		fi
	done
}

# build_commit runs the strict MkDocs build on the documentation stored in one commit.
build_commit() {
	local oid="$1" build_script="$2" tree="$export_root/$1"
	mkdir -p "$tree"
	git archive --format=tar "$oid" -- mkdocs.yml docs </dev/null | tar -xf - -C "$tree" ||
		fail "cannot export mkdocs.yml and docs/ from $oid"
	bash "$build_script" --root "$tree" </dev/null || fail "strict MkDocs build failed for $oid"
}

# main selects the pushed commits that change the documentation and builds each one once.
main() {
	if (($# != 0)); then
		fail "usage: ${0##*/} < pre-push ref lines"
	fi
	local script_dir commits oid
	script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)" || fail "cannot resolve script directory"
	if ! git rev-parse --verify --quiet origin/main >/dev/null; then
		skip "origin/main not found; hosted MkDocs job stays authoritative"
	fi
	commits="$(pushed_docs_commits)" || exit 1
	if [[ -z "$commits" ]]; then
		skip "no pushed commit changes the docs"
	fi
	if ! docker_available; then
		skip "docker is not available; hosted MkDocs job stays authoritative"
	fi
	if [[ -n "${DOCKER_BIN:-}" ]]; then
		# mkdocs-build.sh needs a path, docker_available also accepts a bare name.
		DOCKER_BIN="$(command -v "$DOCKER_BIN")" || fail "cannot resolve DOCKER_BIN"
		export DOCKER_BIN
	fi
	trap remove_export EXIT
	export_root="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-mkdocs-push.XXXXXX")" || fail "cannot create a temporary directory"
	while IFS= read -r oid; do
		build_commit "$oid" "$script_dir/../ci/mkdocs-build.sh"
	done < <(sort -u <<<"$commits")
}

main "$@"
