#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
scan_root="$repo_root"
if [[ "${1:-}" == --root ]]; then
	if [[ $# -ne 2 ]]; then
		printf 'usage: %s [--root PATH]\n' "$0" >&2
		exit 2
	fi
	scan_root="$(cd "$2" && pwd)"
elif [[ $# -ne 0 ]]; then
	printf 'usage: %s [--root PATH]\n' "$0" >&2
	exit 2
fi
readonly repo_root scan_root

# shellcheck source=/dev/null
. "$repo_root/tools/tool-versions.env"

if [[ ! -f "$scan_root/REUSE.toml" || ! -d "$scan_root/LICENSES" ]]; then
	printf 'REUSE lint requires REUSE.toml and LICENSES/: %s\n' "$scan_root" >&2
	exit 1
fi

docker_bin="${DOCKER_BIN:-}"
if [[ -z "$docker_bin" ]] && command -v docker >/dev/null; then
	docker_bin="$(command -v docker)"
fi
if [[ -z "$docker_bin" || ! -x "$docker_bin" ]]; then
	printf 'Docker is required for the digest-pinned REUSE lint\n' >&2
	exit 1
fi

mount_root="$scan_root"
# A linked worktree's .git file points outside the container mount, so the tool cannot read the ignore rules there.
if [[ -f "$scan_root/.git" ]]; then
	if ! git -C "$scan_root" rev-parse --is-inside-work-tree >/dev/null; then
		printf 'REUSE lint failed to read the Git worktree %s\n' "$scan_root" >&2
		exit 1
	fi
	stage="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-reuse.XXXXXX")"
	trap 'rm -rf "$stage"' EXIT
	mount_root="$stage/data"
	mkdir "$mount_root"

	if ! git -C "$scan_root" ls-files -z --deduplicate --cached --others --exclude-standard |
		while IFS= read -r -d '' path; do
			# TMPDIR can be inside the worktree, making the list itself untracked.
			if [[ "$scan_root/${path%/*}" -ef "$stage" ]]; then
				continue
			fi
			if [[ -L "$scan_root/$path" || -f "$scan_root/$path" ]]; then
				printf '%s\0' "$path" || exit 1
			fi
		done >"$stage/files"; then
		printf 'REUSE lint failed to list files in %s\n' "$scan_root" >&2
		exit 1
	fi
	if [[ ! -s "$stage/files" ]]; then
		printf 'REUSE lint has no files to scan in %s\n' "$scan_root" >&2
		exit 1
	fi
	if ! tar -cf - -C "$scan_root" --no-recursion --null -T "$stage/files" |
		tar -xf - -C "$mount_root"; then
		printf 'REUSE lint failed to copy files from %s\n' "$scan_root" >&2
		exit 1
	fi
fi

# --mount fails when the engine cannot see the folder; -v would mount an empty one, which lints clean.
image="fsfe/reuse:${REUSE_VERSION}@${REUSE_IMAGE_DIGEST}"
"$docker_bin" run --rm \
	--network none \
	--read-only \
	--cap-drop ALL \
	--security-opt no-new-privileges \
	-u "$(id -u):$(id -g)" \
	--tmpfs /tmp:rw,noexec,nosuid,size=32m \
	--mount "type=bind,src=$mount_root,dst=/data,readonly" \
	-w /data \
	"$image" lint
