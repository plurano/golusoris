# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2
#
# Sourced lint-wrapper helpers; callers set strict mode.
# shellcheck shell=bash

# locate_tool prints the override path, else the PATH match; it prints nothing when the tool is absent.
locate_tool() {
	local override="$1"
	local name="$2"
	local found
	if [[ -n "$override" ]]; then
		printf '%s\n' "$override"
	elif found="$(command -v "$name")"; then
		printf '%s\n' "$found"
	fi
}

# Version validation keeps actionlint diagnostics consistent between callers.
check_actionlint() {
	local actionlint_bin="$1"
	if [[ -z "$actionlint_bin" || ! -x "$actionlint_bin" ]]; then
		printf 'actionlint %s is required; executable is unavailable\n' \
			"$ACTIONLINT_VERSION" >&2
		return 1
	fi
	local actual_actionlint_version
	actual_actionlint_version="$("$actionlint_bin" -version | awk 'NR == 1 { print $1; exit }')" || return
	if [[ "$actual_actionlint_version" != "$ACTIONLINT_VERSION" ]]; then
		printf 'actionlint version is %s, want %s\n' \
			"${actual_actionlint_version:-unknown}" "$ACTIONLINT_VERSION" >&2
		return 1
	fi
}

# Version validation keeps the actionlint ShellCheck dependency pinned.
check_shellcheck() {
	local shellcheck_bin="$1"
	if [[ -z "$shellcheck_bin" || ! -x "$shellcheck_bin" ]]; then
		printf 'ShellCheck %s is required by actionlint; executable is unavailable\n' \
			"$SHELLCHECK_VERSION" >&2
		return 1
	fi
	local actual_shellcheck_version
	actual_shellcheck_version="$("$shellcheck_bin" --version | awk '$1 == "version:" { print $2; exit }')" || return
	if [[ "$actual_shellcheck_version" != "$SHELLCHECK_VERSION" ]]; then
		printf 'actionlint ShellCheck version is %s, want %s\n' \
			"${actual_shellcheck_version:-unknown}" "$SHELLCHECK_VERSION" >&2
		return 1
	fi
}

# resolve_root prints default_root, or the directory named by "--root PATH"; a bad command line returns 2.
resolve_root() {
	local default_root="$1"
	shift
	if [[ $# -eq 0 ]]; then
		printf '%s\n' "$default_root"
		return
	fi
	if [[ $# -ne 2 || "$1" != --root ]]; then
		printf 'usage: %s [--root PATH]\n' "${0##*/}" >&2
		return 2
	fi
	(cd "$2" && pwd)
}

# require_actionlint fails closed unless root is a work tree with the actionlint configuration and
# both pinned tools exist; it loads the pins and sets actionlint_bin and shellcheck_bin.
require_actionlint() {
	local tree_root="$1"
	git -C "$tree_root" rev-parse --is-inside-work-tree >/dev/null || return
	if [[ ! -f "$tree_root/.github/actionlint.yaml" ]]; then
		printf 'missing actionlint configuration: %s\n' \
			"$tree_root/.github/actionlint.yaml" >&2
		return 1
	fi

	# Conditional callers suppress errexit, so check the pins in a strict shell before loading them here.
	local pin_file="$tree_root/tools/tool-versions.env"
	"$BASH" -euo pipefail -- "$pin_file" || return
	# shellcheck source=/dev/null
	. "$pin_file" || return
	actionlint_bin="$(locate_tool "${ACTIONLINT_BIN:-}" actionlint)"
	check_actionlint "$actionlint_bin" || return
	shellcheck_bin="$(locate_tool "${SHELLCHECK_BIN:-}" shellcheck)"
	check_shellcheck "$shellcheck_bin" || return
}

# append_source_files reads one path per line from stdin and appends each regular source below root
# to the caller's files array; symlinks and more than limit files fail.
append_source_files() {
	local label="$1"
	local tree_root="$2"
	local limit="$3"
	local path
	while IFS= read -r path; do
		[[ -z "$path" ]] && continue
		case "$path" in
			.config/hiss/testdata/* | vendor/* | third_party/*)
				continue
			;;
		esac
		[[ -f "$tree_root/$path" || -L "$tree_root/$path" ]] || continue
		if [[ -L "$tree_root/$path" ]]; then
			printf '%s refuses symlink input: %s\n' "$label" "$path" >&2
			return 1
		fi
		files+=("$path")
		if (( ${#files[@]} > limit )); then
			printf '%s file bound exceeded: %d > %d\n' \
				"$label" "${#files[@]}" "$limit" >&2
			return 1
		fi
	done
}

# run_unprivileged_container runs a throwaway container as the caller's uid with a bounded /tmp and
# no new privileges. Callers pass network, filesystem and capability isolation, mounts, image, command.
run_unprivileged_container() {
	local engine_bin="$1"
	local tmp_size="$2"
	shift 2
	"$engine_bin" run --rm \
		--security-opt no-new-privileges \
		-u "$(id -u):$(id -g)" \
		--tmpfs "/tmp:rw,noexec,nosuid,size=$tmp_size" \
		"$@"
}
