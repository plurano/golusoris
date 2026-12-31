#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

# Print the folder's absolute path. The script exits 3 if it cannot enter the folder or the path contains a line break.
absolute_dir() {
	# A relative path must bypass CDPATH and the special meaning of cd -.
	local dir="$1"
	if [[ -n "$dir" && "$dir" != /* ]]; then
		dir="./$dir"
	fi
	cd -- "$dir" || return 3
	# Check before command substitution can strip a trailing newline from the path.
	if [[ "$PWD" == *$'\n'* || "$PWD" == *$'\r'* ]]; then
		printf 'REUSE lint cannot mount a path containing a line break\n' >&2
		return 3
	fi
	pwd
}

# Succeed if a folder above the path is a symlink: Git still lists the old names below it.
below_symlink() {
	local dir="$1"
	while [[ "$dir" == */* ]]; do
		dir="${dir%/*}"
		if [[ -L "$scan_root/$dir" ]]; then
			return 0
		fi
	done
	return 1
}

script_dir="$(dirname "${BASH_SOURCE[0]}")" || exit 3
repo_root="$(absolute_dir "$script_dir/../..")" || exit 3
scan_root="$repo_root"
if [[ "${1:-}" == --root ]]; then
	if [[ $# -ne 2 || -z "$2" ]]; then
		printf 'usage: %s [--root PATH]\n' "$0" >&2
		exit 2
	fi
	scan_root="$(absolute_dir "$2")" || exit 3
elif [[ $# -ne 0 ]]; then
	printf 'usage: %s [--root PATH]\n' "$0" >&2
	exit 2
fi
readonly repo_root scan_root

# A broken file can end this shell with another code before the guard of the dot command runs, so try each in a child first.
lint_tools="$repo_root/scripts/ci/lib/lint-tools.sh"
versions="$repo_root/tools/tool-versions.env"
for sourced in "$lint_tools" "$versions"; do
	if ! "$BASH" -euo pipefail -- "$sourced" >/dev/null; then
		printf 'REUSE lint cannot load %s\n' "$sourced" >&2
		exit 3
	fi
done
# shellcheck source=scripts/ci/lib/lint-tools.sh
. "$lint_tools" || exit 3
# shellcheck source=/dev/null
. "$versions" || exit 3
if [[ -z "${REUSE_VERSION:-}" || -z "${REUSE_IMAGE_DIGEST:-}" ]]; then
	printf 'REUSE lint requires an image version and digest\n' >&2
	exit 3
fi

if [[ ! -f "$scan_root/REUSE.toml" || ! -d "$scan_root/LICENSES" ]]; then
	printf 'REUSE lint requires REUSE.toml and LICENSES/: %s\n' "$scan_root" >&2
	exit 3
fi

if ! docker_bin="${DOCKER_BIN:-$(command -v docker)}" || [[ ! -f "$docker_bin" || ! -x "$docker_bin" ]]; then
	printf 'Docker is required for the digest-pinned REUSE lint\n' >&2
	exit 3
fi

mount_root="$scan_root"
# A linked worktree's .git file points outside the container mount, so the tool cannot read the ignore rules there.
if [[ -f "$scan_root/.git" ]]; then
	if ! git -C "$scan_root" rev-parse --is-inside-work-tree >/dev/null; then
		printf 'REUSE lint failed to read the Git worktree %s\n' "$scan_root" >&2
		exit 3
	fi
	tmp_root="$(absolute_dir "${TMPDIR:-/tmp}")" || exit 3
	stage="$(mktemp -d "${tmp_root%/}/golusoris-reuse.XXXXXX")" || exit 3
	trap 'rm -rf "$stage"' EXIT
	mount_root="$stage/data"
	mkdir "$mount_root" || exit 3

	if ! git -C "$scan_root" ls-files -z --deduplicate --cached --others --exclude-standard |
		while IFS= read -r -d '' path; do
			# TMPDIR can be inside the worktree, making the list itself untracked.
			if [[ "$scan_root/${path%/*}" -ef "$stage" ]] || below_symlink "$path"; then
				continue
			fi
			if [[ -L "$scan_root/$path" || -f "$scan_root/$path" ]]; then
				printf '%s\0' "$path" || exit 3
			elif [[ -d "$scan_root/$path" ]]; then
				entry="$(git -C "$scan_root" --literal-pathspecs ls-files --stage -- "$path")" || exit 3
				if [[ "$path" == */ || "$entry" == 160000\ * ]]; then
					printf 'REUSE lint skipped directory: %q\n' "${path%/}" >&2
				else
					printf 'REUSE lint found a directory in place of a tracked file: %q\n' "$path" >&2
				fi
			fi
		done >"$stage/files"; then
		printf 'REUSE lint failed to list files in %s\n' "$scan_root" >&2
		exit 3
	fi
	if [[ ! -s "$stage/files" ]]; then
		printf 'REUSE lint has no files to scan in %s\n' "$scan_root" >&2
		exit 3
	fi
	if ! tar -cf - -C "$scan_root" --no-recursion --null -T "$stage/files" |
		tar -xf - -C "$mount_root"; then
		printf 'REUSE lint failed to copy files from %s\n' "$scan_root" >&2
		exit 3
	fi
fi

# The engine parses --mount as CSV, so the quotes must enclose the entire field.
source_field="src=$mount_root"
if [[ "$mount_root" == *,* || "$mount_root" == *'"'* ]]; then
	quote='"'
	double_quote='""'
	source_field="\"${source_field//$quote/$double_quote}\""
fi

# The shared function's command substitutions would hide a failing id.
{ id -u && id -g; } >/dev/null || exit 3
image="fsfe/reuse:${REUSE_VERSION}@${REUSE_IMAGE_DIGEST}"
# --mount fails when the engine cannot see the folder; -v would mount an empty one, which lints clean.
run_unprivileged_container "$docker_bin" 32m \
	--network none --read-only --cap-drop ALL \
	--mount "type=bind,$source_field,dst=/data,readonly" \
	-w /data \
	"$image" lint
