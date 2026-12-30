#!/usr/bin/env bash

# SPDX-FileCopyrightText: 2026 lusoris <lusoris@pm.me>
# SPDX-License-Identifier: EUPL-1.2

# Exit status: 0 clean scan, 2 usage error, 3 registry or source setup error,
# otherwise the status of the Semgrep scan itself (1 when it reports findings).
set -euo pipefail

readonly max_files=4096
readonly max_repo_files=200000
readonly rules_archive_name='.semgrep-registry-rules'
# Excluded HISS-20 fixtures are deliberate violations replayed by make hiss-fixtures.
readonly -a registry_excludes=(.config/hiss/testdata .config/hiss/semgrep/testdata)

raw_list=''
path_list=''
staging=''

# Remove the temporary path lists and staged rules on exit.
cleanup() {
	if [[ -n "$raw_list" ]]; then
		rm -f -- "$raw_list"
	fi
	if [[ -n "$path_list" ]]; then
		rm -f -- "$path_list"
	fi
	if [[ -n "$staging" ]]; then
		rm -rf -- "$staging"
	fi
}

trap cleanup EXIT

usage() {
	printf 'usage: %s [--files PATH...]\n' "${0##*/}" >&2
}

resolve_root() {
	(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
}

# Build the semgrep scan arguments: local rule config, error exit, and the excluded fixture trees.
build_scan_args() {
	scan_args=(--config . --error --metrics=off --quiet)
	local item idx=0
	for item in ${registry_excludes[@]+"${registry_excludes[@]}"}; do
		((idx += 1))
		if (( idx > 16 )); then
			break
		fi
		scan_args+=(--exclude "$item")
	done
}

# Write the NUL-separated tracked and untracked repository paths that still exist; exit 3 on listing errors.
write_repo_paths() {
	local root="$1"
	raw_list="$(mktemp "${TMPDIR:-/tmp}/golusoris-semgrep-ls.XXXXXX")" || return 3
	git -C "$root" ls-files -z --deduplicate --cached --others --exclude-standard >"$raw_list" || return 3
	local path='' count=0
	while IFS= read -r -d '' path; do
		((count += 1))
		if (( count > max_repo_files )); then
			printf 'semgrep-registry: more than %d repository files\n' "$max_repo_files" >&2
			return 3
		fi
		if [[ -e "$root/$path" || -L "$root/$path" ]]; then
			printf '%s\0' "$path"
		fi
	done <"$raw_list" >"$path_list"
	rm -f -- "$raw_list"
	raw_list=''
}

# Read the pinned rule list into rule_paths; exit 3 on blank, absolute, dotted, non-YAML or too many entries.
read_rule_paths() {
	local list="$1" path='' line=0 count=0 LC_ALL=C
	while IFS= read -r path || [[ -n "$path" ]]; do
		((line += 1))
		if (( line > max_repo_files )); then
			printf 'semgrep-registry: too many lines in %s (line %d)\n' "$list" "$line" >&2
			return 3
		fi
		[[ "$path" =~ ^[[:blank:]]*(#|$) ]] && continue
		if [[ ! "$path" =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*\.ya?ml$ || "/$path/" == */../* ]]; then
			printf 'semgrep-registry: invalid rule path on line %d: %s\n' "$line" "$path" >&2
			return 3
		fi
		if (( count >= max_files )); then
			printf 'semgrep-registry: more than %d rule paths (line %d: %s)\n' "$max_files" "$line" "$path" >&2
			return 3
		fi
		rule_paths+=("$path")
		((count += 1))
	done <"$list"
	if (( count == 0 )); then
		printf 'semgrep-registry: no rule paths in %s\n' "$list" >&2
		return 3
	fi
}

# Succeed when the cached checkout sits clean at the pinned commit; each Git read stops after limit seconds.
cache_matches() {
	local checkout="$1" commit="$2" limit="$3" head status
	[[ -d "$checkout/.git" && ! -L "$checkout" && ! -L "$checkout/.git" ]] || return 1
	head="$(run_bounded "$limit" git -C "$checkout" rev-parse HEAD 2>/dev/null)" &&
		[[ "$head" == "$commit" ]] || return 1
	status="$(run_bounded "$limit" git -C "$checkout" status --porcelain --untracked-files=all --ignored 2>/dev/null)" &&
		[[ -z "$status" ]]
}

# Stop a stalled Git command with TERM and cancel the watcher's sleep when Git exits first.
run_bounded() {
	local limit="$1" command_pid watcher_pid rc=0
	shift
	"$@" &
	command_pid=$!
	(
		# Before sleep starts, $! still names the command inherited from the parent.
		trap 'if [[ "$!" != "$command_pid" ]] && kill -0 "$!" 2>/dev/null; then kill "$!"; fi; exit 0' TERM
		sleep "$limit" &
		wait "$!" || exit
		kill -TERM "$command_pid"
	) >/dev/null 2>&1 &
	watcher_pid=$!
	wait "$command_pid" || rc=$?
	# The watcher has already exited when it stopped the command itself.
	if kill -0 "$watcher_pid" 2>/dev/null; then
		kill -TERM "$watcher_pid"
	fi
	if ! wait "$watcher_pid" && ((rc == 0)); then
		printf 'semgrep-registry: Git watchdog %d did not stop cleanly\n' "$watcher_pid" >&2
	fi
	return "$rc"
}

# Fetch exactly the pinned commit into an empty checkout, with a bounded network wait.
fetch_rules() {
	local checkout="$1" url="$2" commit="$3" fetch_limit="$4" head
	(
		cd "$checkout" &&
			git init -q --template= &&
			run_bounded "$fetch_limit" git -c http.lowSpeedLimit=1000 -c http.lowSpeedTime=60 \
				fetch -q --depth 1 -- "$url" "$commit" &&
			git checkout -q --detach "$commit"
	) && head="$(git -C "$checkout" rev-parse HEAD)" && [[ "$head" == "$commit" ]] || {
		printf 'semgrep-registry: could not fetch and check out rules commit %s\n' "$commit" >&2
		return 3
	}
}

# Reuse a matching cached checkout, or fetch the pin and move it into the cache.
publish_rules() {
	local cache="$1" checkout="$2" commit="$3" fetch_dir="$4" limit="$5"
	if [[ -e "$checkout" || -L "$checkout" ]]; then
		cache_matches "$checkout" "$commit" "$limit" && return 0
		if ! mv -- "$checkout" "$fetch_dir/stale" 2>/dev/null &&
			[[ -e "$checkout" || -L "$checkout" ]]; then
			cache_matches "$checkout" "$commit" "$limit"
			return $?
		fi
	fi
	# Moving to the parent keeps the commit directory whole if another fetch wins.
	mv -- "$fetch_dir/$commit" "$cache" 2>/dev/null || cache_matches "$checkout" "$commit" "$limit"
}

# Succeed when a listed path is a tracked regular file in the checkout, never a symlink.
is_regular_rule() {
	local checkout="$1" path="$2" entry
	[[ -f "$checkout/$path" && ! -L "$checkout/$path" ]] || return 1
	# Git can materialize symlinks as plain files on some filesystems.
	entry="$(git -C "$checkout" ls-files --stage --error-unmatch -- "$path" 2>/dev/null)" &&
		[[ "$entry" == '100644 '* || "$entry" == '100755 '* ]]
}

# Copy each listed rule under a directory named after its lower-case stem, so rule ids match the registry.
stage_rules() {
	local checkout="$1" dest="$2" path stem rule_dir LC_ALL=C
	mkdir -p -- "$dest" || return 3
	for path in ${rule_paths[@]+"${rule_paths[@]}"}; do
		if ! is_regular_rule "$checkout" "$path"; then
			printf 'semgrep-registry: rule path is missing or not a regular file: %s\n' "$path" >&2
			return 3
		fi
		# Semgrep uses the directory, without the filename, to prefix rule IDs.
		stem="${path%.*}"
		rule_dir="$(printf '%s' "$stem" | LC_ALL=C tr '[:upper:]' '[:lower:]')" || return 3
		rule_dir="$dest/$rule_dir"
		mkdir -p -- "$rule_dir" && cp -- "$checkout/$path" "$rule_dir/${path##*/}" || return 3
	done
}

# Stage the rules of the pinned commit into dest, outside the hook's Git environment.
prepare_rules() (
	local commit="$1" dest="$2" checkout fetch_dir
	local url="${SEMGREP_RULES_URL:-https://github.com/semgrep/semgrep-rules.git}"
	local cache="${SEMGREP_RULES_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/golusoris/semgrep-rules}"
	local fetch_limit="${SEMGREP_RULES_FETCH_TIMEOUT-120}"
	if [[ ! "$fetch_limit" =~ ^0*([1-9][0-9]{0,3})$ ]] || (( BASH_REMATCH[1] > 3600 )); then
		printf 'semgrep-registry: invalid SEMGREP_RULES_FETCH_TIMEOUT: %s\n' "$fetch_limit" >&2
		return 3
	fi
	fetch_limit="${BASH_REMATCH[1]}"
	# Hook Git state belongs to the source repository and must stay out of the cache.
	unset GIT_DIR GIT_WORK_TREE GIT_COMMON_DIR GIT_INDEX_FILE GIT_PREFIX GIT_IMPLICIT_WORK_TREE
	unset GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_GRAFT_FILE GIT_SHALLOW_FILE
	unset GIT_REPLACE_REF_BASE
	mkdir -p -- "$cache" || return 3
	cache="$(cd "$cache" && pwd -P)" || return 3
	checkout="$cache/$commit"
	if cache_matches "$checkout" "$commit" "$fetch_limit"; then
		stage_rules "$checkout" "$dest"
		return $?
	fi

	fetch_dir="$(mktemp -d "$cache/.fetch.XXXXXX")" || return 3
	trap 'rm -rf -- "$fetch_dir"' EXIT
	mkdir -- "$fetch_dir/$commit" || return 3
	fetch_rules "$fetch_dir/$commit" "$url" "$commit" "$fetch_limit" || return 3
	stage_rules "$fetch_dir/$commit" "$dest" || return 3
	if ! publish_rules "$cache" "$checkout" "$commit" "$fetch_dir" "$fetch_limit"; then
		printf 'semgrep-registry: could not cache rules commit %s\n' "$commit" >&2
		return 3
	fi
)

# Stream the sources and staged rules as one tar into the pinned image and report the first failing status.
stream_scan() {
	local root="$1" image="$2" docker_cmd="$3"
	local -a statuses
	set +e
	# shellcheck disable=SC2016 # Container sh expands positional parameters, not host bash.
	tar -C "$root" --null -T "$path_list" -C "$staging" -cf - "$rules_archive_name" \
		| "$docker_cmd" run --rm -i "$image" \
			sh -ec 'mkdir -p /src && tar -xf - -C /src && mv /src/.semgrep-registry-rules /rules && cd /rules && semgrep scan "$@" /src' \
			sh ${scan_args[@]+"${scan_args[@]}"}
	statuses=(${PIPESTATUS[@]+"${PIPESTATUS[@]}"})
	set -e
	if (( statuses[0] != 0 )); then
		printf 'semgrep-registry: source stream failed (tar exit %d)\n' "${statuses[0]}" >&2
		return 3
	fi
	if (( statuses[1] != 0 )); then
		printf 'semgrep-registry: registry scan failed with exit status %d\n' "${statuses[1]}" >&2
		return "${statuses[1]}"
	fi
}

# Scan the repository or the given files with the pinned registry rules.
main() {
	local mode='repo'
	if (( $# > 0 )); then
		if [[ "$1" != --files ]]; then
			usage
			return 2
		fi
		shift
		if (( $# == 0 || $# > max_files )); then
			usage
			return 2
		fi
		mode='files'
	fi

	local root SEMGREP_RULES_COMMIT=''
	root="$(resolve_root)"
	readonly root

	# shellcheck source=/dev/null
	. "$root/tools/tool-versions.env"
	local image="semgrep/semgrep:${SEMGREP_VERSION}@${SEMGREP_IMAGE_DIGEST}"
	local docker_cmd="${DOCKER_BIN:-docker}"
	local commit="${SEMGREP_RULES_COMMIT:-}"
	if [[ ! "$commit" =~ ^[0-9a-f]{40}$ ]]; then
		printf 'semgrep-registry: invalid SEMGREP_RULES_COMMIT: %s\n' "$commit" >&2
		return 3
	fi
	if [[ -e "$root/$rules_archive_name" || -L "$root/$rules_archive_name" ]]; then
		printf 'semgrep-registry: reserved repository path exists: %s\n' "$rules_archive_name" >&2
		return 3
	fi
	local -a rule_paths=()
	read_rule_paths "$root/.config/semgrep/registry-packs.txt" || return 3

	path_list="$(mktemp "${TMPDIR:-/tmp}/golusoris-semgrep-registry.XXXXXX")" || return 3
	if [[ "$mode" == files ]]; then
		printf '%s\0' "$@" >"$path_list"
	else
		write_repo_paths "$root" || return $?
	fi

	# The absolute staging path makes the second tar -C independent of the source root.
	staging="$(mktemp -d "${TMPDIR:-/tmp}/golusoris-semgrep-stage.XXXXXX")" || return 3
	staging="$(cd "$staging" && pwd -P)" || return 3
	prepare_rules "$commit" "$staging/$rules_archive_name" || return 3

	local -a scan_args=()
	build_scan_args
	stream_scan "$root" "$image" "$docker_cmd"
}

main "$@"
