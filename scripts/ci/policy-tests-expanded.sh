#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Runs `make ci-policy-test` on a copy of the repository in which every workflow
# alias is written out. A policy test that reads a workflow line by line cannot
# see what an alias stands for; on the copy it reads the same text GitHub runs.
# `steps: *name`, a whole step list, stays: its steps stand once, at the anchor.
# Usage: policy-tests-expanded.sh [REPOSITORY]
set -euo pipefail

# A git hook exports GIT_DIR; inherited, it points the copy at the real repository.
names="$(git rev-parse --local-env-vars)"
# shellcheck disable=SC2086 # One variable name per line.
unset $names

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${1:-$script_dir/../..}" && pwd)"
# Behind a linked folder, the replacement below would change files outside the copy.
for folder in .github .github/workflows; do
	if [[ -L "$root/$folder" ]]; then
		printf 'policy-tests-expanded: %s is a link; a real folder is needed\n' "$folder" >&2
		exit 1
	fi
done
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
copy="$work/repository"

# The working tree as it is: tracked files plus new ones that are not ignored.
# A tracked file deleted without staging is still listed; it has nothing to copy.
git -C "$root" ls-files -z --cached --others --exclude-standard |
	while IFS= read -r -d '' file; do
		if [[ -e "$root/$file" || -L "$root/$file" ]]; then printf '%s\0' "$file"; fi
	done >"$work/files"
mkdir "$copy"
tar -C "$root" --null -T "$work/files" -cf "$work/files.tar"
tar -C "$copy" -xf "$work/files.tar"

changed=0
for workflow in "$copy"/.github/workflows/*.y*ml; do
	python3 -B "$script_dir/workflow_aliases.py" "$workflow" >"$work/expanded"
	if ! cmp -s "$workflow" "$work/expanded"; then
		# A link workflow points outside the copy; cp would write through it.
		rm "$workflow"
		cp "$work/expanded" "$workflow"
		changed=$((changed + 1))
	fi
done
if [[ "$changed" -eq 0 ]]; then
	printf 'policy-tests-expanded: no workflow has an alias, nothing to run again\n'
	exit 0
fi

# Some policy tests list the files git tracks.
git -C "$copy" init -q
git -C "$copy" add -A
printf 'policy-tests-expanded: %d workflows with aliases written out\n' "$changed"
WORKFLOWS_EXPANDED=1 make -C "$copy" ci-policy-test
